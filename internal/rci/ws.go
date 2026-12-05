//go:build cgo

package rci

/*
#include <stddef.h>
#include <stdint.h>

typedef struct RciClient RciClient;
typedef void (*RciWsOpenCallback)(void *userdata);
typedef void (*RciWsMessageCallback)(void *userdata, int kind, const uint8_t *bytes, size_t length);
typedef void (*RciWsTextCallback)(void *userdata, const char *text);
typedef void (*RciWsCloseCallback)(void *userdata, uint16_t code, const char *reason);

extern char *rci_websocket_open_with_callbacks(RciClient *handle, const char *url,
                                               const char *headers_json, const char *options_json,
                                               RciWsOpenCallback on_open,
                                               RciWsMessageCallback on_message,
                                               RciWsTextCallback on_error,
                                               RciWsCloseCallback on_close,
                                               void *userdata);
extern char *rci_websocket_run(RciClient *handle);

// The callbacks are exported by stream_callbacks.go; this shim hands their
// addresses to C (cgo cannot pass a Go function pointer directly).
extern void rciGoWsOpen(void *userdata);
extern void rciGoWsMessage(void *userdata, int kind, const uint8_t *bytes, size_t length);
extern void rciGoWsError(void *userdata, const char *text);
extern void rciGoWsClose(void *userdata, uint16_t code, const char *reason);

static char *rci_ws_open_callbacks_go(RciClient *handle, const char *url,
                                      const char *headers_json, const char *options_json,
                                      long long id) {
    return rci_websocket_open_with_callbacks(handle, url, headers_json, options_json,
                                             rciGoWsOpen, rciGoWsMessage, rciGoWsError,
                                             rciGoWsClose, (void *)(uintptr_t)id);
}

static char *rci_ws_run_go(RciClient *handle) {
    return rci_websocket_run(handle);
}
*/
import "C"

import (
	"fmt"
	"sync"
)

// WSCallbacks is the callback set for WSOpenCallbacks. OnOpen runs once after
// the handshake, OnMessage for every frame until a close, OnError with an
// error's text, and OnClose once when the socket closes. Message kinds are 1
// text, 2 binary, 3 ping, 4 pong and 5 close.
type WSCallbacks struct {
	OnOpen    func()
	OnMessage func(kind int, payload []byte)
	OnError   func(message string)
	OnClose   func(code int, reason string)
}

var (
	wsSinksMu sync.Mutex
	wsSinks   = map[int64]*WSCallbacks{}
	nextWsID  int64
)

func putWsSink(callbacks *WSCallbacks) int64 {
	wsSinksMu.Lock()
	defer wsSinksMu.Unlock()
	nextWsID++
	wsSinks[nextWsID] = callbacks
	return nextWsID
}

func wsSink(id int64) *WSCallbacks {
	wsSinksMu.Lock()
	defer wsSinksMu.Unlock()
	return wsSinks[id]
}

func dropWsSink(id int64) {
	wsSinksMu.Lock()
	defer wsSinksMu.Unlock()
	delete(wsSinks, id)
}

// WSOpenCallbacks opens a WebSocket with callbacks registered (curl_cffi's
// ws_connect callbacks). The callbacks run on the thread that calls Run;
// OnOpen fires during this call. `options` is the websocket options object.
func (c *Client) WSOpenCallbacks(url string, headers [][2]string, options any, callbacks *WSCallbacks) (*WebSocket, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	target, doneTarget := cstring(url)
	defer doneTarget()
	headersJSON := ""
	if len(headers) > 0 {
		encoded, err := jsonMarshal(headers)
		if err != nil {
			return nil, err
		}
		headersJSON = encoded
	}
	encodedHeaders, doneHeaders := cstring(headersJSON)
	defer doneHeaders()
	optionsJSON := ""
	if options != nil {
		encoded, err := jsonMarshal(options)
		if err != nil {
			return nil, err
		}
		optionsJSON = encoded
	}
	encodedOptions, doneOptions := cstring(optionsJSON)
	defer doneOptions()

	id := putWsSink(callbacks)
	reply := takeString(C.rci_ws_open_callbacks_go(c.handle, target, encodedHeaders, encodedOptions, C.longlong(id)))
	if message, ok := errorField(reply); ok {
		dropWsSink(id)
		return nil, fmt.Errorf("%s", message)
	}
	// The sink stays registered: the frames are dispatched while Run drives
	// the socket, long after this call returns.
	return &WebSocket{client: c, sinkID: id}, nil
}

// Run drives the socket's receive loop until it closes, dispatching frames to
// the callbacks registered by WSOpenCallbacks (curl_cffi's run_forever). It
// releases the callback registration when the loop ends.
func (w *WebSocket) Run() error {
	if w == nil || w.client == nil {
		return fmt.Errorf("rci: websocket is nil")
	}
	if err := w.client.check(); err != nil {
		w.releaseSink()
		return err
	}
	defer w.releaseSink()
	reply := takeString(C.rci_ws_run_go(w.client.handle))
	if message, ok := errorField(reply); ok {
		return fmt.Errorf("%s", message)
	}
	return nil
}
