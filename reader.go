package requests

import (
	"bufio"
	"bytes"
	"io"
	"sync"
)

// streamChunk is one body slice (or the terminal error) from the native
// streaming callback.
type streamChunk struct {
	data []byte
	err  error
}

// chunkReader turns the native callback's chunk channel into an io.ReadCloser.
// Closing it aborts the transfer: the callback stops, the native call returns,
// and the feed goroutine exits.
type chunkReader struct {
	mu      sync.Mutex
	chunks  <-chan streamChunk
	current []byte
	err     error
	closed  bool
	done    chan struct{}
	abort   func()
}

func newChunkReader(chunks <-chan streamChunk, abort func()) *chunkReader {
	return &chunkReader{chunks: chunks, done: make(chan struct{}), abort: abort}
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		r.mu.Lock()
		if len(r.current) > 0 {
			n := copy(p, r.current)
			r.current = r.current[n:]
			r.mu.Unlock()
			return n, nil
		}
		if r.err != nil {
			err := r.err
			r.mu.Unlock()
			return 0, err
		}
		if r.closed {
			r.mu.Unlock()
			return 0, io.EOF
		}
		r.mu.Unlock()

		// Wait without holding the lock: Close must be able to interrupt a
		// Read that is parked waiting for the next chunk.
		select {
		case chunk, ok := <-r.chunks:
			r.mu.Lock()
			if !ok {
				r.err = io.EOF
				r.mu.Unlock()
				return 0, io.EOF
			}
			if chunk.err != nil {
				r.err = chunk.err
				r.mu.Unlock()
				return 0, chunk.err
			}
			if r.closed {
				r.mu.Unlock()
				return 0, io.EOF
			}
			r.current = chunk.data
			r.mu.Unlock()
		case <-r.done:
			return 0, io.EOF
		}
	}
}

func (r *chunkReader) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	abort := r.abort
	close(r.done)
	r.mu.Unlock()
	if abort != nil {
		abort()
	}
	return nil
}

// ContentIterator yields a body in fixed-size chunks. Next returns io.EOF when
// the body is finished.
type ContentIterator struct {
	reader io.Reader
	size   int
	buffer []byte
	err    error
}

// IterContent returns an iterator over the response body. size <= 0 uses 64 KiB.
func (r *Response) IterContent(size int) *ContentIterator {
	if size <= 0 {
		size = 64 * 1024
	}
	return &ContentIterator{reader: r.Reader(), size: size}
}

// Next returns the next chunk, or io.EOF.
func (it *ContentIterator) Next() ([]byte, error) {
	if it.err != nil {
		return nil, it.err
	}
	if it.buffer == nil {
		it.buffer = make([]byte, it.size)
	}
	n, err := it.reader.Read(it.buffer)
	if n > 0 {
		out := make([]byte, n)
		copy(out, it.buffer[:n])
		if err == io.EOF {
			it.err = io.EOF
		}
		return out, nil
	}
	if err == nil {
		err = io.EOF
	}
	it.err = err
	return nil, err
}

// Close releases the underlying body.
func (it *ContentIterator) Close() error {
	if closer, ok := it.reader.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// LineIterator yields a body line by line, like curl_cffi's iter_lines.
// Lines longer than bufio.MaxScanTokenSize are returned whole through
// ReadString.
type LineIterator struct {
	reader  *bufio.Reader
	pending []byte
	err     error
}

// IterLines returns a line iterator over the response body.
func (r *Response) IterLines() *LineIterator {
	reader := r.Reader()
	closer, _ := reader.(io.Closer)
	_ = closer
	return &LineIterator{reader: bufio.NewReader(reader)}
}

// Next returns the next line without its trailing newline, or io.EOF.
func (it *LineIterator) Next() ([]byte, error) {
	if it.err != nil {
		return nil, it.err
	}
	line, err := it.reader.ReadBytes('\n')
	if len(line) > 0 {
		line = bytes.TrimSuffix(line, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if err == io.EOF {
			it.err = io.EOF
		}
		return line, nil
	}
	if err == nil {
		err = io.EOF
	}
	it.err = err
	return nil, err
}
