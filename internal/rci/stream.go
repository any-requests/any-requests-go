//go:build cgo

package rci

/*
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>

typedef struct RciClient RciClient;
typedef void (RciHeadCallback)(void *userdata, uint16_t status,
                               const char *version, const char *url,
                               const char *headers_json);
typedef int (RciChunkCallback)(void *userdata, const uint8_t *bytes, size_t length);

extern char *rci_request_stream(RciClient *handle, const char *method, const char *url,
                                const char *headers_json, const char *body,
                                RciHeadCallback head, RciChunkCallback chunk,
                                void *userdata);

// The Go callbacks are exported by stream_callbacks.go. cgo does not allow a
// function definition in the same preamble as //export, so the trampoline
// lives in this file.
extern void rciGoStreamHead(void *userdata, uint16_t status, const char *version,
                            const char *url, const char *headers_json);
extern int rciGoStreamChunk(void *userdata, const uint8_t *bytes, size_t length);

static char *rci_stream_go(RciClient *handle, const char *method, const char *url,
                           const char *headers_json, const char *body, long long id) {
    return rci_request_stream(handle, method, url, headers_json, body,
                              rciGoStreamHead, rciGoStreamChunk, (void *)(uintptr_t)id);
}
*/
import "C"

import (
	"sync"
)

// StreamEvents receives a response incrementally from RequestStream. OnHead
// runs once before the first chunk; OnChunk runs for every body slice and
// returns false to abort the transfer.
type StreamEvents struct {
	OnHead  func(status int, version, url, headersJSON string)
	OnChunk func(chunk []byte) bool
}

var (
	streamSinksMu sync.Mutex
	streamSinks   = map[int64]*StreamEvents{}
	nextStreamID  int64
)

func putStreamSink(events *StreamEvents) int64 {
	streamSinksMu.Lock()
	defer streamSinksMu.Unlock()
	nextStreamID++
	streamSinks[nextStreamID] = events
	return nextStreamID
}

func streamSink(id int64) *StreamEvents {
	streamSinksMu.Lock()
	defer streamSinksMu.Unlock()
	return streamSinks[id]
}

func dropStreamSink(id int64) {
	streamSinksMu.Lock()
	defer streamSinksMu.Unlock()
	delete(streamSinks, id)
}

// RequestStream sends a request and hands the body back incrementally. The
// returned string is the ABI's JSON (normally "{}", or {"aborted":true}).
func (c *Client) RequestStream(method, url string, headers [][2]string, body string, events *StreamEvents) (string, error) {
	if err := c.check(); err != nil {
		return "", err
	}
	name, doneName := cstring(method)
	defer doneName()
	target, doneTarget := cstring(url)
	defer doneTarget()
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
	// The raw JSON goes back untouched: an error reply is still a JSON object
	// and the caller needs its `kind` field, which the message alone loses.
	return takeString(C.rci_stream_go(c.handle, name, target, encodedHeaders, payload, C.longlong(id))), nil
}
