package requests

import (
	"encoding/json"
	"fmt"

	"github.com/cc11001100/crawler-requests/requests-go/internal/rci"
)

// ProtocolResult is one non-HTTP protocol exchange (SMTP, IMAP, POP3, LDAP,
// MQTT or RTSP). Which fields carry data depends on the protocol: SMTP reports
// Status and Lines (greeting, EHLO reply, final reply) plus StartTLS; IMAP and
// POP3 report Status, Lines and Greeting; LDAP, MQTT and RTSP report Status and
// OK; RTSP also has Line. Raw holds the untouched JSON object.
type ProtocolResult struct {
	Status   int
	Version  string
	Lines    []string
	Greeting string
	StartTLS bool
	OK       bool
	Line     string
	Raw      map[string]any
}

// ProtocolRun runs one non-HTTP exchange with the profile's TLS fingerprint
// (native rci_protocol_run). The URL selects the protocol and its TLS form:
// smtp:// is STARTTLS, smtps:// implicit, and likewise imap(s), pop3(s),
// ldap(s), mqtt(s) and rtsp(s).
//
// `action` carries the protocol's parameters and may be nil:
//
//   - SMTP: {"from":"a@b","to":["c@d"],"subject":"s","body":"t"} plus
//     "ehlo_name".
//   - IMAP/POP3: {"command":"CAPABILITY"} (IMAP) or {"command":"RETR 1"}.
//   - MQTT, LDAP, RTSP: {}.
//
// WithTimeout sets "timeout_ms" when action does not, WithSNI sets "sni", and
// WithCA supplies extra trust roots (PEM text). WithImpersonate selects the
// profile.
func ProtocolRun(target string, action any, opts ...Option) (*ProtocolResult, error) {
	cfg, err := configFromOptions(opts)
	if err != nil {
		return nil, err
	}
	profile := cfg.Impersonate
	if profile == "" {
		profile = currentDefaultProfile()
	}
	payload := map[string]any{}
	if action != nil {
		encoded, err := json.Marshal(action)
		if err != nil {
			return nil, localizedError(fmt.Errorf("encode protocol action: %w", err))
		}
		if err := json.Unmarshal(encoded, &payload); err != nil {
			return nil, localizedError(fmt.Errorf("protocol action must be an object: %w", err))
		}
	}
	if _, set := payload["timeout_ms"]; !set && cfg.Timeout > 0 {
		payload["timeout_ms"] = cfg.Timeout.Milliseconds()
	}
	if _, set := payload["sni"]; !set && cfg.SNI != "" {
		payload["sni"] = cfg.SNI
	}
	actionJSON := ""
	if len(payload) > 0 {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, localizedError(err)
		}
		actionJSON = string(encoded)
	}
	text, err := rci.ProtocolRun(profile, target, actionJSON, cfg.CA)
	if err != nil {
		return nil, newNativeError("", err.Error(), "", target)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, localizedError(fmt.Errorf("protocol reply is not JSON: %w (%s)", err, text))
	}
	if message, ok := raw["error"].(string); ok {
		return nil, newNativeError("", message, "", target)
	}
	result := &ProtocolResult{Raw: raw}
	result.Status = intField(raw, "status")
	result.Version = stringField(raw, "version")
	result.Greeting = stringField(raw, "greeting")
	result.Line = stringField(raw, "line")
	result.OK, _ = raw["ok"].(bool)
	result.StartTLS, _ = raw["starttls"].(bool)
	if lines, ok := raw["lines"].([]any); ok {
		for _, line := range lines {
			if text, ok := line.(string); ok {
				result.Lines = append(result.Lines, text)
			}
		}
	}
	return result, nil
}

func stringField(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return value
}

func intField(object map[string]any, key string) int {
	switch value := object[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return 0
	}
}
