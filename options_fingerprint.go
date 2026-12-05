package requests

import (
	"fmt"
	"strings"
	"time"
)

// This file exposes the fingerprint knobs the ABI accepts on top of a profile
// (curl_cffi's extra_fp), plus the WebSocket handshake settings. Each option
// works at session level (a default for every request) and at request level
// (that request alone).

func stringOption(set func(*Config, string), value string) Option {
	return func(c *Config) error {
		set(c, strings.TrimSpace(value))
		return nil
	}
}

func boolPointerOption(set func(*Config, *bool), value bool) Option {
	return func(c *Config) error {
		copied := value
		set(c, &copied)
		return nil
	}
}

// WithCiphers replaces the profile's TLS cipher list (BoringSSL names,
// colon-separated).
func WithCiphers(ciphers string) Option {
	return stringOption(func(c *Config, value string) { c.Ciphers = value }, ciphers)
}

// WithCurves replaces the profile's key-exchange groups (colon-separated).
func WithCurves(curves string) Option {
	return stringOption(func(c *Config, value string) { c.Curves = value }, curves)
}

// WithSigalgs replaces the signature algorithm list (colon-separated).
func WithSigalgs(sigalgs string) Option {
	return stringOption(func(c *Config, value string) { c.Sigalgs = value }, sigalgs)
}

// WithExtensionOrder sets the TLS extension permutation.
func WithExtensionOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.ExtensionOrder = value }, order)
}

// WithHeaderOrder sets the HTTP header order string.
func WithHeaderOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.HeaderOrder = value }, order)
}

// WithTargetName changes the name the handle records itself under.
func WithTargetName(name string) Option {
	return stringOption(func(c *Config, value string) { c.TargetName = value }, name)
}

// WithTLSMinVersion bounds the handshake's lowest TLS version ("1.2", "1.3").
func WithTLSMinVersion(version string) Option {
	return stringOption(func(c *Config, value string) { c.TLSMinVersion = value }, version)
}

// WithCertCompression sets the certificate compression algorithm.
func WithCertCompression(algorithm string) Option {
	return stringOption(func(c *Config, value string) { c.CertCompression = value }, algorithm)
}

// WithTrustAnchors sets the trust anchor ids to advertise.
func WithTrustAnchors(anchors string) Option {
	return stringOption(func(c *Config, value string) { c.TrustAnchors = value }, anchors)
}

// WithDelegatedCredentials sets the delegated credential blob to advertise.
func WithDelegatedCredentials(blob string) Option {
	return stringOption(func(c *Config, value string) { c.DelegatedCredentials = value }, blob)
}

// WithECHConfig sets a serialized ECHConfigList (base64) for a real
// Encrypted ClientHello.
func WithECHConfig(config string) Option {
	return stringOption(func(c *Config, value string) { c.ECHConfig = value }, config)
}

// WithFormBoundary selects the multipart boundary style ("webkit", "firefox").
func WithFormBoundary(style string) Option {
	return stringOption(func(c *Config, value string) { c.FormBoundary = value }, style)
}

// WithMultipartBoundary is an alias for WithFormBoundary.
func WithMultipartBoundary(style string) Option { return WithFormBoundary(style) }

// WithHTTP2Settings sets the HTTP/2 SETTINGS string.
func WithHTTP2Settings(settings string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP2Settings = value }, settings)
}

// WithHTTP2PseudoOrder sets the HTTP/2 pseudo-header order.
func WithHTTP2PseudoOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP2PseudoOrder = value }, order)
}

// WithHTTP2WindowUpdate sets the HTTP/2 WINDOW_UPDATE value.
func WithHTTP2WindowUpdate(value int) Option {
	return func(c *Config) error {
		if value < 0 {
			return fmt.Errorf("http2_window_update must not be negative")
		}
		c.HTTP2WindowUpdate = value
		return nil
	}
}

// WithHTTP2InitialWindowSize sets the HTTP/2 initial window size.
func WithHTTP2InitialWindowSize(value int) Option {
	return func(c *Config) error {
		if value < 0 {
			return fmt.Errorf("http2_initial_window_size must not be negative")
		}
		c.HTTP2InitialWindowSize = value
		return nil
	}
}

// WithHTTP2Streams sets the HTTP/2 concurrent-streams limit.
func WithHTTP2Streams(value int) Option {
	return func(c *Config) error {
		if value < 0 {
			return fmt.Errorf("http2_streams must not be negative")
		}
		c.HTTP2Streams = value
		return nil
	}
}

// WithHTTP2StreamWeight sets the outgoing HEADERS stream weight (1..256).
func WithHTTP2StreamWeight(weight int) Option {
	return func(c *Config) error {
		if weight < 1 || weight > 256 {
			return fmt.Errorf("http2_stream_weight must be in 1..256")
		}
		c.HTTP2StreamWeight = weight
		return nil
	}
}

// WithHTTP2StreamExclusive sets the outgoing HEADERS exclusive bit (0 or 1).
func WithHTTP2StreamExclusive(exclusive bool) Option {
	return func(c *Config) error {
		value := 0
		if exclusive {
			value = 1
		}
		c.HTTP2StreamExclusive = &value
		return nil
	}
}

// WithHTTP2NoPriority disables HTTP/2 priority signals.
func WithHTTP2NoPriority(disabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.HTTP2NoPriority = value }, disabled)
}

// WithHTTP3Settings sets the HTTP/3 SETTINGS string.
func WithHTTP3Settings(settings string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3Settings = value }, settings)
}

// WithHTTP3Curves sets the HTTP/3 key-exchange groups.
func WithHTTP3Curves(curves string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3Curves = value }, curves)
}

// WithHTTP3Sigalgs sets the HTTP/3 signature algorithms.
func WithHTTP3Sigalgs(sigalgs string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3Sigalgs = value }, sigalgs)
}

// WithHTTP3ExtensionOrder sets the QUIC-TLS extension permutation.
func WithHTTP3ExtensionOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3ExtensionOrder = value }, order)
}

// WithHTTP3PseudoOrder sets the HTTP/3 pseudo-header order.
func WithHTTP3PseudoOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3PseudoOrder = value }, order)
}

// WithHTTP3HeaderOrder sets the HTTP/3 header order.
func WithHTTP3HeaderOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.HTTP3HeaderOrder = value }, order)
}

// WithQUICCID sets the QUIC connection-id length/profile.
func WithQUICCID(cid string) Option {
	return stringOption(func(c *Config, value string) { c.QUICCID = value }, cid)
}

// WithQUICTransportParameters sets the QUIC transport parameter string.
func WithQUICTransportParameters(parameters string) Option {
	return stringOption(func(c *Config, value string) { c.QUICTransportParameters = value }, parameters)
}

// WithInitialPacketNumber sets the QUIC initial packet number.
func WithInitialPacketNumber(number int64) Option {
	return func(c *Config) error {
		if number < 0 {
			return fmt.Errorf("initial_packet_number must not be negative")
		}
		c.InitialPacketNumber = number
		return nil
	}
}

// WithKeySharesLimit caps the number of key shares sent.
func WithKeySharesLimit(limit int) Option {
	return func(c *Config) error {
		if limit < 0 {
			return fmt.Errorf("key_shares_limit must not be negative")
		}
		c.KeySharesLimit = limit
		return nil
	}
}

// WithKeyUsageNoCheck skips the key-usage check on a client certificate chain.
func WithKeyUsageNoCheck(skip bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.KeyUsageNoCheck = value }, skip)
}

// WithRecordSizeLimit sets the TLS record_size_limit extension value.
func WithRecordSizeLimit(limit int) Option {
	return func(c *Config) error {
		if limit < 0 {
			return fmt.Errorf("record_size_limit must not be negative")
		}
		c.RecordSizeLimit = limit
		return nil
	}
}

// WithGREASE enables or disables TLS GREASE values.
func WithGREASE(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.Grease = value }, enabled)
}

// WithPermuteExtensions adds a random TLS extension permutation.
func WithPermuteExtensions(permute bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.PermuteExtensions = value }, permute)
}

// WithPreSharedKey offers a TLS 1.3 pre-shared key.
func WithPreSharedKey(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.PreSharedKey = value }, enabled)
}

// WithALPS enables the ALPS extension.
func WithALPS(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.ALPS = value }, enabled)
}

// WithNewALPSCodepoint uses the new ALPS codepoint.
func WithNewALPSCodepoint(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.NewALPSCodepoint = value }, enabled)
}

// WithSessionTicket enables or disables the session_ticket extension.
func WithSessionTicket(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.SessionTicket = value }, enabled)
}

// WithSignedCertTimestamps enables or disables signed_certificate_timestamp.
func WithSignedCertTimestamps(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.SignedCertTimestamps = value }, enabled)
}

// WithStatusRequest enables or disables the status_request (OCSP) extension.
func WithStatusRequest(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.StatusRequest = value }, enabled)
}

// WithBaseHeaders keeps or drops the profile's own headers.
func WithBaseHeaders(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.BaseHeaders = value }, enabled)
}

// WithDefaultHeaders is WithBaseHeaders under curl_cffi's name.
func WithDefaultHeaders(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.DefaultHeaders = value }, enabled)
}

// WithStreamBufferChunks accepts curl_cffi's stream_buffer_chunks.
func WithStreamBufferChunks(chunks int) Option {
	return func(c *Config) error {
		if chunks < 0 {
			return fmt.Errorf("stream_buffer_chunks must not be negative")
		}
		c.StreamBufferChunks = chunks
		return nil
	}
}

// WithRetryJitter adds a random wait in [0, delay) before each retry.
func WithRetryJitter(delay time.Duration) Option {
	return func(c *Config) error {
		if delay < 0 {
			return fmt.Errorf("retry jitter must not be negative")
		}
		c.RetryJitter = delay
		return nil
	}
}

// WithRetryBackoff selects the retry backoff: "linear" or "exponential".
func WithRetryBackoff(mode string) Option {
	return func(c *Config) error {
		mode = strings.ToLower(strings.TrimSpace(mode))
		switch mode {
		case "":
		case "linear", "exponential":
			c.RetryBackoff = mode
		default:
			return fmt.Errorf("retry backoff must be linear or exponential, not %q", mode)
		}
		return nil
	}
}

// -- WebSocket settings ------------------------------------------------------

// WithSubprotocols sets the Sec-WebSocket-Protocol values for WSConnect.
func WithSubprotocols(protocols ...string) Option {
	return func(c *Config) error {
		c.Protocols = append([]string(nil), protocols...)
		return nil
	}
}

// WithBearer sets a bearer token for the WebSocket handshake.
func WithBearer(token string) Option {
	return stringOption(func(c *Config, value string) { c.Bearer = value }, token)
}

// WithMaxMessageSize caps a received WebSocket message.
func WithMaxMessageSize(size int) Option {
	return func(c *Config) error {
		if size < 0 {
			return fmt.Errorf("max_message_size must not be negative")
		}
		c.MaxMessageSize = size
		return nil
	}
}

// WithMaxFrameSize caps a received WebSocket frame.
func WithMaxFrameSize(size int) Option {
	return func(c *Config) error {
		if size < 0 {
			return fmt.Errorf("max_frame_size must not be negative")
		}
		c.MaxFrameSize = size
		return nil
	}
}

// WithReadBufferSize sets the WebSocket read buffer size.
func WithReadBufferSize(size int) Option {
	return func(c *Config) error {
		if size < 0 {
			return fmt.Errorf("read_buffer_size must not be negative")
		}
		c.ReadBufferSize = size
		return nil
	}
}

// WithWriteBufferSize sets the WebSocket write buffer size.
func WithWriteBufferSize(size int) Option {
	return func(c *Config) error {
		if size < 0 {
			return fmt.Errorf("write_buffer_size must not be negative")
		}
		c.WriteBufferSize = size
		return nil
	}
}

// WithMaxWriteBufferSize caps the WebSocket write buffer.
func WithMaxWriteBufferSize(size int) Option {
	return func(c *Config) error {
		if size < 0 {
			return fmt.Errorf("max_write_buffer_size must not be negative")
		}
		c.MaxWriteBufferSize = size
		return nil
	}
}

// WithAcceptUnmaskedFrames accepts unmasked frames from the peer.
func WithAcceptUnmaskedFrames(accept bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.AcceptUnmaskedFrames = value }, accept)
}

// WithWSHeaderOrder sets the WebSocket handshake's header order (comma
// separated names), the ws_* counterpart of WithHeaderOrder. Session-level:
// the handshake emulation lives on the handle.
func WithWSHeaderOrder(order string) Option {
	return stringOption(func(c *Config, value string) { c.WSHeaderOrder = value }, order)
}

// WithWSDisableTicket disables TLS session tickets on the WebSocket
// handshake. Session-level.
func WithWSDisableTicket(disabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.WSDisableTicket = value }, disabled)
}

// WithWSCertCompression sets the WebSocket handshake's certificate
// compression algorithms (e.g. "brotli"), independently of the HTTP TLS
// setting in WithCertCompression. Session-level.
func WithWSCertCompression(algorithms string) Option {
	return stringOption(func(c *Config, value string) { c.WSCertCompression = value }, algorithms)
}

// WithSNI sets the certificate name and SNI for TLSConnect.
func WithSNI(name string) Option {
	return stringOption(func(c *Config, value string) { c.SNI = value }, name)
}

// WithALPN sets the ALPN list for TLSConnect. WithALPN() sends no ALPN; not
// calling it keeps the profile's own list.
func WithALPN(protocols ...string) Option {
	return func(c *Config) error {
		if protocols == nil {
			protocols = []string{}
		}
		c.ALPN = append([]string{}, protocols...)
		return nil
	}
}
