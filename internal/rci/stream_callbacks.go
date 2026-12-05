//go:build cgo

package rci

/*
#include <stddef.h>
#include <stdint.h>
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

//export rciGoStreamHead
func rciGoStreamHead(userdata unsafe.Pointer, status C.uint16_t, version *C.char, url *C.char, headersJSON *C.char) {
	events := streamSink(int64(uintptr(userdata)))
	if events == nil || events.OnHead == nil {
		return
	}
	events.OnHead(int(status), C.GoString(version), C.GoString(url), C.GoString(headersJSON))
}

// The WebSocket callback trampolines (rci_websocket_open_with_callbacks).
// kinds: 1 text, 2 binary, 3 ping, 4 pong, 5 close.

//export rciGoWsOpen
func rciGoWsOpen(userdata unsafe.Pointer) {
	if callbacks := wsSink(int64(uintptr(userdata))); callbacks != nil && callbacks.OnOpen != nil {
		callbacks.OnOpen()
	}
}

//export rciGoWsMessage
func rciGoWsMessage(userdata unsafe.Pointer, kind C.int, bytes *C.uint8_t, length C.size_t) {
	callbacks := wsSink(int64(uintptr(userdata)))
	if callbacks == nil || callbacks.OnMessage == nil {
		return
	}
	var payload []byte
	if length > 0 {
		payload = make([]byte, int(length))
		copy(payload, unsafe.Slice((*byte)(unsafe.Pointer(bytes)), int(length)))
	}
	callbacks.OnMessage(int(kind), payload)
}

//export rciGoWsError
func rciGoWsError(userdata unsafe.Pointer, text *C.char) {
	if callbacks := wsSink(int64(uintptr(userdata))); callbacks != nil && callbacks.OnError != nil {
		callbacks.OnError(C.GoString(text))
	}
}

//export rciGoWsClose
func rciGoWsClose(userdata unsafe.Pointer, code C.uint16_t, reason *C.char) {
	if callbacks := wsSink(int64(uintptr(userdata))); callbacks != nil && callbacks.OnClose != nil {
		callbacks.OnClose(int(code), C.GoString(reason))
	}
}

//export rciGoStreamChunk
func rciGoStreamChunk(userdata unsafe.Pointer, bytes *C.uint8_t, length C.size_t) C.int {
	events := streamSink(int64(uintptr(userdata)))
	if events == nil || events.OnChunk == nil {
		return 0
	}
	if length == 0 {
		return 0
	}
	chunk := make([]byte, int(length))
	copy(chunk, unsafe.Slice((*byte)(unsafe.Pointer(bytes)), int(length)))
	if !events.OnChunk(chunk) {
		return 1
	}
	return 0
}

// streamHead is the decoded head callback payload. The headers arrive as the
// ABI's JSON array of [name, value] pairs.
type streamHead struct {
	Status  int
	Version string
	URL     string
	Headers [][2]string
}

func decodeStreamHead(status int, version, url, headersJSON string) streamHead {
	head := streamHead{Status: status, Version: version, URL: url}
	if headersJSON != "" {
		_ = json.Unmarshal([]byte(headersJSON), &head.Headers)
	}
	return head
}
