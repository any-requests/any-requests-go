//go:build cgo

package rci

// Raw response text for the calls whose JSON is decoded by a higher layer.
// These wrappers exist because a request error is still a JSON object: the
// public package needs the `kind` field, not just the message the typed
// methods return.

// RequestOptionsRaw is rci_request_with_options without JSON decoding.
func (c *Client) RequestOptionsRaw(method, url, optionsJSON string) (string, error) {
	if err := c.check(); err != nil {
		return "", err
	}
	return cRequestWithOptions(c.handle, method, url, optionsJSON), nil
}

// RequestUploadRaw is rci_request_upload without JSON decoding.
func (c *Client) RequestUploadRaw(method, url, optionsJSON string, source ReadSource) (string, error) {
	if err := c.check(); err != nil {
		return "", err
	}
	holder := &goReadSource{source: source, capacity: 64 * 1024}
	text := cRequestUpload(c.handle, method, url, optionsJSON, holder)
	if holder.trouble != nil {
		return text, holder.trouble
	}
	return text, nil
}
