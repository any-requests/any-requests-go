package requests

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// Job is a request running on the native library's own thread (curl_cffi's
// thread-based escape hatch). Start returns it immediately; Poll or Wait
// collects the result.
//
// While a job runs it occupies the session: other calls on that Session block
// until the job finishes or is closed, and a second Start fails with a busy
// error. Always Close a job (or Wait for it); dropping one without doing so
// leaves the session busy.
type Job struct {
	session *Session
	job     *rci.Job
	method  string
	target  string

	mu       sync.Mutex
	released bool
	finished bool
	text     string
}

// Start launches a request on the library's own thread and returns at once.
// It accepts the same options as Request except a streaming body (WithUpload
// is rejected). Call Poll, Wait or Close on the returned Job.
//
// The job takes the session for its lifetime; a second Start while one runs
// returns a busy error rather than waiting.
func (s *Session) Start(method, target string, opts ...Option) (*Job, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	if !s.mu.TryLock() {
		return nil, localizedError(fmt.Errorf("the session is busy with a running job or request"))
	}
	started := false
	defer func() {
		if !started {
			s.mu.Unlock()
		}
	}()
	if s.closed {
		return nil, sessionClosed()
	}
	if s.jobRunning {
		return nil, localizedError(fmt.Errorf("the session already has a running job"))
	}
	cfg, err := s.requestConfigLocked(method, target, opts)
	if err != nil {
		return nil, err
	}
	prepared, err := prepare(cfg)
	if err != nil {
		return nil, err
	}
	if prepared.upload != nil {
		return nil, localizedError(fmt.Errorf("Start does not accept WithUpload; use Request"))
	}
	options, err := requestOptions(cfg, prepared, s.profile)
	if err != nil {
		return nil, err
	}
	job, err := s.client.Start(prepared.method, prepared.url, options)
	if err != nil {
		return nil, localizedError(err)
	}
	s.jobRunning = true
	// The session lock stays held until the job finishes, which is how the
	// single-threaded native handle is kept to one caller at a time.
	started = true
	return &Job{session: s, job: job, method: prepared.method, target: prepared.url}, nil
}

// Poll checks once: done is false while the request runs, true once the result
// (or an error) is available. The first finished poll releases the session.
func (j *Job) Poll() (response *Response, done bool, err error) {
	if j == nil {
		return nil, true, localizedError(fmt.Errorf("nil job"))
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.finished {
		return j.decode()
	}
	if j.released {
		return nil, true, localizedError(fmt.Errorf("the job was closed before it finished"))
	}
	text, finished := j.job.PollRaw()
	if !finished {
		return nil, false, nil
	}
	j.text = text
	j.finished = true
	j.release()
	return j.decode()
}

// Wait polls until the job finishes or ctx is cancelled. Cancelling ctx only
// stops the wait; call Terminate to stop the native request as well.
func (j *Job) Wait(ctx context.Context) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		response, done, err := j.Poll()
		if done {
			return response, err
		}
		select {
		case <-ctx.Done():
			return nil, &RequestError{Kind: KindTerminated, Message: ctx.Err().Error(), Err: ctx.Err()}
		case <-ticker.C:
		}
	}
}

// Finished reports whether the job has produced its result.
func (j *Job) Finished() bool {
	if j == nil {
		return true
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.finished
}

// Terminate asks the native layer to stop the running request. Poll then
// returns a terminated error.
func (j *Job) Terminate() error {
	if j == nil || j.session == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	// Once the job is released its native request is gone; terminating now
	// would leave the flag set for the session's next request.
	if j.released {
		return nil
	}
	return j.session.client.Terminate()
}

// Close releases the job. A request still running is detached and finishes in
// the background with its result dropped; the session becomes usable again.
func (j *Job) Close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.release()
}

// decode turns the finished job's JSON into a Response. Call with j.mu held.
func (j *Job) decode() (*Response, bool, error) {
	response, requestErr, err := decodeReply(j.text)
	if err != nil {
		return nil, true, err
	}
	if requestErr != nil {
		requestErr.Method = j.method
		requestErr.URL = j.target
		return nil, true, requestErr
	}
	response.Request.Method = j.method
	if response.Request.URL == "" {
		response.Request.URL = j.target
	}
	return response, true, nil
}

// release frees the native job and gives the session back. Call with j.mu held.
func (j *Job) release() {
	if j.released || j.session == nil {
		return
	}
	j.released = true
	if j.job != nil {
		j.job.Free()
		j.job = nil
	}
	// Start took s.mu and never released it; handing it back here is what
	// lets the next request proceed.
	j.session.jobRunning = false
	j.session.mu.Unlock()
}
