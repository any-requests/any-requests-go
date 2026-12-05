package requests

import (
	"io"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// TLSStream is a raw TLS connection whose ClientHello comes from a browser
// profile (native rci_tls_connect). It is not HTTP: the caller speaks whatever
// protocol rides on the stream (SMTP, IMAP, a custom line protocol) while the
// TLS fingerprint stays that of the profile.
//
// One stream belongs to one goroutine. Close it with Close.
type TLSStream struct {
	stream  *rci.TLSStream
	profile string
	alpn    []string
}

// TLSConnect opens host:port and performs the profile's TLS handshake.
// WithImpersonate selects the profile (the default profile by default),
// WithSNI sets the certificate name, WithALPN sets the ALPN list (nil keeps the
// profile's own list, WithALPN() sends none) and WithCA adds extra trust roots.
func TLSConnect(host string, port int, opts ...Option) (*TLSStream, error) {
	cfg, err := configFromOptions(opts)
	if err != nil {
		return nil, err
	}
	if port <= 0 || port > 65535 {
		return nil, localizedError(errInvalidPort(port))
	}
	profile := cfg.Impersonate
	if profile == "" {
		profile = currentDefaultProfile()
	}
	sni := cfg.SNI
	if sni == "" {
		sni = host
	}
	stream, err := rci.TLSConnect(profile, host, port, sni, cfg.ALPN, cfg.CA)
	if err != nil {
		return nil, newNativeError("", err.Error(), "", "tls://"+host)
	}
	return &TLSStream{stream: stream, profile: profile, alpn: append([]string(nil), cfg.ALPN...)}, nil
}

// Profile is the profile whose ClientHello the stream sends.
func (t *TLSStream) Profile() string {
	if t == nil {
		return ""
	}
	return t.profile
}

// ALPN is the negotiated ALPN list the connection was asked for (nil when the
// profile's own list was used).
func (t *TLSStream) ALPN() []string {
	if t == nil {
		return nil
	}
	return append([]string(nil), t.alpn...)
}

// Read reads decrypted bytes; io.EOF ends the stream.
func (t *TLSStream) Read(p []byte) (int, error) {
	if t == nil || t.stream == nil {
		return 0, io.EOF
	}
	return t.stream.Read(p)
}

// Write writes all of p.
func (t *TLSStream) Write(p []byte) (int, error) {
	if t == nil || t.stream == nil {
		return 0, io.ErrClosedPipe
	}
	return t.stream.Write(p)
}

// Shutdown sends close_notify and drops the record layer. Close still needs to
// be called.
func (t *TLSStream) Shutdown() {
	if t != nil && t.stream != nil {
		t.stream.Shutdown()
	}
}

// Close shuts the stream down and releases it. Calling it twice is safe.
func (t *TLSStream) Close() error {
	if t == nil || t.stream == nil {
		return nil
	}
	err := t.stream.Close()
	t.stream = nil
	return err
}

func errInvalidPort(port int) error {
	return &RequestError{Kind: KindInvalid, Message: "port must be in 1..65535", Code: 43}
}
