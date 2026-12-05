package requests

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// ProfileInfo is the metadata for one selectable profile.
type ProfileInfo struct {
	Name      string  `json:"name"`
	Wire      string  `json:"wire"`
	Family    string  `json:"family"`
	Platform  string  `json:"platform"`
	Fidelity  *string `json:"fidelity"`
	Deviation *string `json:"deviation"`
	HTTP1Only bool    `json:"http1_only"`
	HasHTTP3  bool    `json:"has_http3"`
	Source    string  `json:"source"`
}

// Version is the native ABI version.
func Version() int { return rci.Version() }

var defaultProfile atomic.Value

func init() { defaultProfile.Store(DefaultProfile) }

func currentDefaultProfile() string {
	if value, ok := defaultProfile.Load().(string); ok && value != "" {
		return value
	}
	return DefaultProfile
}

// SetDefaultProfile changes the profile module-level helpers and NewSession use
// when no WithImpersonate option is given. It does not affect existing
// sessions.
func SetDefaultProfile(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		defaultProfile.Store(DefaultProfile)
		return nil
	}
	if _, err := LookupProfile(name); err != nil {
		return err
	}
	defaultProfile.Store(name)
	return nil
}

// DefaultProfileName returns the current default profile.
func DefaultProfileName() string { return currentDefaultProfile() }

// Targets lists the 48 curl-impersonate presets.
func Targets() ([]string, error) { return rci.Targets() }

// Profiles lists every selectable profile: the presets plus the built-in
// fingerprint library records.
func Profiles() ([]string, error) { return rci.Profiles() }

// LookupProfile looks up one profile. An unknown name returns a *RequestError
// wrapping ErrImpersonate with the closest names.
func LookupProfile(name string) (*ProfileInfo, error) {
	info, err := rci.LookupProfile(name)
	if err != nil {
		if strings.Contains(err.Error(), "unknown profile") {
			names, _ := rci.Profiles()
			return nil, impersonateError(name, names)
		}
		return nil, localizedError(err)
	}
	return &ProfileInfo{
		Name:      info.Name,
		Wire:      info.Wire,
		Family:    info.Family,
		Platform:  info.Platform,
		Fidelity:  info.Fidelity,
		Deviation: info.Deviation,
		HTTP1Only: info.HTTP1Only,
		HasHTTP3:  info.HasHTTP3,
		Source:    info.Source,
	}, nil
}

// LoadFingerprints registers a fingerprint-library JSON document for this
// process. A record may override a built-in one until the process exits.
func LoadFingerprints(document string) error {
	if strings.TrimSpace(document) == "" {
		return localizedError(fmt.Errorf("fingerprint document is empty"))
	}
	if err := rci.LoadFingerprints(document); err != nil {
		return localizedError(err)
	}
	return nil
}

// HTTP3Get sends a GET over QUIC with the given profile. addr is "ip:port",
// host is the SNI and :authority, path the request target.
func HTTP3Get(profile, addr, host, path string) (*Response, error) {
	if profile == "" {
		profile = currentDefaultProfile()
	}
	reply, err := rci.HTTP3Get(profile, addr, host, path)
	if err != nil {
		return nil, localizedError(err)
	}
	headers := &Headers{pairs: reply.Headers}
	response := &Response{
		StatusCode:  reply.Status,
		Status:      strings.TrimSpace(fmt.Sprintf("%d %s", reply.Status, statusReason(reply.Status))),
		Reason:      statusReason(reply.Status),
		URL:         path,
		Headers:     headers,
		Cookies:     parseSetCookies(headers.Values("Set-Cookie")),
		HTTPVersion: "HTTP/3.0",
		Request:     &RequestInfo{Method: "GET", URL: path},
	}
	content, err := reply.Content()
	if err != nil {
		return nil, localizedError(err)
	}
	response.Content = content
	if reply.BodyIsText {
		response.text = reply.Body
		response.hasText = true
	}
	return response, nil
}

// statusReason returns the canonical reason phrase for a status code.
func statusReason(status int) string {
	switch status {
	case 200:
		return "OK"
	case 201:
		return "Created"
	case 202:
		return "Accepted"
	case 204:
		return "No Content"
	case 206:
		return "Partial Content"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 303:
		return "See Other"
	case 304:
		return "Not Modified"
	case 307:
		return "Temporary Redirect"
	case 308:
		return "Permanent Redirect"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 408:
		return "Request Timeout"
	case 409:
		return "Conflict"
	case 410:
		return "Gone"
	case 413:
		return "Content Too Large"
	case 415:
		return "Unsupported Media Type"
	case 418:
		return "I'm a teapot"
	case 422:
		return "Unprocessable Content"
	case 429:
		return "Too Many Requests"
	case 451:
		return "Unavailable For Legal Reasons"
	case 500:
		return "Internal Server Error"
	case 501:
		return "Not Implemented"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	default:
		return ""
	}
}

// Request sends a one-shot request. Every option applies to that request; the
// session is created and released around it.
func Request(method, target string, opts ...Option) (*Response, error) {
	return RequestContext(context.Background(), method, target, opts...)
}

// RequestContext is Request with cancellation.
func RequestContext(ctx context.Context, method, target string, opts ...Option) (*Response, error) {
	session, err := NewSession(opts...)
	if err != nil {
		return nil, err
	}
	response, err := session.RequestContext(ctx, method, target)
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	if response.body != nil {
		// A streaming response owns the one-shot session until it is read or
		// closed.
		response.owner = session
	} else {
		_ = session.Close()
	}
	return response, nil
}

// Get sends a one-shot GET.
func Get(target string, opts ...Option) (*Response, error) {
	return Request("GET", target, opts...)
}

// GetContext sends a one-shot GET with cancellation.
func GetContext(ctx context.Context, target string, opts ...Option) (*Response, error) {
	return RequestContext(ctx, "GET", target, opts...)
}

// Post sends a one-shot POST.
func Post(target string, opts ...Option) (*Response, error) {
	return Request("POST", target, opts...)
}

// PostContext sends a one-shot POST with cancellation.
func PostContext(ctx context.Context, target string, opts ...Option) (*Response, error) {
	return RequestContext(ctx, "POST", target, opts...)
}

// Put sends a one-shot PUT.
func Put(target string, opts ...Option) (*Response, error) {
	return Request("PUT", target, opts...)
}

// Patch sends a one-shot PATCH.
func Patch(target string, opts ...Option) (*Response, error) {
	return Request("PATCH", target, opts...)
}

// Delete sends a one-shot DELETE.
func Delete(target string, opts ...Option) (*Response, error) {
	return Request("DELETE", target, opts...)
}

// Head sends a one-shot HEAD.
func Head(target string, opts ...Option) (*Response, error) {
	return Request("HEAD", target, opts...)
}

// Options sends a one-shot OPTIONS.
func Options(target string, opts ...Option) (*Response, error) {
	return Request("OPTIONS", target, opts...)
}

// Download fetches target and writes it to path.
func Download(target, path string, opts ...Option) (*Response, error) {
	session, err := NewSession(opts...)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.Download(target, path)
}
