package requests

import (
	"fmt"
	"strings"
)

// HTTP3Route sends one regular request over HTTP/3 with an explicitly named
// QUIC peer (native per-request "http3" object). It is the alternative to
// WithHTTPVersion("v3"), which derives the peer from the URL; the two cannot
// be combined.
//
// Unlike the HTTP3Do streaming entry point this rides the ordinary request
// path, so headers, cookies, auth, params, retries and the response object
// behave as for any other request.
type HTTP3Route struct {
	// Addr is the QUIC peer as host:port. It is required.
	Addr string
	// Host overrides the :authority and SNI (default: the URL's host).
	Host string
	// Path overrides the request target (default: the URL's path).
	Path string
	// Fallback lets the request continue over the handle's normal HTTP/1.1-or-2
	// path when QUIC fails to connect (curl's CURL_HTTP_VERSION_V3 instead of
	// V3ONLY).
	Fallback bool
	// FollowRedirects follows a QUIC response's redirect to another http(s)
	// location.
	FollowRedirects bool
	// RedirectOn3xx follows a redirect even when the status is not a 3xx, as
	// curl_cffi's redirect_on_3xx=False does.
	RedirectOn3xx bool
}

// WithHTTP3Route attaches an explicit QUIC peer to the request. It is a
// request-level option; combining it with WithStream is an error (use HTTP3Do
// for a streaming HTTP/3 body), and only profiles carrying a QUIC
// configuration can send HTTP/3.
func WithHTTP3Route(route HTTP3Route) Option {
	return func(c *Config) error {
		route.Addr = strings.TrimSpace(route.Addr)
		if route.Addr == "" {
			return fmt.Errorf("HTTP3Route.Addr (host:port) is required")
		}
		copied := route
		c.HTTP3Route = &copied
		return nil
	}
}

// WithHTTP3Peer sends the request over HTTP/3 to addr without overriding the
// authority or path: WithHTTP3Route(HTTP3Route{Addr: addr}).
func WithHTTP3Peer(addr string) Option {
	return WithHTTP3Route(HTTP3Route{Addr: addr})
}

// isHTTP3Version reports whether a WithHTTPVersion value selects the QUIC
// request path.
func isHTTP3Version(version string) bool {
	switch strings.ToLower(strings.TrimSpace(version)) {
	case "3", "3only", "http/3", "h3", "v3", "v3only":
		return true
	default:
		return false
	}
}
