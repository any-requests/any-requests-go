package requests

import (
	"errors"
	"fmt"
	"strings"
)

// ErrorKind is the category the native layer assigned to a failed request.
// The values mirror the `kind` field of the ABI error object.
type ErrorKind string

const (
	KindTimeout          ErrorKind = "timeout"
	KindConnection       ErrorKind = "connection"
	KindDNS              ErrorKind = "dns"
	KindProxy            ErrorKind = "proxy"
	KindSSL              ErrorKind = "ssl"
	KindTooManyRedirects ErrorKind = "too_many_redirects"
	KindIncompleteRead   ErrorKind = "incomplete_read"
	KindContentDecoding  ErrorKind = "content_decoding"
	KindInvalidURL       ErrorKind = "invalid_url"
	KindInvalidSchema    ErrorKind = "invalid_schema"
	KindInvalid          ErrorKind = "invalid"
	KindRequest          ErrorKind = "request"
	KindOther            ErrorKind = "other"
	KindTerminated       ErrorKind = "terminated"
	KindImpersonate      ErrorKind = "impersonate"
)

// Sentinel errors. Test them with errors.Is:
//
//	if errors.Is(err, requests.ErrTimeout) { ... }
var (
	ErrTimeout          = errors.New("request timed out")
	ErrConnection       = errors.New("connection failed")
	ErrDNS              = errors.New("dns resolution failed")
	ErrProxy            = errors.New("proxy error")
	ErrSSL              = errors.New("tls or certificate error")
	ErrTooManyRedirects = errors.New("too many redirects")
	ErrIncompleteRead   = errors.New("incomplete read")
	ErrContentDecoding  = errors.New("content decoding failed")
	ErrInvalidURL       = errors.New("invalid url")
	ErrInvalidSchema    = errors.New("unsupported scheme")
	ErrInvalidOption    = errors.New("invalid option")
	ErrRequest          = errors.New("request failed")
	ErrTerminated       = errors.New("request terminated")
	ErrImpersonate      = errors.New("unknown impersonation profile")
)

var sentinelByKind = map[ErrorKind]error{
	KindTimeout:          ErrTimeout,
	KindConnection:       ErrConnection,
	KindDNS:              ErrDNS,
	KindProxy:            ErrProxy,
	KindSSL:              ErrSSL,
	KindTooManyRedirects: ErrTooManyRedirects,
	KindIncompleteRead:   ErrIncompleteRead,
	KindContentDecoding:  ErrContentDecoding,
	KindInvalidURL:       ErrInvalidURL,
	KindInvalidSchema:    ErrInvalidSchema,
	KindInvalid:          ErrInvalidOption,
	KindRequest:          ErrRequest,
	KindOther:            ErrRequest,
	KindTerminated:       ErrTerminated,
	KindImpersonate:      ErrImpersonate,
}

// Curl codes for the categories, matching curl_cffi's exception `.code`.
var codeByKind = map[ErrorKind]int{
	KindTimeout:          28,
	KindConnection:       7,
	KindDNS:              6,
	KindProxy:            5,
	KindSSL:              60,
	KindTooManyRedirects: 47,
	KindIncompleteRead:   18,
	KindContentDecoding:  61,
	KindInvalidURL:       3,
	KindInvalidSchema:    1,
	KindInvalid:          43,
	KindRequest:          0,
	KindOther:            0,
	KindTerminated:       42,
	KindImpersonate:      0,
}

// RequestError is a failed request or a failed handle construction. It carries
// the native category and the curl-compatible numeric code.
type RequestError struct {
	Kind    ErrorKind
	Message string
	Code    int
	URL     string
	Method  string
	// Err is the underlying cause, if any.
	Err error
}

func (e *RequestError) Error() string {
	var b strings.Builder
	b.WriteString("requests: ")
	if e.Kind != "" {
		b.WriteString(string(e.Kind))
		b.WriteString(": ")
	}
	if e.Message != "" {
		b.WriteString(e.Message)
	} else {
		b.WriteString("request failed")
	}
	if e.Method != "" || e.URL != "" {
		b.WriteString(" (")
		if e.Method != "" {
			b.WriteString(e.Method)
		}
		if e.Method != "" && e.URL != "" {
			b.WriteByte(' ')
		}
		b.WriteString(e.URL)
		b.WriteByte(')')
	}
	return b.String()
}

func (e *RequestError) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	if sentinel, ok := sentinelByKind[e.Kind]; ok {
		return sentinel
	}
	return ErrRequest
}

// Is makes errors.Is(err, ErrTimeout) and friends work even when the native
// layer only reported a string.
func (e *RequestError) Is(target error) bool {
	if e.Err != nil && errors.Is(e.Err, target) {
		return true
	}
	sentinel, ok := sentinelByKind[e.Kind]
	return ok && sentinel == target
}

// newNativeError converts an ABI error object into a *RequestError.
func newNativeError(kind, message string, method, url string) *RequestError {
	k := ErrorKind(kind)
	if isOptionMessage(message) {
		// The native classifier matches substrings, so the "expected one of
		// ... timeout_ms ..." suffix of an option error makes it report
		// timeout. An option problem is never a network timeout.
		k = KindInvalid
	} else if _, ok := sentinelByKind[k]; !ok {
		k = classifyMessage(message)
	}
	return &RequestError{
		Kind:    k,
		Message: message,
		Code:    codeByKind[k],
		URL:     url,
		Method:  method,
	}
}

// classifyMessage covers replies from older ABI paths that carry only a
// message. It is a fallback; the `kind` field wins whenever present.
func isOptionMessage(message string) bool {
	lower := strings.ToLower(message)
	for _, marker := range []string{
		"invalid request options", "invalid handle options", "invalid options",
		"unknown field", "unknown option", "cannot be combined",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func classifyMessage(message string) ErrorKind {
	lower := strings.ToLower(message)
	switch {
	case isOptionMessage(message):
		return KindInvalid
	case strings.Contains(lower, "timed out"), strings.Contains(lower, "timeout"):
		return KindTimeout
	case strings.Contains(lower, "dns"), strings.Contains(lower, "resolve"):
		return KindDNS
	case strings.Contains(lower, "proxy"):
		return KindProxy
	case strings.Contains(lower, "certificate"), strings.Contains(lower, "tls"),
		strings.Contains(lower, "handshake"), strings.Contains(lower, "ssl"):
		return KindSSL
	case strings.Contains(lower, "too many redirect"):
		return KindTooManyRedirects
	case strings.Contains(lower, "incomplete"):
		return KindIncompleteRead
	case strings.Contains(lower, "invalid url"), strings.Contains(lower, "relative url"):
		return KindInvalidURL
	case strings.Contains(lower, "unsupported scheme"), strings.Contains(lower, "scheme"):
		return KindInvalidSchema
	case strings.Contains(lower, "terminated"):
		return KindTerminated
	case strings.Contains(lower, "unknown profile"):
		return KindImpersonate
	case strings.Contains(lower, "connect"), strings.Contains(lower, "connection"):
		return KindConnection
	default:
		return KindRequest
	}
}

// localizedError reports an option error raised before the native call.
func localizedError(err error) *RequestError {
	if err == nil {
		return nil
	}
	var requestErr *RequestError
	if errors.As(err, &requestErr) {
		return requestErr
	}
	return &RequestError{Kind: KindInvalid, Message: err.Error(), Code: 43, Err: err}
}

func impersonateError(name string, available []string) *RequestError {
	message := fmt.Sprintf("unknown profile %s", name)
	if closest := closestNames(name, available, 3); len(closest) > 0 {
		message += "; closest: " + strings.Join(closest, ", ")
	}
	return &RequestError{
		Kind:    KindImpersonate,
		Message: message,
		Code:    0,
		Err:     ErrImpersonate,
	}
}

// closestNames returns up to n names ordered by edit distance.
func closestNames(name string, candidates []string, n int) []string {
	type scored struct {
		name     string
		distance int
	}
	scores := make([]scored, 0, len(candidates))
	for _, candidate := range candidates {
		scores = append(scores, scored{candidate, levenshtein(name, candidate)})
	}
	for i := 1; i < len(scores); i++ {
		for j := i; j > 0 && scores[j].distance < scores[j-1].distance; j-- {
			scores[j], scores[j-1] = scores[j-1], scores[j]
		}
	}
	if len(scores) > n {
		scores = scores[:n]
	}
	out := make([]string, len(scores))
	for i, s := range scores {
		out[i] = s.name
	}
	return out
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	previous := make([]int, len(br)+1)
	current := make([]int, len(br)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		current[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			current[j] = min3(current[j-1]+1, previous[j]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(br)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// HTTPError is returned by Response.RaiseForStatus for 4xx and 5xx replies.
type HTTPError struct {
	Response *Response
	Message  string
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Response == nil {
		return "requests: http error"
	}
	return fmt.Sprintf("requests: HTTP %d %s for %s", e.Response.StatusCode, e.Response.Reason, e.Response.URL)
}
