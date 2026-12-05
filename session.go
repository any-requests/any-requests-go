package requests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// Session is a long-lived client: one fingerprint profile, one connection
// pool, one cookie jar. It is safe for concurrent use, but the native handle
// serialises calls, so concurrent requests through one Session run one at a
// time. Create several sessions (or use Clone) for parallel downloads.
type Session struct {
	mu         sync.Mutex
	client     *rci.Client
	cfg        *Config
	profile    string
	closed     bool
	jobRunning bool
}

// NewSession builds a session. Options set the defaults every request inherits;
// pass WithImpersonate to choose a profile (the default is chrome150).
func NewSession(opts ...Option) (*Session, error) {
	cfg := defaultConfig()
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, localizedError(err)
		}
	}
	return newSessionFromConfig(cfg)
}

func newSessionFromConfig(cfg *Config) (*Session, error) {
	profile := cfg.Impersonate
	if profile == "" {
		profile = currentDefaultProfile()
	}
	cfg.Impersonate = profile
	options, err := handleOptions(cfg)
	if err != nil {
		return nil, localizedError(err)
	}
	client, err := rci.NewClient(profile, &rci.Options{Extra: options})
	if err != nil {
		message := err.Error()
		if strings.Contains(message, "unknown profile") {
			names, _ := rci.Profiles()
			return nil, impersonateError(profile, names)
		}
		return nil, &RequestError{Kind: KindInvalid, Message: message, Code: 43, Err: err}
	}
	return &Session{client: client, cfg: cfg.Clone(), profile: profile}, nil
}

// Close releases the native handle and its connections. It is safe to call
// more than once.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.client.Close()
	return nil
}

// Profile is the profile name the session was built with.
func (s *Session) Profile() string {
	if s == nil {
		return ""
	}
	return s.profile
}

// WireProfile is the preset whose bytes the handle actually sends (aliases
// resolve to their base).
func (s *Session) WireProfile() (string, error) {
	if err := s.checkOpen(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", sessionClosed()
	}
	return s.client.WireProfile()
}

// HandleOptions returns the handle-level options the native layer recorded.
func (s *Session) HandleOptions() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}
	return s.client.Options()
}

// Cookies returns the session cookie jar with attributes.
func (s *Session) Cookies() (*Cookies, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}
	stored, err := s.client.Cookies()
	if err != nil {
		return nil, err
	}
	cookies := &Cookies{}
	for _, cookie := range stored {
		parsed := Cookie{
			Name:     cookie.Name,
			Value:    cookie.Value,
			Domain:   cookie.Domain,
			Path:     cookie.Path,
			Secure:   cookie.Secure,
			HTTPOnly: cookie.HTTPOnly,
		}
		if cookie.Expires > 0 {
			parsed.Expires = time.Unix(cookie.Expires, 0)
		}
		cookies.Add(parsed)
	}
	return cookies, nil
}

// CookieJar is an alias for Cookies.
func (s *Session) CookieJar() (*Cookies, error) { return s.Cookies() }

// SetCookie adds or replaces one cookie in the jar.
func (s *Session) SetCookie(cookie Cookie) error {
	if err := cookie.validate(); err != nil {
		return localizedError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return sessionClosed()
	}
	stored := rci.StoredCookie{
		Name:     cookie.Name,
		Value:    cookie.Value,
		Domain:   cookie.Domain,
		Path:     cookie.Path,
		Secure:   cookie.Secure,
		HTTPOnly: cookie.HTTPOnly,
	}
	if !cookie.Expires.IsZero() {
		stored.Expires = cookie.Expires.Unix()
	}
	if err := s.client.SetCookie(stored); err != nil {
		return localizedError(err)
	}
	return nil
}

// AddCookies adds every cookie in the collection to the jar.
func (s *Session) AddCookies(cookies *Cookies) error {
	if cookies == nil {
		return nil
	}
	for _, cookie := range cookies.Items() {
		if err := s.SetCookie(cookie); err != nil {
			return err
		}
	}
	return nil
}

// DeleteCookie removes every cookie with this name and returns the count.
func (s *Session) DeleteCookie(name string) (int, error) {
	return s.deleteCookies(name, "", "")
}

// DeleteCookieExact removes one cookie key (name, domain, path).
func (s *Session) DeleteCookieExact(name, domain, path string) (int, error) {
	if name == "" {
		return 0, localizedError(fmt.Errorf("cookie name is required"))
	}
	return s.deleteCookies(name, domain, path)
}

// ClearCookies empties the jar and returns the count removed.
func (s *Session) ClearCookies() (int, error) { return s.deleteCookies("", "", "") }

func (s *Session) deleteCookies(name, domain, path string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, sessionClosed()
	}
	removed, err := s.client.DeleteCookies(name, domain, path)
	if err != nil {
		return 0, localizedError(err)
	}
	return removed, nil
}

// Terminate stops the request in flight on this session. The request returns
// a *RequestError wrapping ErrTerminated; ResetTerminate makes the session
// usable again.
func (s *Session) Terminate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return sessionClosed()
	}
	return s.client.Terminate()
}

// ResetTerminate clears the terminate flag.
func (s *Session) ResetTerminate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return sessionClosed()
	}
	return s.client.ResetTerminate()
}

// Request sends a request with per-request options layered over the session
// defaults.
func (s *Session) Request(method, target string, opts ...Option) (*Response, error) {
	return s.RequestContext(context.Background(), method, target, opts...)
}

// RequestContext is Request with cancellation. Cancelling calls the native
// terminate and makes the in-flight call return promptly.
func (s *Session) RequestContext(ctx context.Context, method, target string, opts ...Option) (*Response, error) {
	cfg, err := s.requestConfig(method, target, opts)
	if err != nil {
		return nil, err
	}
	return s.do(ctx, cfg)
}

// Do sends a PreparedRequest built with NewRequest.
func (s *Session) Do(req *PreparedRequest) (*Response, error) {
	return s.DoContext(context.Background(), req)
}

// DoContext is Do with cancellation.
func (s *Session) DoContext(ctx context.Context, req *PreparedRequest) (*Response, error) {
	if req == nil {
		return nil, localizedError(fmt.Errorf("nil request"))
	}
	cfg, err := s.requestConfig(req.Method, req.URL, req.options)
	if err != nil {
		return nil, err
	}
	return s.do(ctx, cfg)
}

func (s *Session) requestConfig(method, target string, opts []Option) (*Config, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requestConfigLocked(method, target, opts)
}

// requestConfigLocked is requestConfig for callers already holding s.mu.
func (s *Session) requestConfigLocked(method, target string, opts []Option) (*Config, error) {
	if s.closed {
		return nil, sessionClosed()
	}
	cfg := s.cfg.Clone()

	if strings.TrimSpace(method) != "" {
		cfg.Method = method
	}
	cfg.URL = target
	// Session-level headers, params, cookies and auth live on the handle;
	// clear them so per-request options do not duplicate them.
	cfg.Headers = &Headers{}
	cfg.Params = nil
	cfg.Cookies = nil
	// The QUIC peer is per request, like params and cookies; a route set on
	// NewSession must not silently put every later request on HTTP/3.
	cfg.HTTP3Route = nil
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, localizedError(err)
		}
	}
	return cfg, nil
}

func (s *Session) do(ctx context.Context, cfg *Config) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, &RequestError{Kind: KindTerminated, Message: err.Error(), Err: err}
	}
	prepared, err := prepare(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.Stream {
		if prepared.upload != nil {
			return nil, localizedError(fmt.Errorf(
				"WithUpload cannot be combined with WithStream: the streaming ABI takes a string body"))
		}
		if cfg.HTTP3Route != nil || isHTTP3Version(cfg.HTTPVersion) {
			return nil, localizedError(fmt.Errorf(
				"HTTP/3 cannot be combined with WithStream: use HTTP3Do for a streaming HTTP/3 body"))
		}
		return s.doStream(ctx, cfg, prepared)
	}
	return s.doBuffered(ctx, cfg, prepared)
}

func (s *Session) doBuffered(ctx context.Context, cfg *Config, prepared *prepared) (*Response, error) {
	options, err := requestOptions(cfg, prepared, s.profile)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, &RequestError{Kind: KindTerminated, Message: context.DeadlineExceeded.Error(), Err: context.DeadlineExceeded}
		}
		// The earlier deadline wins; the watchdog below also terminates the
		// call, so either mechanism can end it.
		if cfg.Timeout <= 0 || remaining < cfg.Timeout {
			options["timeout_ms"] = remaining.Milliseconds()
		}
	}
	encoded, err := encodeOptions(options)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}

	var terminated atomic.Bool
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	stopWatching := func() {}
	if ctx.Done() != nil {
		go func() {
			defer close(watchDone)
			select {
			case <-ctx.Done():
				terminated.Store(true)
				_ = s.client.Terminate()
			case <-stopWatch:
			}
		}()
		// Wait the watchdog out before looking at the flag: a cancel that
		// races the response must not set the handle's terminate flag after
		// the check below (which would kill the session's next request), and
		// the handle must not be freed while the watchdog is inside the call.
		stopWatching = func() {
			close(stopWatch)
			<-watchDone
		}
	}

	var text string
	if prepared.upload != nil {
		text, err = s.client.RequestUploadRaw(prepared.method, prepared.url, encoded, readerSource{prepared.upload})
	} else {
		text, err = s.client.RequestOptionsRaw(prepared.method, prepared.url, encoded)
	}
	stopWatching()
	if err != nil {
		return nil, &RequestError{Kind: KindRequest, Message: err.Error(), Err: err}
	}
	if terminated.Load() {
		_ = s.client.ResetTerminate()
	}

	response, requestErr, err := decodeReply(text)
	if err != nil {
		return nil, err
	}
	if requestErr != nil {
		requestErr.Method = prepared.method
		requestErr.URL = prepared.url
		if ctx.Err() != nil {
			requestErr.Err = ctx.Err()
		}
		return nil, requestErr
	}
	response.Request.Method = prepared.method
	if response.Request.URL == "" {
		response.Request.URL = prepared.url
	}
	return response, nil
}

// streamHeadEvent is what the native head callback hands to doStream.
type streamHeadEvent struct {
	status  int
	version string
	url     string
	headers [][2]string
	ttfb    time.Duration
	err     error
}

func (s *Session) doStream(ctx context.Context, cfg *Config, prepared *prepared) (*Response, error) {
	if prepared.hasBody && bytes.IndexByte(prepared.body, 0) >= 0 {
		return nil, localizedError(fmt.Errorf(
			"a streaming request body cannot contain NUL bytes; use a buffered request"))
	}

	target := prepared.url
	var err error
	if cfg.Quote != nil && !*cfg.Quote {
		target, err = appendRawQuery(target, cfg.Params)
	} else {
		target, err = appendQuery(target, cfg.Params)
	}
	if err != nil {
		return nil, err
	}

	headers := prepared.headers.Clone()
	if len(cfg.Cookies) > 0 && !headers.Has("Cookie") {
		headers.Set("Cookie", cookieHeader(cfg.Cookies))
	}
	// The streaming ABI has no auth option: the handle's credentials apply
	// automatically, but credentials passed for this request alone must ride
	// as a header.
	if cfg.Auth != nil && !headers.Has("Authorization") &&
		(s.cfg.Auth == nil || *s.cfg.Auth != *cfg.Auth) {
		headers.Set("Authorization", basicAuthorization(cfg.Auth))
	}
	body := string(prepared.body)
	if !prepared.hasBody {
		body = ""
	}

	headCh := make(chan streamHeadEvent, 1)
	chunks := make(chan streamChunk, 8)
	done := make(chan struct{})
	var aborted atomic.Bool
	// abortMu also gates `abortStopped`: once the native transfer has
	// returned, a late abort (a consumer closing the body, or a context that
	// fired at the same moment) must not set the handle's terminate flag and
	// kill the next request, nor touch a handle the session may be freeing.
	var abortMu sync.Mutex
	abortStopped := false
	// Aborting must reach the native transfer, not just the consumer: a
	// server that stalls between chunks would otherwise keep the session
	// locked until it wakes up.
	abort := func() {
		abortMu.Lock()
		defer abortMu.Unlock()
		if abortStopped || aborted.Load() {
			return
		}
		close(done)
		aborted.Store(true)
		_ = s.client.Terminate()
	}
	start := time.Now()
	var headSent atomic.Bool

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, sessionClosed()
	}
	// The watcher starts only once the session is ours, so a context that
	// fires while another request runs cannot terminate the wrong transfer.
	watchStop := make(chan struct{})
	watchDone := make(chan struct{})
	if ctx.Done() != nil {
		go func() {
			defer close(watchDone)
			select {
			case <-ctx.Done():
				abort()
			case <-watchStop:
			}
		}()
	} else {
		close(watchDone)
	}
	go func() {
		defer s.mu.Unlock()
		defer close(chunks)
		text, callErr := s.client.RequestStream(prepared.method, target, headers.Items(), body, &rci.StreamEvents{
			OnHead: func(status int, version, url, headersJSON string) {
				headSent.Store(true)
				var pairs [][2]string
				if headersJSON != "" {
					_ = json.Unmarshal([]byte(headersJSON), &pairs)
				}
				select {
				case headCh <- streamHeadEvent{status: status, version: version, url: url, headers: pairs, ttfb: time.Since(start)}:
				default:
				}
			},
			OnChunk: func(chunk []byte) bool {
				select {
				case chunks <- streamChunk{data: chunk}:
					return true
				case <-done:
					return false
				}
			},
		})
		// Stop the context watcher and wait for any abort it started before
		// deciding on the terminate flag: a cancel that races the end of the
		// transfer must not land after the reset and kill the next request.
		close(watchStop)
		<-watchDone
		abortMu.Lock()
		abortStopped = true
		wasAborted := aborted.Load()
		abortMu.Unlock()
		if wasAborted || ctx.Err() != nil {
			_ = s.client.ResetTerminate()
		}
		if callErr != nil {
			if !headSent.Load() {
				select {
				case headCh <- streamHeadEvent{err: &RequestError{Kind: KindRequest, Message: callErr.Error(), Err: callErr}}:
				default:
				}
			}
			return
		}
		var probe struct {
			Error string `json:"error"`
			Kind  string `json:"kind"`
		}
		if json.Unmarshal([]byte(text), &probe); probe.Error != "" {
			requestErr := newNativeError(probe.Kind, probe.Error, prepared.method, target)
			if !headSent.Load() {
				select {
				case headCh <- streamHeadEvent{err: requestErr}:
				default:
				}
				return
			}
			select {
			case chunks <- streamChunk{err: requestErr}:
			case <-done:
			}
		}
	}()

	select {
	case event := <-headCh:
		if event.err != nil {
			abort()
			return nil, event.err
		}
		response := &Response{
			StatusCode:  event.status,
			Status:      strings.TrimSpace(fmt.Sprintf("%d %s", event.status, http.StatusText(event.status))),
			Reason:      http.StatusText(event.status),
			HTTPVersion: event.version,
			URL:         event.url,
			Headers:     &Headers{pairs: event.headers},
			Cookies:     parseSetCookies(headersFromPairs(event.headers).Values("Set-Cookie")),
			Elapsed:     event.ttfb,
			Request: &RequestInfo{
				Method:   prepared.method,
				URL:      target,
				Headers:  headers,
				BodySize: len(prepared.body),
			},
		}
		response.body = newChunkReader(chunks, abort)
		return response, nil
	case <-ctx.Done():
		abort()
		return nil, &RequestError{Kind: KindTerminated, Message: ctx.Err().Error(), Err: ctx.Err()}
	}
}

func headersFromPairs(pairs [][2]string) *Headers {
	return &Headers{pairs: pairs}
}

func appendRawQuery(target string, params url.Values) (string, error) {
	if len(params) == 0 {
		return target, nil
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return "", localizedError(fmt.Errorf("invalid url %q: %w", target, err))
	}
	var parts []string
	for key, values := range params {
		for _, value := range values {
			parts = append(parts, key+"="+value)
		}
	}
	extra := strings.Join(parts, "&")
	if parsed.RawQuery != "" {
		parsed.RawQuery += "&" + extra
	} else {
		parsed.RawQuery = extra
	}
	return parsed.String(), nil
}

func sessionClosed() error {
	return &RequestError{Kind: KindRequest, Message: "session is closed", Code: 0, Err: ErrRequest}
}

func (s *Session) checkOpen() error {
	if s == nil {
		return sessionClosed()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return sessionClosed()
	}
	return nil
}

// PreparedRequest is a prepared request. Build it with NewRequest and send it
// with Session.Do.
type PreparedRequest struct {
	Method  string
	URL     string
	Config  *Config
	options []Option
}

// NewRequest builds a request with its own option set. The session defaults
// are applied when it is sent.
func NewRequest(method, target string, opts ...Option) (*PreparedRequest, error) {
	cfg := defaultConfig()
	if strings.TrimSpace(method) != "" {
		cfg.Method = method
	}
	cfg.URL = target
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, localizedError(err)
		}
	}
	return &PreparedRequest{Method: cfg.Method, URL: target, Config: cfg, options: opts}, nil
}

// Clone returns a session that carries this session's settings and a copy of
// its cookie jar. Extra options layer over the copied settings.
func (s *Session) Clone(opts ...Option) (*Session, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, sessionClosed()
	}
	cfg := s.cfg.Clone()
	cookies, err := s.client.Cookies()
	s.mu.Unlock()
	if err != nil {
		return nil, localizedError(err)
	}
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, localizedError(err)
		}
	}
	clone, err := newSessionFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	for _, cookie := range cookies {
		copied := Cookie{
			Name:     cookie.Name,
			Value:    cookie.Value,
			Domain:   cookie.Domain,
			Path:     cookie.Path,
			Secure:   cookie.Secure,
			HTTPOnly: cookie.HTTPOnly,
		}
		if cookie.Expires > 0 {
			copied.Expires = time.Unix(cookie.Expires, 0)
		}
		if err := clone.SetCookie(copied); err != nil {
			_ = clone.Close()
			return nil, err
		}
	}
	return clone, nil
}

// WithOptions is an alias for Clone.
func (s *Session) WithOptions(opts ...Option) (*Session, error) { return s.Clone(opts...) }

// Download fetches target and writes the body to path.
func (s *Session) Download(target, path string, opts ...Option) (*Response, error) {
	response, err := s.Get(target, opts...)
	if err != nil {
		return nil, err
	}
	if err := response.Save(path); err != nil {
		return response, err
	}
	return response, nil
}

// Get sends a GET request.
func (s *Session) Get(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodGet, target, opts...)
}

// GetContext sends a GET with cancellation.
func (s *Session) GetContext(ctx context.Context, target string, opts ...Option) (*Response, error) {
	return s.RequestContext(ctx, http.MethodGet, target, opts...)
}

// Post sends a POST request.
func (s *Session) Post(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodPost, target, opts...)
}

// PostContext sends a POST with cancellation.
func (s *Session) PostContext(ctx context.Context, target string, opts ...Option) (*Response, error) {
	return s.RequestContext(ctx, http.MethodPost, target, opts...)
}

// Put sends a PUT request.
func (s *Session) Put(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodPut, target, opts...)
}

// Patch sends a PATCH request.
func (s *Session) Patch(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodPatch, target, opts...)
}

// Delete sends a DELETE request.
func (s *Session) Delete(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodDelete, target, opts...)
}

// Head sends a HEAD request.
func (s *Session) Head(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodHead, target, opts...)
}

// Options sends an OPTIONS request.
func (s *Session) Options(target string, opts ...Option) (*Response, error) {
	return s.Request(http.MethodOptions, target, opts...)
}
