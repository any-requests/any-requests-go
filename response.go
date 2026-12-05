package requests

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"strings"
	"time"
)

// HistoryEntry is one redirect hop in Response.History.
type HistoryEntry struct {
	StatusCode int
	URL        string
}

// RequestInfo describes the request that produced a response.
type RequestInfo struct {
	Method   string
	URL      string
	Headers  *Headers
	BodySize int
	Size     int
}

// Response is one HTTP exchange. Fields are plain values; the body is read from
// Content for ordinary requests and from Reader/IterContent when the request
// was made with WithStream(true).
type Response struct {
	StatusCode  int
	Status      string
	Reason      string
	HTTPVersion string
	URL         string
	Headers     *Headers
	Cookies     *Cookies
	History     []*HistoryEntry
	Elapsed     time.Duration
	Encoding    string
	Request     *RequestInfo

	// Content is the raw body for a buffered response. It is nil for a
	// streaming response until Bytes or Text collects it.
	Content []byte

	// RedirectURL is the Location target of a 3xx response, if any.
	RedirectURL string
	// Cached reports that the engine served the response from its cache.
	Cached bool
	// Infos carries the CURLINFO_* values that were requested.
	Infos map[string]any
	// Debug is the verbose trace when WithDebug(true) was used.
	Debug []string

	// Sizes reported by the engine.
	DownloadSize  int
	UploadSize    int
	HeaderSize    int
	ResponseSize  int
	RedirectCount int

	PrimaryIP   string
	PrimaryPort int
	LocalIP     string
	LocalPort   int

	body    io.ReadCloser
	owner   *Session
	text    string
	hasText bool
	readErr error
}

// OK reports whether the status is in [200, 400).
func (r *Response) OK() bool { return r.StatusCode >= 200 && r.StatusCode < 400 }

// IsSuccess reports whether the status is 2xx.
func (r *Response) IsSuccess() bool { return r.StatusCode >= 200 && r.StatusCode < 300 }

// Text returns the body decoded with the response charset. For a streaming
// response it reads the remaining body first.
func (r *Response) Text() string {
	if r == nil {
		return ""
	}
	if r.hasText {
		return r.text
	}
	if r.text != "" {
		return r.text
	}
	body, err := r.Bytes()
	if err != nil {
		return ""
	}
	return string(body)
}

// Bytes returns the body, collecting a streaming response. The returned slice
// aliases Content when the response is buffered.
func (r *Response) Bytes() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if r.Content != nil || r.body == nil {
		return r.Content, r.readErr
	}
	body, err := io.ReadAll(r.body)
	if err != nil {
		r.readErr = err
		return nil, err
	}
	r.Content = body
	_ = r.body.Close()
	r.body = nil
	if r.owner != nil {
		_ = r.owner.Close()
		r.owner = nil
	}
	return body, nil
}

// JSON decodes the body into v with encoding/json.
func (r *Response) JSON(v any) error {
	body, err := r.Bytes()
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// RaiseForStatus returns an *HTTPError for a 4xx/5xx response.
func (r *Response) RaiseForStatus() error {
	if r.StatusCode < 400 {
		return nil
	}
	return &HTTPError{Response: r}
}

// Reader returns the response body. For a buffered response it wraps Content;
// for a streaming response it is the live body. Close it when done.
func (r *Response) Reader() io.ReadCloser {
	if r == nil {
		return io.NopCloser(strings.NewReader(""))
	}
	if r.body != nil {
		return r.body
	}
	return io.NopCloser(bytes.NewReader(r.Content))
}

// Close releases a streaming response. It is safe to call more than once.
func (r *Response) Close() error {
	if r == nil {
		return nil
	}
	var err error
	if r.body != nil {
		err = r.body.Close()
		r.body = nil
	}
	if r.owner != nil {
		_ = r.owner.Close()
		r.owner = nil
	}
	return err
}

// Save writes the body to path.
func (r *Response) Save(path string) error {
	body, err := r.Bytes()
	if err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o644)
}

// Info returns a map with the response metadata curl_cffi exposes in
// Response.info(): status, timings and peer addresses.
func (r *Response) Info() map[string]any {
	if r == nil {
		return nil
	}
	out := map[string]any{
		"status_code":    r.StatusCode,
		"reason":         r.Reason,
		"http_version":   r.HTTPVersion,
		"url":            r.URL,
		"elapsed_ms":     r.Elapsed.Milliseconds(),
		"download_size":  r.DownloadSize,
		"upload_size":    r.UploadSize,
		"header_size":    r.HeaderSize,
		"response_size":  r.ResponseSize,
		"redirect_count": r.RedirectCount,
		"primary_ip":     r.PrimaryIP,
		"primary_port":   r.PrimaryPort,
		"local_ip":       r.LocalIP,
		"local_port":     r.LocalPort,
		"cached":         r.Cached,
	}
	if r.Request != nil {
		out["method"] = r.Request.Method
	}
	if len(r.Infos) > 0 {
		out["infos"] = r.Infos
	}
	return out
}

// Header is a convenience for Response.Headers.Get.
func (r *Response) Header(name string) string {
	if r == nil || r.Headers == nil {
		return ""
	}
	return r.Headers.Get(name)
}

// ContentType returns the Content-Type header without parameters.
func (r *Response) ContentType() string {
	value := r.Header("Content-Type")
	if index := strings.IndexByte(value, ';'); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

// Charset returns the charset named by Content-Type, or the response encoding.
func (r *Response) Charset() string {
	contentType := r.Header("Content-Type")
	for _, part := range strings.Split(contentType, ";") {
		part = strings.TrimSpace(part)
		if name, value, ok := strings.Cut(part, "="); ok && strings.EqualFold(strings.TrimSpace(name), "charset") {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return r.Encoding
}

// String renders the status line and headers, for debugging.
func (r *Response) String() string {
	if r == nil {
		return "<nil>"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\r\n", r.HTTPVersion, r.Status)
	if r.Headers != nil {
		b.WriteString(r.Headers.String())
	}
	return b.String()
}

// nativeReply is the JSON object the ABI returns for a request.
type nativeReply struct {
	Status        int         `json:"status"`
	Version       string      `json:"version"`
	URL           string      `json:"url"`
	Headers       [][2]string `json:"headers"`
	Body          string      `json:"body"`
	BodyIsText    bool        `json:"body_is_text"`
	Text          *string     `json:"text"`
	Encoding      string      `json:"encoding"`
	OK            bool        `json:"ok"`
	Reason        string      `json:"reason"`
	ElapsedMS     int64       `json:"elapsed_ms"`
	DownloadSize  int         `json:"download_size"`
	UploadSize    int         `json:"upload_size"`
	HeaderSize    int         `json:"header_size"`
	ResponseSize  int         `json:"response_size"`
	RequestSize   int         `json:"request_size"`
	RedirectCount int         `json:"redirect_count"`
	RedirectURL   *string     `json:"redirect_url"`
	Cached        bool        `json:"cached"`
	PrimaryIP     string      `json:"primary_ip"`
	PrimaryPort   int         `json:"primary_port"`
	LocalIP       string      `json:"local_ip"`
	LocalPort     int         `json:"local_port"`
	History       []struct {
		Status int    `json:"status"`
		URL    string `json:"url"`
	} `json:"history"`
	Request struct {
		Method   string      `json:"method"`
		URL      string      `json:"url"`
		Headers  [][2]string `json:"headers"`
		BodySize int         `json:"body_size"`
	} `json:"request"`
	Infos map[string]any `json:"infos"`
	Debug []string       `json:"debug"`
	Error string         `json:"error"`
	Kind  string         `json:"kind"`
}

// decodeReply turns the native JSON into a Response. The caller has already
// checked for an error object.
func decodeReply(text string) (*Response, *RequestError, error) {
	var reply nativeReply
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return nil, nil, fmt.Errorf("decode native response: %w (payload %.200q)", err, text)
	}
	if reply.Error != "" {
		return nil, newNativeError(reply.Kind, reply.Error, reply.Request.Method, reply.Request.URL), nil
	}

	headers := &Headers{pairs: reply.Headers}
	response := &Response{
		StatusCode:    reply.Status,
		Status:        strings.TrimSpace(fmt.Sprintf("%d %s", reply.Status, reply.Reason)),
		Reason:        reply.Reason,
		HTTPVersion:   reply.Version,
		URL:           reply.URL,
		Headers:       headers,
		Cookies:       parseSetCookies(headers.Values("Set-Cookie")),
		Elapsed:       time.Duration(reply.ElapsedMS) * time.Millisecond,
		Encoding:      reply.Encoding,
		RedirectURL:   derefString(reply.RedirectURL),
		Cached:        reply.Cached,
		Infos:         reply.Infos,
		Debug:         reply.Debug,
		DownloadSize:  reply.DownloadSize,
		UploadSize:    reply.UploadSize,
		HeaderSize:    reply.HeaderSize,
		ResponseSize:  reply.ResponseSize,
		RedirectCount: reply.RedirectCount,
		PrimaryIP:     reply.PrimaryIP,
		PrimaryPort:   reply.PrimaryPort,
		LocalIP:       reply.LocalIP,
		LocalPort:     reply.LocalPort,
		Request: &RequestInfo{
			Method:   reply.Request.Method,
			URL:      reply.Request.URL,
			Headers:  &Headers{pairs: reply.Request.Headers},
			BodySize: reply.Request.BodySize,
			Size:     reply.RequestSize,
		},
	}
	for _, hop := range reply.History {
		response.History = append(response.History, &HistoryEntry{StatusCode: hop.Status, URL: hop.URL})
	}
	if reply.BodyIsText {
		response.Content = []byte(reply.Body)
	} else {
		decoded, err := hex.DecodeString(strings.TrimSpace(reply.Body))
		if err != nil {
			response.Content = []byte(reply.Body)
			response.readErr = fmt.Errorf("decode binary body: %w", err)
		} else {
			response.Content = decoded
		}
	}
	if reply.Text != nil {
		response.text = *reply.Text
		response.hasText = true
	} else if reply.BodyIsText {
		response.text = reply.Body
		response.hasText = true
	}
	return response, nil, nil
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// canonicalHeaderName is used when turning map input into Headers.
func canonicalHeaderName(name string) string {
	canonical := textproto.CanonicalMIMEHeaderKey(name)
	if canonical == "" {
		return name
	}
	return canonical
}
