package requests

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// WSMessage is one WebSocket frame. Kind is "text", "binary", "ping", "pong"
// or "close"; for a close frame CloseCode and CloseReason carry the peer's
// code and reason.
type WSMessage struct {
	Kind        string
	Data        []byte
	CloseCode   int
	CloseReason string
}

// Text returns the payload as a string.
func (m *WSMessage) Text() string {
	if m == nil {
		return ""
	}
	return string(m.Data)
}

// IsText reports a text frame.
func (m *WSMessage) IsText() bool { return m != nil && m.Kind == "text" }

// IsBinary reports a binary frame.
func (m *WSMessage) IsBinary() bool { return m != nil && m.Kind == "binary" }

// IsClose reports a close frame.
func (m *WSMessage) IsClose() bool { return m != nil && m.Kind == "close" }

// WSHandlers is the callback set for WSConnectHandlers; Run drives the receive
// loop and dispatches to them. The callbacks run on the goroutine that called
// Run, so they may call SendText/SendBinary/Ping/Pong/Close directly.
type WSHandlers struct {
	OnOpen    func(*WebSocket)
	OnMessage func(*WebSocket, *WSMessage)
	OnError   func(*WebSocket, error)
	OnClose   func(*WebSocket, int, string)
}

// WebSocket is an open socket. Its native handle allows one socket and one
// thread: use the session for the WebSocket alone until it is closed, do not
// issue HTTP requests through the same Session meanwhile, and do not call Recv
// from another goroutine while Run is active.
type WebSocket struct {
	session  *Session
	socket   *rci.WebSocket
	handlers *WSHandlers

	mu             sync.Mutex
	closeCode      int
	closeReason    string
	closedNotified bool
	running        atomic.Bool
}

// WSConnect opens a WebSocket through the session's emulated client
// (curl_cffi's ws_connect). Options set the handshake: WithHeader(s),
// WithCookie(s), WithQuery/WithParams, WithAuth/WithBearer, WithTimeout,
// WithProxy/WithProxyAuth, WithInterface, WithSubprotocols and the size
// limits.
func (s *Session) WSConnect(target string, opts ...Option) (*WebSocket, error) {
	return s.wsConnect(target, nil, opts...)
}

// WSConnectHandlers opens a WebSocket with callbacks and returns it; call Run
// to drive the receive loop and dispatch frames.
func (s *Session) WSConnectHandlers(target string, handlers *WSHandlers, opts ...Option) (*WebSocket, error) {
	if handlers == nil {
		return nil, localizedError(fmt.Errorf("WSConnectHandlers needs a handler set"))
	}
	return s.wsConnect(target, handlers, opts...)
}

func (s *Session) wsConnect(target string, handlers *WSHandlers, opts ...Option) (*WebSocket, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	cfg, err := s.requestConfig("GET", target, opts)
	if err != nil {
		return nil, err
	}
	headers := cfg.Headers.Items()
	options := websocketOptions(cfg)

	ws := &WebSocket{session: s, handlers: handlers}

	// The handshake is serialised with the session's other native calls. In
	// callback mode this lock is not held across the socket's lifetime: Run
	// dispatches callbacks without it, so a callback can call back in.
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, sessionClosed()
	}
	if handlers != nil {
		// The native on_open fires inside the open call, before ws.socket is
		// assigned; record it and run the handler once the socket is usable
		// (curl_cffi's on_open may send immediately).
		opened := false
		socket, openErr := s.client.WSOpenCallbacks(target, headers, options, &rci.WSCallbacks{
			OnOpen: func() {
				opened = true
			},
			OnMessage: func(kind int, payload []byte) {
				message := &WSMessage{Kind: wsKindName(kind), Data: payload}
				if message.Kind == "close" {
					message.CloseReason = string(payload)
				}
				if handlers.OnMessage != nil {
					handlers.OnMessage(ws, message)
				}
			},
			OnError: func(text string) {
				if handlers.OnError != nil {
					handlers.OnError(ws, wsNativeError(errors.New(text), target))
				}
			},
			OnClose: func(code int, reason string) {
				ws.mu.Lock()
				ws.closeCode = code
				ws.closeReason = reason
				ws.closedNotified = true
				ws.mu.Unlock()
				if handlers.OnClose != nil {
					handlers.OnClose(ws, code, reason)
				}
			},
		})
		s.mu.Unlock()
		if openErr != nil {
			return nil, wsNativeError(openErr, target)
		}
		ws.socket = socket
		if opened && handlers.OnOpen != nil {
			handlers.OnOpen(ws)
		}
		return ws, nil
	}
	socket, openErr := s.client.WSConnectWithOptions(target, headers, options)
	s.mu.Unlock()
	if openErr != nil {
		return nil, wsNativeError(openErr, target)
	}
	ws.socket = socket
	return ws, nil
}

// websocketOptions builds rci_websocket_open_with_options' object.
func websocketOptions(cfg *Config) map[string]any {
	options := map[string]any{}
	if cfg.Auth != nil {
		options["auth"] = [2]string{cfg.Auth.Username, cfg.Auth.Password}
	}
	if cfg.Bearer != "" {
		options["bearer"] = cfg.Bearer
	}
	if pairs := cookiePairs(cfg.Cookies); len(pairs) > 0 {
		options["cookies"] = pairs
	}
	if pairs := queryPairs(cfg.Params); len(pairs) > 0 {
		options["params"] = pairs
	}
	if cfg.Timeout > 0 {
		options["timeout_ms"] = cfg.Timeout.Milliseconds()
	}
	if cfg.Interface != "" {
		options["interface"] = cfg.Interface
	}
	if cfg.Proxy != "" {
		options["proxy"] = cfg.Proxy
	}
	if cfg.ProxyAuth != nil {
		options["proxy_auth"] = [2]string{cfg.ProxyAuth.Username, cfg.ProxyAuth.Password}
	}
	if len(cfg.Protocols) > 0 {
		options["protocols"] = cfg.Protocols
	}
	if cfg.MaxMessageSize > 0 {
		options["max_message_size"] = cfg.MaxMessageSize
	}
	if cfg.MaxFrameSize > 0 {
		options["max_frame_size"] = cfg.MaxFrameSize
	}
	if cfg.ReadBufferSize > 0 {
		options["read_buffer_size"] = cfg.ReadBufferSize
	}
	if cfg.WriteBufferSize > 0 {
		options["write_buffer_size"] = cfg.WriteBufferSize
	}
	if cfg.MaxWriteBufferSize > 0 {
		options["max_write_buffer_size"] = cfg.MaxWriteBufferSize
	}
	if cfg.AcceptUnmaskedFrames != nil {
		options["accept_unmasked_frames"] = *cfg.AcceptUnmaskedFrames
	}
	return options
}

// SendText sends a UTF-8 text frame.
func (w *WebSocket) SendText(text string) error { return w.SendKind("text", []byte(text)) }

// Send is an alias for SendText.
func (w *WebSocket) Send(text string) error { return w.SendText(text) }

// SendBinary sends a binary frame.
func (w *WebSocket) SendBinary(data []byte) error { return w.SendKind("binary", data) }

// Ping sends a ping frame.
func (w *WebSocket) Ping(payload []byte) error { return w.SendKind("ping", payload) }

// Pong sends a pong frame.
func (w *WebSocket) Pong(payload []byte) error { return w.SendKind("pong", payload) }

// SendKind sends a frame of an explicit kind: "text", "binary", "ping" or
// "pong".
func (w *WebSocket) SendKind(kind string, payload []byte) error {
	if w == nil || w.socket == nil {
		return localizedError(fmt.Errorf("websocket is not open"))
	}
	if err := w.socket.SendKind(kind, payload); err != nil {
		return wsNativeError(err, "")
	}
	return nil
}

// Recv blocks until the next frame arrives. It is the polled counterpart of
// Run and must not be used from another goroutine while Run is active.
func (w *WebSocket) Recv() (*WSMessage, error) {
	if w == nil || w.socket == nil {
		return nil, localizedError(fmt.Errorf("websocket is not open"))
	}
	frame, err := w.socket.Receive()
	if err != nil {
		return nil, wsNativeError(err, "")
	}
	message := &WSMessage{Kind: frame.Kind, Data: frame.Payload}
	if frame.Kind == "close" {
		w.mu.Lock()
		w.closeCode = w.socket.CloseCode()
		w.closeReason = w.socket.CloseReason()
		message.CloseCode = w.closeCode
		message.CloseReason = w.closeReason
		w.mu.Unlock()
	}
	return message, nil
}

// Next is Recv under an iterator-friendly name.
func (w *WebSocket) Next() (*WSMessage, error) { return w.Recv() }

// Run drives the receive loop until the socket closes, dispatching frames to
// the handlers registered with WSConnectHandlers (curl_cffi's run_forever).
func (w *WebSocket) Run() error {
	if w == nil || w.socket == nil || w.handlers == nil {
		return localizedError(fmt.Errorf("Run needs a socket opened with WSConnectHandlers"))
	}
	if !w.running.CompareAndSwap(false, true) {
		return localizedError(fmt.Errorf("the socket is already running"))
	}
	defer w.running.Store(false)
	if err := w.socket.Run(); err != nil {
		return wsNativeError(err, "")
	}
	return nil
}

// Running reports whether Run is driving the socket.
func (w *WebSocket) Running() bool { return w != nil && w.running.Load() }

// Close sends a close frame (code 0 means the normal 1000) and drops the
// socket. A close the application initiates still reports OnClose to the
// handlers, once. It is safe to call more than once.
func (w *WebSocket) Close(code int, reason string) error {
	if w == nil || w.socket == nil {
		return nil
	}
	if code == 0 {
		code = 1000
	}
	if err := w.socket.Close(code, reason); err != nil {
		return wsNativeError(err, "")
	}
	w.socket = nil
	w.mu.Lock()
	alreadyNotified := w.closedNotified
	if !alreadyNotified {
		w.closeCode = code
		w.closeReason = reason
		w.closedNotified = true
	}
	handlers := w.handlers
	w.mu.Unlock()
	if !alreadyNotified && handlers != nil && handlers.OnClose != nil {
		handlers.OnClose(w, code, reason)
	}
	return nil
}

// CloseNormal closes with code 1000 and no reason.
func (w *WebSocket) CloseNormal() error { return w.Close(1000, "") }

// CloseCode is the last close frame's code (0 before one arrives).
func (w *WebSocket) CloseCode() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeCode
}

// CloseReason is the last close frame's reason.
func (w *WebSocket) CloseReason() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeReason
}

func wsKindName(kind int) string {
	switch kind {
	case 1:
		return "text"
	case 2:
		return "binary"
	case 3:
		return "ping"
	case 4:
		return "pong"
	case 5:
		return "close"
	default:
		return fmt.Sprintf("kind-%d", kind)
	}
}

func wsNativeError(err error, target string) error {
	if err == nil {
		return nil
	}
	var requestErr *RequestError
	if errors.As(err, &requestErr) {
		return requestErr
	}
	return newNativeError("", err.Error(), "", target)
}

// WSURL builds a ws:// or wss:// URL from an http:// or https:// one, for
// callers that keep a single base URL for both HTTP and WebSocket traffic.
func WSURL(target string) string {
	switch {
	case len(target) >= 7 && target[:7] == "http://":
		return "ws://" + target[7:]
	case len(target) >= 8 && target[:8] == "https://":
		return "wss://" + target[8:]
	default:
		return target
	}
}
