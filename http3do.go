package requests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// HTTP3Request is one request sent over HTTP/3 (QUIC). The native layer takes
// the peer, authority and path separately rather than a URL, and delivers the
// body through callbacks.
type HTTP3Request struct {
	// Addr is the QUIC peer as host:port (for example "example.com:443").
	Addr string
	// Host is the :authority pseudo-header and the TLS SNI name.
	Host string
	// Path is the request target, for example "/index.html?x=1". Defaults
	// to "/".
	Path string
	// Method defaults to GET.
	Method string
	// Headers are sent in order; the h3 pseudo-headers are added by the engine.
	Headers [][2]string
	// Body is the request payload ("" sends none).
	Body string
	// OnHead, when set, receives the response head before the body starts.
	// Headers arrives as ordered name/value pairs.
	OnHead func(status int, version string, headers [][2]string)
	// OnChunk, when set, receives each body chunk as it arrives; returning
	// false aborts the transfer.
	OnChunk func(chunk []byte) bool
}

// HTTP3Do sends req over QUIC with a temporary handle built from opts and
// returns the collected response (native rci_http3_stream). The handle-level
// fingerprint settings apply, so WithImpersonate chooses the profile and
// WithQUICTransportParameters / WithHTTP3Settings and friends shape the QUIC
// handshake; per-request HTTP options (params, cookies, redirects) do not.
//
// The returned Response.Content is the concatenated body chunks; chunks are
// also delivered to req.OnChunk as they arrive.
func HTTP3Do(req *HTTP3Request, opts ...Option) (*Response, error) {
	if err := validateHTTP3(req); err != nil {
		return nil, err
	}
	cfg, err := configFromOptions(opts)
	if err != nil {
		return nil, err
	}
	profile := cfg.Impersonate
	if profile == "" {
		profile = currentDefaultProfile()
	}
	options, err := handleOptions(cfg)
	if err != nil {
		return nil, localizedError(err)
	}
	client, err := rci.NewClient(profile, &rci.Options{Extra: options})
	if err != nil {
		return nil, localizedError(err)
	}
	defer client.Close()
	return runHTTP3(client, req)
}

// HTTP3Do sends req over the session's own handle, so the session's profile
// and QUIC fingerprint settings apply and its connection state is shared. The
// session is busy for the duration of the transfer.
func (s *Session) HTTP3Do(req *HTTP3Request) (*Response, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	if err := validateHTTP3(req); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}
	return runHTTP3(s.client, req)
}

func validateHTTP3(req *HTTP3Request) error {
	if req == nil {
		return &RequestError{Kind: KindInvalid, Message: "nil HTTP/3 request", Code: 43}
	}
	if strings.TrimSpace(req.Addr) == "" {
		return &RequestError{Kind: KindInvalid, Message: "HTTP/3 request needs an Addr (host:port)", Code: 43}
	}
	return nil
}

func runHTTP3(client *rci.Client, req *HTTP3Request) (*Response, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	host := strings.TrimSpace(req.Host)
	if host == "" {
		host = hostFromAddr(req.Addr)
	}
	path := req.Path
	if path == "" {
		path = "/"
	}

	var chunks bytes.Buffer
	var head struct {
		status  int
		version string
		headers [][2]string
	}
	events := &rci.StreamEvents{
		OnHead: func(status int, version, _ string, headersJSON string) {
			head.status = status
			head.version = version
			if headersJSON != "" {
				var pairs [][2]string
				if json.Unmarshal([]byte(headersJSON), &pairs) == nil {
					head.headers = pairs
				}
			}
			if req.OnHead != nil {
				req.OnHead(status, version, head.headers)
			}
		},
		OnChunk: func(chunk []byte) bool {
			chunks.Write(chunk)
			if req.OnChunk != nil {
				return req.OnChunk(chunk)
			}
			return true
		},
	}

	text, err := client.HTTP3Stream(req.Addr, method, host, path, req.Headers, req.Body, events)
	if err != nil {
		return nil, &RequestError{Kind: KindRequest, Message: err.Error(), Err: err}
	}
	response, requestErr, err := decodeReply(text)
	if err != nil {
		return nil, err
	}
	if requestErr != nil {
		requestErr.Method = method
		requestErr.URL = "https://" + host + path
		return nil, requestErr
	}
	// The native final JSON carries an empty body: the payload was delivered
	// through the chunk callback.
	response.Content = append([]byte(nil), chunks.Bytes()...)
	response.text = ""
	response.hasText = false
	if head.status != 0 {
		response.StatusCode = head.status
	}
	if head.version != "" {
		response.HTTPVersion = head.version
	}
	if head.headers != nil {
		response.Headers = &Headers{pairs: head.headers}
	}
	if response.Status == "" {
		response.Status = strings.TrimSpace(fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode)))
	}
	if response.Reason == "" {
		response.Reason = http.StatusText(response.StatusCode)
	}
	response.Request = &RequestInfo{
		Method:   method,
		URL:      "https://" + host + path,
		Headers:  &Headers{pairs: req.Headers},
		BodySize: len(req.Body),
		Size:     len(response.Content),
	}
	return response, nil
}

// hostFromAddr strips the port from "host:port", leaving bracketed IPv6
// literals intact.
func hostFromAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.HasPrefix(addr, "[") {
		if end := strings.IndexByte(addr, ']'); end > 0 {
			return addr[1:end]
		}
		return addr
	}
	if index := strings.LastIndexByte(addr, ':'); index > 0 {
		return addr[:index]
	}
	return addr
}
