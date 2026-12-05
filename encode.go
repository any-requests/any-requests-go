package requests

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// prepared is one request after Go-side encoding: the final URL, the header
// overrides, and exactly one body source.
type prepared struct {
	method  string
	url     string
	headers *Headers
	body    []byte
	hasBody bool
	upload  io.Reader
}

// prepare resolves the URL, assembles the body and applies the headers that
// curl_cffi builds in the client (Content-Type, Authorization).
func prepare(cfg *Config) (*prepared, error) {
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		return nil, localizedError(fmt.Errorf("method is empty"))
	}
	target := strings.TrimSpace(cfg.URL)
	if target == "" {
		return nil, localizedError(fmt.Errorf("url is empty"))
	}
	if cfg.BaseURL != "" && !isAbsoluteURL(target) {
		base, err := url.Parse(cfg.BaseURL)
		if err != nil {
			return nil, localizedError(fmt.Errorf("invalid base_url %q: %w", cfg.BaseURL, err))
		}
		reference, err := url.Parse(target)
		if err != nil {
			return nil, localizedError(fmt.Errorf("invalid url %q: %w", target, err))
		}
		target = base.ResolveReference(reference).String()
	}

	if cfg.HTTP3Route != nil && isHTTP3Version(cfg.HTTPVersion) {
		return nil, localizedError(fmt.Errorf(
			"WithHTTP3Route and WithHTTPVersion(%q) cannot be combined: name the QUIC peer once", cfg.HTTPVersion))
	}

	headers := cfg.Headers.Clone()

	body, hasBody, err := encodeBody(cfg, headers)
	if err != nil {
		return nil, err
	}

	if cfg.Referer != "" && !headers.Has("Referer") {
		headers.Set("Referer", cfg.Referer)
	}
	if cfg.AcceptEncoding != "" && !headers.Has("Accept-Encoding") {
		headers.Set("Accept-Encoding", cfg.AcceptEncoding)
	}

	return &prepared{
		method:  method,
		url:     target,
		headers: headers,
		body:    body,
		hasBody: hasBody,
		upload:  cfg.Upload,
	}, nil
}

// encodeBody picks the one body source the caller configured and encodes it.
// The Content-Type default is only set when the caller did not set one.
func encodeBody(cfg *Config, headers *Headers) ([]byte, bool, error) {
	sources := 0
	if cfg.HasBody {
		sources++
	}
	if cfg.JSON != nil {
		sources++
	}
	if cfg.Data != nil {
		sources++
	}
	if len(cfg.Files) > 0 {
		sources++
	}
	if cfg.Upload != nil {
		sources++
	}
	if sources > 1 {
		return nil, false, localizedError(fmt.Errorf(
			"multiple body sources set: use exactly one of body, json, data, files or upload"))
	}
	switch {
	case cfg.HasBody:
		return cfg.Body, true, nil
	case cfg.JSON != nil:
		encoded, err := json.Marshal(cfg.JSON)
		if err != nil {
			return nil, false, localizedError(fmt.Errorf("encode json body: %w", err))
		}
		if !headers.Has("Content-Type") {
			headers.Set("Content-Type", "application/json")
		}
		return encoded, true, nil
	case cfg.Data != nil:
		if !headers.Has("Content-Type") {
			headers.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		return []byte(cfg.Data.Encode()), true, nil
	case len(cfg.Files) > 0:
		body, contentType, err := encodeMultipart(cfg.Files, cfg.MultipartBoundary)
		if err != nil {
			return nil, false, err
		}
		if !headers.Has("Content-Type") {
			headers.Set("Content-Type", contentType)
		}
		return body, true, nil
	case cfg.Upload != nil:
		return nil, false, nil
	default:
		return nil, false, nil
	}
}

// encodeMultipart builds a multipart/form-data body in memory. Streaming the
// parts straight from io.Reader into the native upload callback would save the
// copy, but the ABI's request-body callback is a separate code path; this keeps
// one request shape and supports local paths uniformly.
func encodeMultipart(files []File, boundary string) ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	if boundary == "" {
		boundary = randomBoundary()
	}
	if err := writer.SetBoundary(boundary); err != nil {
		return nil, "", localizedError(fmt.Errorf("invalid multipart boundary %q: %w", boundary, err))
	}
	for _, file := range files {
		if err := writePart(writer, file); err != nil {
			return nil, "", localizedError(err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", localizedError(fmt.Errorf("finish multipart body: %w", err))
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

func writePart(writer *multipart.Writer, file File) error {
	if strings.TrimSpace(file.Field) == "" {
		return fmt.Errorf("multipart part has an empty field name")
	}
	reader := partReader(file)
	if reader == nil {
		// A plain text field.
		return writer.WriteField(file.Field, file.Value)
	}
	defer closeIfNeeded(reader)

	name := file.Name
	if name == "" {
		if file.Path != "" {
			name = filepath.Base(file.Path)
		} else {
			name = file.Field
		}
	}
	contentType := file.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(
		`form-data; name="%s"; filename="%s"`, quoteDisposition(file.Field), quoteDisposition(name)))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return fmt.Errorf("create multipart part %q: %w", file.Field, err)
	}
	if _, err := io.Copy(part, reader); err != nil {
		return fmt.Errorf("write multipart part %q: %w", file.Field, err)
	}
	return nil
}

// quoteDisposition escapes a quoted Content-Disposition parameter the way
// browsers do: backslash and double quote are escaped, and the value stays
// quoted even when it is a token. mime.FormatMediaType drops the quotes and
// sorts parameters, which differs from a real browser's multipart body.
func quoteDisposition(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(value, `"`, `\"`)
}

// basicAuthorization renders the Authorization header for credentials.
func basicAuthorization(auth *BasicAuth) string {
	credentials := base64.StdEncoding.EncodeToString([]byte(auth.Username + ":" + auth.Password))
	return "Basic " + credentials
}

func partReader(file File) io.Reader {
	switch {
	case file.Reader != nil:
		return file.Reader
	case file.Data != nil:
		return bytes.NewReader(file.Data)
	case file.Path != "":
		handle, err := os.Open(file.Path)
		if err != nil {
			return errorReader{err: fmt.Errorf("open multipart file %q: %w", file.Path, err)}
		}
		return handle
	default:
		return nil
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

func closeIfNeeded(reader io.Reader) {
	if closer, ok := reader.(io.Closer); ok {
		_ = closer.Close()
	}
}

func isAbsoluteURL(target string) bool {
	parsed, err := url.Parse(target)
	return err == nil && parsed.Scheme != ""
}

// appendQuery joins params onto target. It is used by the streaming path,
// where per-request options cannot be handed to the ABI.
func appendQuery(target string, params url.Values) (string, error) {
	if len(params) == 0 {
		return target, nil
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return "", localizedError(fmt.Errorf("invalid url %q: %w", target, err))
	}
	existing := parsed.Query()
	for key, values := range params {
		for _, value := range values {
			existing.Add(key, value)
		}
	}
	parsed.RawQuery = existing.Encode()
	return parsed.String(), nil
}

// hexBody is the ABI's binary-safe body encoding.
func hexBody(body []byte) string { return hex.EncodeToString(body) }

// headerPairs renders a Headers for the ABI. Native request headers treat a
// null value as "remove the preset header"; this API has no null, so an empty
// value is sent as an empty header (matching curl_cffi's "").
func headerPairs(headers *Headers) [][2]string {
	if headers == nil {
		return nil
	}
	return headers.Items()
}

// basicAuthPair renders credentials for the native `auth` key. The public path
// uses an Authorization header instead, so this exists for per-request options
// fidelity when a caller asks for it through WithExtra.
func basicAuthPair(auth *BasicAuth) [2]string {
	if auth == nil {
		return [2]string{}
	}
	return [2]string{auth.Username, auth.Password}
}

func randomBoundary() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "requests-go-boundary"
	}
	return "----RequestsGoBoundary" + hex.EncodeToString(raw[:])
}
