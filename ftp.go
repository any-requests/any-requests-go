package requests

import (
	"fmt"
	"strings"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// FTPGet downloads one file over FTP or FTPS with the session's browser TLS
// fingerprint (native rci_ftp_get). The scheme selects the TLS form: ftp:// is
// plain, ftps:// is implicit TLS, ftpes:// (or ftps-explicit://) is explicit
// TLS. Options that apply: WithImpersonate (the profile), WithAuth (the
// credentials), WithCA (extra trust roots, PEM text) and WithAllowRedirects is
// ignored. The engine's FTP timeout is fixed at 30 seconds.
//
// A completed RETR reports status 226 with the file as the body; the body may
// be binary (Content carries the bytes).
func FTPGet(target string, opts ...Option) (*Response, error) {
	cfg, err := configFromOptions(opts)
	if err != nil {
		return nil, err
	}
	profile := cfg.Impersonate
	if profile == "" {
		profile = currentDefaultProfile()
	}
	user, password := "", ""
	if cfg.Auth != nil {
		user, password = cfg.Auth.Username, cfg.Auth.Password
	}
	reply, err := rci.FTPGet(profile, target, user, password, cfg.CA)
	if err != nil {
		return nil, newNativeError("", err.Error(), "GET", target)
	}
	return responseFromFTP(reply, target)
}

// FTPDownload fetches an FTP/FTPS URL and writes its body to path.
func FTPDownload(target, path string, opts ...Option) (*Response, error) {
	response, err := FTPGet(target, opts...)
	if err != nil {
		return nil, err
	}
	if err := response.Save(path); err != nil {
		return response, err
	}
	return response, nil
}

func configFromOptions(opts []Option) (*Config, error) {
	cfg := defaultConfig()
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, localizedError(err)
		}
	}
	return cfg, nil
}

func responseFromFTP(reply *rci.Response, target string) (*Response, error) {
	if reply == nil {
		return nil, localizedError(fmt.Errorf("FTP transfer returned no response"))
	}
	content, err := reply.Content()
	if err != nil {
		return nil, localizedError(err)
	}
	headers := &Headers{pairs: reply.Headers}
	response := &Response{
		StatusCode:  reply.Status,
		Status:      strings.TrimSpace(fmt.Sprintf("%d %s", reply.Status, ftpReason(reply.Status))),
		Reason:      ftpReason(reply.Status),
		HTTPVersion: reply.Version,
		URL:         reply.URL,
		Headers:     headers,
		Cached:      false,
		Content:     content,
		Request:     &RequestInfo{Method: "GET", URL: target},
	}
	if reply.BodyIsText {
		response.text = reply.Body
		response.hasText = true
	}
	return response, nil
}

func ftpReason(status int) string {
	switch status {
	case 226:
		return "transfer complete"
	case 150:
		return "opening data connection"
	default:
		return statusReason(status)
	}
}
