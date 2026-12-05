package requests

// Activity is what the session's native handle recorded during its life:
// cookie changes and redirect history, oldest first (rci_client_activity).
type Activity struct {
	// Cookies lists the cookie jar operations the handle performed, in the
	// native layer's own textual form.
	Cookies []string
	// Redirects lists the redirect hops the handle followed.
	Redirects []string
}

// LastHeaders returns the headers of the most recent response the session
// received (rci_client_last_headers). It is useful when the caller kept only a
// Response's body, or wants the headers a redirect chain finished with.
func (s *Session) LastHeaders() (*Headers, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}
	pairs, err := s.client.LastHeaders()
	if err != nil {
		return nil, localizedError(err)
	}
	return &Headers{pairs: pairs}, nil
}

// Activity returns the session's cookie and redirect history.
func (s *Session) Activity() (*Activity, error) {
	if s == nil {
		return nil, sessionClosed()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, sessionClosed()
	}
	recorded, err := s.client.Activity()
	if err != nil {
		return nil, localizedError(err)
	}
	activity := &Activity{
		Cookies:   append([]string(nil), recorded.Cookies...),
		Redirects: append([]string(nil), recorded.Redirects...),
	}
	return activity, nil
}
