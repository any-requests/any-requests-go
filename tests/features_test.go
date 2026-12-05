package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	requests "github.com/cc11001100/crawler-requests/requests-go"
)

func TestStartJob(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	job, err := session.Start(http.MethodGet, server.URL+"/echo", requests.WithQuery("a", "1"))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		response, done, err := job.Poll()
		if done {
			if err != nil {
				t.Fatalf("poll: %v", err)
			}
			got := decodeEcho(t, response)
			if got.Query["a"][0] != "1" {
				t.Fatalf("query = %v", got.Query)
			}
			if response.Request == nil || response.Request.Method != http.MethodGet {
				t.Fatalf("request info = %+v", response.Request)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// The session is free again after the job finished.
	response, err := session.Get(server.URL + "/final")
	if err != nil {
		t.Fatalf("reuse session: %v", err)
	}
	if response.Text() != "final" {
		t.Fatalf("body = %q", response.Text())
	}
}

func TestStartJobWait(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	job, err := session.Start(http.MethodPost, server.URL+"/echo", requests.WithTextBody("job-body"))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	response, err := job.Wait(ctx)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if got := decodeEcho(t, response); got.Body != "job-body" {
		t.Fatalf("body = %q", got.Body)
	}
	if !job.Finished() {
		t.Fatalf("job should be finished")
	}
}

func TestStartRejectsUploadAndSecondJob(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	if _, err := session.Start(http.MethodPost, server.URL+"/echo",
		requests.WithUpload(bytes.NewReader([]byte("streamed")))); err == nil {
		t.Fatalf("WithUpload should be rejected by Start")
	}

	job, err := session.Start(http.MethodGet, server.URL+"/slow")
	if err != nil {
		t.Fatalf("start slow: %v", err)
	}
	if _, err := session.Start(http.MethodGet, server.URL+"/final"); err == nil {
		t.Fatalf("a second concurrent job should be rejected")
	}
	if err := job.Terminate(); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := job.Wait(ctx); err == nil {
		t.Fatalf("a terminated job should return an error")
	}
	if err := session.ResetTerminate(); err != nil {
		t.Fatalf("reset terminate: %v", err)
	}
	if _, err := session.Get(server.URL + "/final"); err != nil {
		t.Fatalf("session after terminate: %v", err)
	}
}

func TestSessionMeta(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	if _, err := session.Get(server.URL + "/set-cookie"); err != nil {
		t.Fatalf("get set-cookie: %v", err)
	}
	headers, err := session.LastHeaders()
	if err != nil {
		t.Fatalf("last headers: %v", err)
	}
	if got := headers.Get("Content-Type"); got == "" {
		t.Fatalf("last headers lack Content-Type: %v", headers.Items())
	}

	if _, err := session.Get(server.URL+"/redirect/4", requests.WithAllowRedirects(true)); err != nil {
		t.Fatalf("get redirect: %v", err)
	}
	activity, err := session.Activity()
	if err != nil {
		t.Fatalf("activity: %v", err)
	}
	if len(activity.Redirects) == 0 {
		t.Fatalf("activity should record the redirect chain")
	}
	if len(activity.Cookies) == 0 {
		t.Fatalf("activity should record the cookie change")
	}
}

func TestSessionHandleKnobs(t *testing.T) {
	session, err := requests.NewSession(
		requests.WithFollowSafe(true),
		requests.WithProxyCredentialNoReuse(true),
		requests.WithWSHeaderOrder("host,user-agent"),
		requests.WithWSDisableTicket(true),
		requests.WithWSCertCompression("brotli"),
	)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	options, err := session.HandleOptions()
	if err != nil {
		t.Fatalf("handle options: %v", err)
	}
	if options["follow_safe"] != true {
		t.Fatalf("follow_safe = %v", options["follow_safe"])
	}
	if options["proxy_credential_no_reuse"] != true {
		t.Fatalf("proxy_credential_no_reuse = %v", options["proxy_credential_no_reuse"])
	}
	if options["ws_header_order"] != "host,user-agent" {
		t.Fatalf("ws_header_order = %v", options["ws_header_order"])
	}
	if options["ws_disable_ticket"] != true {
		t.Fatalf("ws_disable_ticket = %v", options["ws_disable_ticket"])
	}
	if options["ws_cert_compression"] != "brotli" {
		t.Fatalf("ws_cert_compression = %v", options["ws_cert_compression"])
	}
}

func TestFingerprintOptionsPassThrough(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(requests.WithImpersonate("chrome150"))
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	// Every option here must survive the native parser (unknown keys are
	// rejected) and still produce a normal request.
	response, err := session.Get(server.URL+"/echo",
		requests.WithCiphers("ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256"),
		requests.WithCurves("X25519:P-256"),
		requests.WithSigalgs("ecdsa_secp256r1_sha256:rsa_pss_rsae_sha256"),
		requests.WithExtensionOrder("0-5-10-13-43"),
		requests.WithHeaderOrder("host,user-agent,accept"),
		requests.WithTLSMinVersion("1.2"),
		requests.WithCertCompression("brotli"),
		requests.WithHTTP2Settings("1:65536;2:0;4:6291456;6:262144"),
		requests.WithHTTP2PseudoOrder("masp"),
		requests.WithHTTP2WindowUpdate(15663105),
		requests.WithHTTP2InitialWindowSize(6291456),
		requests.WithHTTP2Streams(1000),
		requests.WithHTTP2StreamWeight(256),
		requests.WithHTTP2StreamExclusive(true),
		requests.WithHTTP2NoPriority(true),
		requests.WithKeySharesLimit(2),
		requests.WithKeyUsageNoCheck(true),
		requests.WithRecordSizeLimit(16385),
		requests.WithGREASE(true),
		requests.WithPermuteExtensions(true),
		requests.WithPreSharedKey(true),
		requests.WithALPS(true),
		requests.WithNewALPSCodepoint(true),
		requests.WithSessionTicket(true),
		requests.WithSignedCertTimestamps(true),
		requests.WithStatusRequest(true),
		requests.WithStreamBufferChunks(1),
		requests.WithSNI("example.com"),
	)
	if err != nil {
		t.Fatalf("get with fingerprint options: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body %.300q", response.StatusCode, response.Text())
	}
	if got := decodeEcho(t, response); got.Method != http.MethodGet {
		t.Fatalf("method = %q", got.Method)
	}
}

func TestHTTP3Route(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	if _, err := session.Get(server.URL+"/echo", requests.WithHTTP3Route(requests.HTTP3Route{})); err == nil {
		t.Fatalf("a route without an Addr should be rejected")
	} else if !errors.Is(err, requests.ErrInvalidOption) {
		t.Fatalf("empty Addr error = %v", err)
	}

	// The native parser must accept the encoded "http3" object: a peer that
	// cannot even be resolved fails during the transfer, not while parsing.
	// (A live-but-silent UDP peer would work too, but native gives QUIC its own
	// handshake deadline, so the test would wait ~30s for it.)
	_, err = session.Get(server.URL+"/echo",
		requests.WithHTTP3Route(requests.HTTP3Route{Addr: "no-such-host.invalid:443"}),
		requests.WithTimeout(5*time.Second),
	)
	if err == nil {
		t.Fatalf("an unresolvable QUIC peer should fail")
	}
	if strings.Contains(err.Error(), "invalid request options") {
		t.Fatalf("native rejected the http3 object: %v", err)
	}

	// fallback: true continues over the handle's normal path when QUIC fails.
	response, err := session.Get(server.URL+"/final",
		requests.WithHTTP3Route(requests.HTTP3Route{Addr: "no-such-host.invalid:443", Fallback: true}),
		requests.WithTimeout(5*time.Second),
	)
	if err != nil {
		t.Fatalf("fallback request: %v", err)
	}
	if response.Text() != "final" {
		t.Fatalf("fallback body = %q", response.Text())
	}

	// A route is request-level: naming one on NewSession must not fail the
	// handle build (native has no handle-level http3 field) nor turn later
	// requests into HTTP/3 ones.
	session2, err := requests.NewSession(
		requests.WithHTTP3Route(requests.HTTP3Route{Addr: "no-such-host.invalid:443"}),
	)
	if err != nil {
		t.Fatalf("session with a request-level route: %v", err)
	}
	defer session2.Close()
	response, err = session2.Get(server.URL + "/final")
	if err != nil {
		t.Fatalf("plain request on a session with a route: %v", err)
	}
	if response.Text() != "final" {
		t.Fatalf("plain body = %q", response.Text())
	}
}

func TestHTTP3Validation(t *testing.T) {
	if _, err := requests.HTTP3Do(nil); err == nil {
		t.Fatalf("nil request should fail")
	}
	if _, err := requests.HTTP3Do(&requests.HTTP3Request{}); err == nil {
		t.Fatalf("missing Addr should fail")
	}
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	if _, err := session.Get("https://example.com/",
		requests.WithStream(true),
		requests.WithHTTP3Route(requests.HTTP3Route{Addr: "example.com:443"}),
	); err == nil {
		t.Fatalf("a route with a streaming request should be rejected")
	}
	if _, err := session.Get("https://example.com/",
		requests.WithStream(true),
		requests.WithHTTPVersion(requests.HTTPVersion3Only),
	); err == nil {
		t.Fatalf("http_version v3 with a streaming request should be rejected")
	}
	if _, err := session.Get("https://example.com/",
		requests.WithHTTP3Route(requests.HTTP3Route{Addr: "example.com:443"}),
		requests.WithHTTPVersion(requests.HTTPVersion3Only),
	); !errors.Is(err, requests.ErrInvalidOption) {
		t.Fatalf("route plus http_version v3 error = %v", err)
	}
}

func TestTLSStream(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "tls-stream-ok")
	}))
	defer tlsServer.Close()

	addr := tlsServer.Listener.Addr().(*net.TCPAddr)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw})
	stream, err := requests.TLSConnect(addr.IP.String(), addr.Port,
		requests.WithCA(string(certPEM)), requests.WithALPN())
	if err != nil {
		t.Fatalf("tls connect: %v", err)
	}
	defer stream.Close()

	request := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", addr.IP.String())
	if _, err := stream.Write([]byte(request)); err != nil {
		t.Fatalf("write: %v", err)
	}
	received, err := io.ReadAll(stream)
	if err != nil && len(received) == 0 {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(received), "tls-stream-ok") {
		t.Fatalf("response = %.300q", received)
	}
}

func TestTLSStreamInvalidPort(t *testing.T) {
	if _, err := requests.TLSConnect("127.0.0.1", 0); err == nil {
		t.Fatalf("port 0 should be rejected")
	}
	if _, err := requests.TLSConnect("127.0.0.1", 70000); err == nil {
		t.Fatalf("port 70000 should be rejected")
	}
}

// ftpTestServer is the smallest FTP server that satisfies the native client:
// greeting, USER/PASS, TYPE, CWD, EPSV with a lazily opened data connection,
// RETR and QUIT.
type ftpTestServer struct {
	payload []byte

	mu      sync.Mutex
	user    string
	pass    string
	retriev string
}

func newFTPServer(t *testing.T, payload []byte) (*ftpTestServer, string) {
	t.Helper()
	server := &ftpTestServer{payload: payload}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(conn)
		}
	}()
	return server, listener.Addr().String()
}

func (s *ftpTestServer) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	reply := func(format string, args ...any) {
		_, _ = fmt.Fprintf(conn, format+"\r\n", args...)
	}
	reply("220 ftp test ready")

	var dataListener net.Listener
	var dataConnector chan net.Conn
	closeData := func() {
		if dataListener != nil {
			_ = dataListener.Close()
			dataListener = nil
		}
		dataConnector = nil
	}
	defer closeData()

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		command, argument := line, ""
		if index := strings.IndexByte(line, ' '); index >= 0 {
			command, argument = line[:index], line[index+1:]
		}
		switch strings.ToUpper(command) {
		case "USER":
			s.mu.Lock()
			s.user = argument
			s.mu.Unlock()
			reply("331 password required")
		case "PASS":
			s.mu.Lock()
			s.pass = argument
			s.mu.Unlock()
			reply("230 logged in")
		case "FEAT":
			reply("211 End")
		case "TYPE", "CWD", "OPTS", "MODE", "PWD":
			reply("200 ok")
		case "EPSV":
			closeData()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				reply("425 cannot open data connection")
				continue
			}
			dataListener = listener
			accepted := make(chan net.Conn, 1)
			dataConnector = accepted
			go func() {
				connection, err := listener.Accept()
				if err == nil {
					accepted <- connection
				}
			}()
			port := listener.Addr().(*net.TCPAddr).Port
			reply("229 Entering Extended Passive Mode (|||%d|)", port)
		case "RETR":
			s.mu.Lock()
			s.retriev = argument
			s.mu.Unlock()
			reply("150 Opening data connection")
			if dataConnector == nil {
				reply("425 no data connection")
				continue
			}
			var connection net.Conn
			select {
			case connection = <-dataConnector:
			case <-time.After(5 * time.Second):
				reply("425 data connection timed out")
				continue
			}
			_, _ = connection.Write(s.payload)
			_ = connection.Close()
			closeData()
			reply("226 Transfer complete")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("200 ok")
		}
	}
}

func TestFTPGet(t *testing.T) {
	payload := []byte("ftp-payload\x00\x01\x02")
	server, address := newFTPServer(t, payload)

	response, err := requests.FTPGet("ftp://"+address+"/dir/file.bin",
		requests.WithAuth("alice", "s3cret"))
	if err != nil {
		t.Fatalf("ftp get: %v", err)
	}
	if response.StatusCode != 226 {
		t.Fatalf("status = %d (%s)", response.StatusCode, response.Status)
	}
	if !bytes.Equal(response.Content, payload) {
		t.Fatalf("body = %q", response.Content)
	}
	server.mu.Lock()
	user, pass, retrieved := server.user, server.pass, server.retriev
	server.mu.Unlock()
	if user != "alice" || pass != "s3cret" {
		t.Fatalf("credentials = %q/%q", user, pass)
	}
	// The client may CWD into /dir and RETR the bare name.
	if retrieved != "/dir/file.bin" && retrieved != "file.bin" {
		t.Fatalf("retrieved = %q", retrieved)
	}
}

func TestFTPGetConnectionRefused(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	if _, err := requests.FTPGet("ftp://" + address + "/file"); err == nil {
		t.Fatalf("connection to a closed port should fail")
	}
}
