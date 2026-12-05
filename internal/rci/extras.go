//go:build cgo

package rci

/*
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>

typedef struct RciClient RciClient;
typedef struct RciTlsStream RciTlsStream;
typedef void (*RciHeadCallback)(void *userdata, uint16_t status,
                                const char *version, const char *url,
                                const char *headers_json);
typedef int (*RciChunkCallback)(void *userdata, const uint8_t *bytes, size_t length);

extern char *rci_ftp_get(const char *profile, const char *url, const char *user,
                         const char *password, const char *ca_pem);
extern char *rci_protocol_run(const char *profile, const char *url,
                              const char *action_json, const char *ca_pem);

extern RciTlsStream *rci_tls_connect(const char *profile, const char *host,
                                     unsigned short port, const char *sni,
                                     const char *alpn_json);
extern RciTlsStream *rci_tls_connect_with_ca(const char *profile, const char *host,
                                             unsigned short port, const char *sni,
                                             const char *alpn_json, const char *ca_pem);
extern int64_t rci_tls_read(RciTlsStream *stream, unsigned char *buffer, size_t length);
extern int64_t rci_tls_write(RciTlsStream *stream, const unsigned char *buffer, size_t length);
extern void rci_tls_shutdown(RciTlsStream *stream);
extern void rci_tls_free(RciTlsStream *stream);

extern char *rci_http3_stream(RciClient *handle, const char *addr, const char *method,
                              const char *host, const char *path, const char *headers_json,
                              const char *body, RciHeadCallback head,
                              RciChunkCallback chunk, void *userdata);

// The Go stream callbacks are exported by stream_callbacks.go. cgo cannot
// define a function in a preamble whose file also has //export, so the
// trampoline lives here.
extern void rciGoStreamHead(void *userdata, uint16_t status, const char *version,
                            const char *url, const char *headers_json);
extern int rciGoStreamChunk(void *userdata, const uint8_t *bytes, size_t length);

static char *rci_http3_stream_go(RciClient *handle, const char *addr, const char *method,
                                 const char *host, const char *path, const char *headers_json,
                                 const char *body, long long id) {
    return rci_http3_stream(handle, addr, method, host, path, headers_json, body,
                            rciGoStreamHead, rciGoStreamChunk, (void *)(uintptr_t)id);
}
*/
import "C"

import (
	"fmt"
	"io"
	"runtime"
	"unsafe"
)

// FTPGet downloads one URL over FTP/FTPS (rci_ftp_get). The scheme decides the
// TLS form: ftp:// is plain, ftps:// implicit TLS, ftpes:// /
// ftps-explicit:// explicit TLS. `user` and `password` override credentials
// the URL carries; both may be empty. `caPEM` adds extra trust roots (the full
// PEM text, not a path) and may be empty.
func FTPGet(profile, url, user, password, caPEM string) (*Response, error) {
	name, doneName := cstring(profile)
	defer doneName()
	target, doneTarget := cstring(url)
	defer doneTarget()
	userText, doneUser := cstring(user)
	defer doneUser()
	passwordText, donePassword := cstring(password)
	defer donePassword()
	ca, doneCA := cstring(caPEM)
	defer doneCA()
	return decodeResponse(takeString(C.rci_ftp_get(name, target, userText, passwordText, ca)))
}

// ProtocolRun runs one non-HTTP exchange with the profile's TLS fingerprint
// (rci_protocol_run): SMTP, IMAP, POP3, LDAP, MQTT or RTSP. `url` selects the
// protocol and its TLS form; actionJSON is the protocol's parameters ("" for
// the defaults). The reply stays raw JSON: every protocol has its own shape.
func ProtocolRun(profile, url, actionJSON, caPEM string) (string, error) {
	name, doneName := cstring(profile)
	defer doneName()
	target, doneTarget := cstring(url)
	defer doneTarget()
	action, doneAction := cstring(actionJSON)
	defer doneAction()
	ca, doneCA := cstring(caPEM)
	defer doneCA()
	return takeString(C.rci_protocol_run(name, target, action, ca)), nil
}

// TLSStream is a raw TLS connection driven by a profile's ClientHello
// (rci_tls_connect). It is not an HTTP connection: whatever protocol rides on
// top is the caller's. One stream belongs to one goroutine.
type TLSStream struct {
	handle *C.RciTlsStream
	closed bool
}

// TLSConnect opens host:port and performs the profile's TLS handshake. `sni`
// is the SNI and the certificate name. `alpn` selects the ALPN list: nil keeps
// the profile's own list (a browser profile sends h2/http1.1), an empty
// non-nil slice sends none. `caPEM` adds extra trust roots ("" for the system
// roots only).
func TLSConnect(profile, host string, port int, sni string, alpn []string, caPEM string) (*TLSStream, error) {
	name, doneName := cstring(profile)
	defer doneName()
	hostText, doneHost := cstring(host)
	defer doneHost()
	sniText, doneSNI := cstring(sni)
	defer doneSNI()
	alpnJSON := ""
	if alpn != nil {
		encoded, err := jsonMarshal(alpn)
		if err != nil {
			return nil, err
		}
		alpnJSON = encoded
	}
	alpnText, doneALPN := cstring(alpnJSON)
	defer doneALPN()
	ca, doneCA := cstring(caPEM)
	defer doneCA()

	var handle *C.RciTlsStream
	if caPEM == "" {
		handle = C.rci_tls_connect(name, hostText, C.ushort(port), sniText, alpnText)
	} else {
		handle = C.rci_tls_connect_with_ca(name, hostText, C.ushort(port), sniText, alpnText, ca)
	}
	if handle == nil {
		message := lastError()
		if message == "" {
			message = "rci_tls_connect returned NULL"
		}
		return nil, fmt.Errorf("%s", message)
	}
	return &TLSStream{handle: handle}, nil
}

// Read reads decrypted bytes. It returns io.EOF at the end of the stream.
func (s *TLSStream) Read(p []byte) (int, error) {
	if s == nil || s.closed || s.handle == nil {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	n := C.rci_tls_read(s.handle, (*C.uchar)(unsafe.Pointer(&p[0])), C.size_t(len(p)))
	runtime.KeepAlive(p)
	if n < 0 {
		return 0, fmt.Errorf("%s", lastError())
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

// Write writes all of p, looping when the record layer accepts a short write.
func (s *TLSStream) Write(p []byte) (int, error) {
	if s == nil || s.closed || s.handle == nil {
		return 0, fmt.Errorf("rci: TLS stream is closed")
	}
	written := 0
	for written < len(p) {
		var pointer *C.uchar
		if len(p) > written {
			pointer = (*C.uchar)(unsafe.Pointer(&p[written]))
		}
		n := C.rci_tls_write(s.handle, pointer, C.size_t(len(p)-written))
		runtime.KeepAlive(p)
		if n < 0 {
			return written, fmt.Errorf("%s", lastError())
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
		written += int(n)
	}
	return written, nil
}

// Shutdown sends close_notify and drops the record layer. The stream cannot be
// read or written afterwards; Close still needs to be called.
func (s *TLSStream) Shutdown() {
	if s == nil || s.closed || s.handle == nil {
		return
	}
	C.rci_tls_shutdown(s.handle)
}

// Close shuts the stream down and releases it. Calling it twice is safe.
func (s *TLSStream) Close() error {
	if s == nil || s.closed || s.handle == nil {
		return nil
	}
	C.rci_tls_shutdown(s.handle)
	C.rci_tls_free(s.handle)
	s.handle = nil
	s.closed = true
	return nil
}

// HTTP3Stream sends one request over QUIC with callbacks (rci_http3_stream).
// addr is the QUIC peer ("host:port"), host the SNI/:authority, path the
// target. The returned string is the ABI's response JSON.
func (c *Client) HTTP3Stream(
	addr, method, host, path string,
	headers [][2]string,
	body string,
	events *StreamEvents,
) (string, error) {
	if err := c.check(); err != nil {
		return "", err
	}
	address, doneAddress := cstring(addr)
	defer doneAddress()
	name, doneName := cstring(method)
	defer doneName()
	authority, doneAuthority := cstring(host)
	defer doneAuthority()
	resource, doneResource := cstring(path)
	defer doneResource()
	headersJSON := ""
	if len(headers) > 0 {
		encoded, err := jsonMarshal(headers)
		if err != nil {
			return "", err
		}
		headersJSON = encoded
	}
	encodedHeaders, doneHeaders := cstring(headersJSON)
	defer doneHeaders()
	payload, doneBody := cstring(body)
	defer doneBody()

	id := putStreamSink(events)
	defer dropStreamSink(id)
	return takeString(C.rci_http3_stream_go(c.handle, address, name, authority, resource,
		encodedHeaders, payload, C.longlong(id))), nil
}
