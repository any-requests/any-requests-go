package tests

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	requests "github.com/cc11001100/crawler-requests/requests-go"
)

// wsServer is a minimal RFC 6455 echo server: text and binary frames echo
// back, pings become pongs, and a close frame is answered with a close.
type wsServer struct {
	server *httptest.Server
	seen   struct {
		mu         sync.Mutex
		header     string
		protocols  string
		closeCode  int
		closeText  string
		echoedKind []string
	}
}

func newWSServer(t *testing.T) *wsServer {
	t.Helper()
	echoServer := &wsServer{}
	echoServer.server = httptest.NewServer(http.HandlerFunc(echoServer.handle))
	t.Cleanup(echoServer.server.Close)
	return echoServer
}

func (s *wsServer) URL() string { return s.server.URL + "/ws" }

func (s *wsServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/ws" && r.URL.Path != "/ws-close" {
		http.NotFound(w, r)
		return
	}
	s.seen.mu.Lock()
	s.seen.header = r.Header.Get("X-Ws-Test")
	s.seen.protocols = r.Header.Get("Sec-WebSocket-Protocol")
	s.seen.mu.Unlock()

	connection, buffered, err := w.(http.Hijacker).Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer connection.Close()

	key := r.Header.Get("Sec-WebSocket-Key")
	digest := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	accept := base64.StdEncoding.EncodeToString(digest[:])
	response := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if selected := firstProtocol(r.Header.Get("Sec-WebSocket-Protocol")); selected != "" {
		response += "Sec-WebSocket-Protocol: " + selected + "\r\n"
	}
	response += "\r\n"
	if _, err := io.WriteString(buffered, response); err != nil {
		return
	}
	if err := buffered.Flush(); err != nil {
		return
	}
	if r.URL.Path == "/ws-close" {
		closePayload := []byte{0x0f, 0xa0} // 4000
		closePayload = append(closePayload, []byte("bye")...)
		_ = writeWSFrame(buffered.Writer, 0x8, closePayload)
		_ = buffered.Flush()
		return
	}

	for {
		opcode, payload, err := readWSFrame(buffered.Reader)
		if err != nil {
			return
		}
		switch opcode {
		case 0x1, 0x2:
			s.seen.mu.Lock()
			if opcode == 0x1 {
				s.seen.echoedKind = append(s.seen.echoedKind, "text")
			} else {
				s.seen.echoedKind = append(s.seen.echoedKind, "binary")
			}
			s.seen.mu.Unlock()
			if err := writeWSFrame(buffered.Writer, opcode, payload); err != nil {
				return
			}
			if err := buffered.Flush(); err != nil {
				return
			}
		case 0x9:
			if err := writeWSFrame(buffered.Writer, 0xA, payload); err != nil {
				return
			}
			if err := buffered.Flush(); err != nil {
				return
			}
		case 0x8:
			code, reason := parseWSClose(payload)
			s.seen.mu.Lock()
			s.seen.closeCode = code
			s.seen.closeText = reason
			s.seen.mu.Unlock()
			_ = writeWSFrame(buffered.Writer, 0x8, payload)
			_ = buffered.Flush()
			return
		}
	}
}

func firstProtocol(header string) string {
	for _, entry := range strings.Split(header, ",") {
		if trimmed := strings.TrimSpace(entry); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseWSClose(payload []byte) (int, string) {
	if len(payload) < 2 {
		return 0, ""
	}
	return int(binary.BigEndian.Uint16(payload[:2])), string(payload[2:])
}

// readWSFrame reads one client frame, unmasking it.
func readWSFrame(reader *bufio.Reader) (byte, []byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(reader, header); err != nil {
		return 0, nil, err
	}
	opcode := header[0] & 0x0f
	masked := header[1]&0x80 != 0
	length := int(header[1] & 0x7f)
	switch length {
	case 126:
		extended := make([]byte, 2)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint16(extended))
	case 127:
		extended := make([]byte, 8)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint64(extended))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(reader, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for index := range payload {
			payload[index] ^= mask[index%4]
		}
	}
	return opcode, payload, nil
}

// writeWSFrame writes an unmasked server frame.
func writeWSFrame(writer *bufio.Writer, opcode byte, payload []byte) error {
	header := []byte{0x80 | opcode}
	switch {
	case len(payload) < 126:
		header = append(header, byte(len(payload)))
	case len(payload) <= 0xffff:
		header = append(header, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 127)
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(payload)))
		header = append(header, size[:]...)
	}
	if _, err := writer.Write(header); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := writer.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func TestWebSocketEcho(t *testing.T) {
	server := newWSServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	// http/https URLs are accepted and upgraded to ws/wss.
	socket, err := session.WSConnect(server.URL(),
		requests.WithHeader("X-Ws-Test", "yes"),
		requests.WithSubprotocols("chat", "superchat"),
	)
	if err != nil {
		t.Fatalf("ws connect: %v", err)
	}
	defer socket.CloseNormal()

	if err := socket.SendText("hello"); err != nil {
		t.Fatalf("send text: %v", err)
	}
	message, err := socket.Recv()
	if err != nil {
		t.Fatalf("recv text: %v", err)
	}
	if !message.IsText() || message.Text() != "hello" {
		t.Fatalf("text frame = %#v", message)
	}

	binary := []byte{0x00, 0x01, 0xff, 'x'}
	if err := socket.SendBinary(binary); err != nil {
		t.Fatalf("send binary: %v", err)
	}
	message, err = socket.Recv()
	if err != nil {
		t.Fatalf("recv binary: %v", err)
	}
	if !message.IsBinary() || !bytes.Equal(message.Data, binary) {
		t.Fatalf("binary frame = %#v", message)
	}

	if err := socket.Ping([]byte("are-you-there")); err != nil {
		t.Fatalf("ping: %v", err)
	}
	message, err = socket.Recv()
	if err != nil {
		t.Fatalf("recv pong: %v", err)
	}
	if message.Kind != "pong" || message.Text() != "are-you-there" {
		t.Fatalf("pong frame = %#v", message)
	}

	server.seen.mu.Lock()
	header := server.seen.header
	protocols := server.seen.protocols
	server.seen.mu.Unlock()
	if header != "yes" {
		t.Fatalf("handshake header = %q", header)
	}
	if !strings.Contains(protocols, "chat") {
		t.Fatalf("subprotocols = %q", protocols)
	}
}

func TestWebSocketHandlers(t *testing.T) {
	server := newWSServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	var (
		mu       sync.Mutex
		opened   bool
		messages []string
		closed   bool
	)
	socket, err := session.WSConnectHandlers(server.URL(), &requests.WSHandlers{
		OnOpen: func(socket *requests.WebSocket) {
			mu.Lock()
			opened = true
			mu.Unlock()
			// Sending from on_open must work, as in curl_cffi.
			if err := socket.SendText("from-open"); err != nil {
				t.Errorf("send from on_open: %v", err)
			}
		},
		OnMessage: func(socket *requests.WebSocket, message *requests.WSMessage) {
			mu.Lock()
			messages = append(messages, message.Text())
			first := len(messages) == 1
			mu.Unlock()
			if first {
				if err := socket.CloseNormal(); err != nil {
					t.Errorf("close from on_message: %v", err)
				}
			}
		},
		OnClose: func(socket *requests.WebSocket, code int, reason string) {
			mu.Lock()
			closed = true
			mu.Unlock()
		},
		OnError: func(socket *requests.WebSocket, err error) {
			t.Errorf("websocket error: %v", err)
		},
	})
	if err != nil {
		t.Fatalf("ws connect: %v", err)
	}
	defer socket.CloseNormal()

	if err := socket.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !opened {
		t.Fatalf("on_open did not fire")
	}
	if len(messages) == 0 || messages[0] != "from-open" {
		t.Fatalf("messages = %v", messages)
	}
	if !closed {
		t.Fatalf("on_close did not fire")
	}
	if socket.CloseCode() != 1000 {
		t.Fatalf("close code = %d", socket.CloseCode())
	}
}

func TestWebSocketServerClose(t *testing.T) {
	server := newWSServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()

	socket, err := session.WSConnect(server.server.URL + "/ws-close")
	if err != nil {
		t.Fatalf("ws connect: %v", err)
	}
	defer socket.CloseNormal()

	message, err := socket.Recv()
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	if !message.IsClose() || message.CloseCode != 4000 || message.CloseReason != "bye" {
		t.Fatalf("close frame = %#v", message)
	}
	if socket.CloseCode() != 4000 || socket.CloseReason() != "bye" {
		t.Fatalf("socket close = %d/%q", socket.CloseCode(), socket.CloseReason())
	}
}

func TestWSURL(t *testing.T) {
	cases := map[string]string{
		"http://example.com/socket":  "ws://example.com/socket",
		"https://example.com/socket": "wss://example.com/socket",
		"ws://example.com/socket":    "ws://example.com/socket",
		"wss://example.com/socket":   "wss://example.com/socket",
	}
	for input, expected := range cases {
		if got := requests.WSURL(input); got != expected {
			t.Fatalf("WSURL(%q) = %q, want %q", input, got, expected)
		}
	}
}

func TestWebSocketConnectionRefused(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	if _, err := session.WSConnect("ws://" + address + "/ws"); err == nil {
		t.Fatalf("connecting to a closed port should fail")
	}
}
