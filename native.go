package requests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
)

// handleOptions builds the rci_client_new_with_options object from a session
// configuration.
func handleOptions(cfg *Config) (map[string]any, error) {
	options := map[string]any{}
	if cfg.Timeout > 0 {
		options["timeout_ms"] = cfg.Timeout.Milliseconds()
	}
	if cfg.ConnectTimeout > 0 {
		options["connect_timeout_ms"] = cfg.ConnectTimeout.Milliseconds()
	}
	if value := redirectOption(cfg.Redirects); value != nil {
		options["follow_redirects"] = value
	}
	putBoolOption(options, "follow_safe", cfg.FollowSafe)
	if cfg.MaxRedirects != 0 {
		options["max_redirects"] = cfg.MaxRedirects
	}
	if cfg.Verify != nil && !*cfg.Verify {
		options["insecure"] = true
	}
	if cfg.Proxy != "" {
		options["proxy"] = cfg.Proxy
	}
	if len(cfg.Proxies) > 0 {
		if cfg.Proxy != "" {
			return nil, localizedError(fmt.Errorf("proxy and proxies cannot be combined"))
		}
		options["proxies"] = cfg.Proxies
	}
	if cfg.ProxyAuth != nil {
		options["proxy_auth"] = [2]string{cfg.ProxyAuth.Username, cfg.ProxyAuth.Password}
	}
	putBoolOption(options, "proxy_credential_no_reuse", cfg.ProxyCredentialNoReuse)
	if cfg.PoolMaxIdle > 0 {
		options["pool_max_idle_per_host"] = cfg.PoolMaxIdle
	}
	if pairs := headerOptionList(cfg.Headers, cfg.RemoveHeaders); len(pairs) > 0 {
		options["headers"] = pairs
	}
	if cfg.SplitCookies {
		options["split_cookies"] = true
	}
	if cfg.HTTP1Only {
		options["http1_only"] = true
	}
	if cfg.HTTPVersion != "" {
		options["http_version"] = cfg.HTTPVersion
	}
	if cfg.Interface != "" {
		options["interface"] = cfg.Interface
	}
	if cfg.DNS != "" {
		options["dns"] = cfg.DNS
	}
	if cfg.DoHURL != "" {
		options["doh_url"] = cfg.DoHURL
	}
	if cfg.CA != "" {
		options["ca_pem"] = cfg.CA
	}
	if len(cfg.CertPEM) > 0 && len(cfg.KeyPEM) > 0 {
		options["cert_pem_base64"] = base64.StdEncoding.EncodeToString(cfg.CertPEM)
		options["key_pem_base64"] = base64.StdEncoding.EncodeToString(cfg.KeyPEM)
	}
	if len(cfg.PKCS12) > 0 {
		options["pkcs12_base64"] = base64.StdEncoding.EncodeToString(cfg.PKCS12)
		if cfg.PKCS12Password != "" {
			options["pkcs12_password"] = cfg.PKCS12Password
		}
	}
	if cfg.BaseURL != "" {
		options["base_url"] = cfg.BaseURL
	}
	if cfg.TrustEnv != nil && !*cfg.TrustEnv {
		options["no_system_proxy"] = true
	}
	if cfg.DiscardCookies {
		options["discard_cookies"] = true
	}
	if cfg.Retry > 0 {
		options["retry"] = cfg.Retry
	}
	if len(cfg.RetryStatuses) > 0 {
		options["retry_statuses"] = cfg.RetryStatuses
	}
	if cfg.RetryDelay > 0 {
		options["retry_delay_ms"] = cfg.RetryDelay.Milliseconds()
	}
	if cfg.Cache != nil {
		options["cache"] = cfg.Cache
	}
	if cfg.Debug {
		options["debug"] = true
	}
	if len(cfg.CurlOptions) > 0 {
		options["curl_options"] = cfg.CurlOptions
	}
	if cfg.JA3 != "" {
		options["ja3"] = cfg.JA3
	}
	if cfg.Akamai != "" {
		options["akamai"] = cfg.Akamai
	}
	if cfg.Perk != "" {
		options["perk"] = cfg.Perk
	}
	if cfg.Auth != nil {
		options["auth"] = [2]string{cfg.Auth.Username, cfg.Auth.Password}
	}
	if pairs := cookiePairs(cfg.Cookies); len(pairs) > 0 {
		options["cookies"] = pairs
	}
	if pairs := queryPairs(cfg.Params); len(pairs) > 0 {
		options["params"] = pairs
	}
	if cfg.DefaultEncoding != "" {
		options["default_encoding"] = cfg.DefaultEncoding
	}
	putStringOption(options, "ws_header_order", cfg.WSHeaderOrder)
	putBoolOption(options, "ws_disable_ticket", cfg.WSDisableTicket)
	putStringOption(options, "ws_cert_compression", cfg.WSCertCompression)
	putFingerprintOptions(options, cfg, true)
	for key, value := range cfg.SessionExtra {
		options[key] = value
	}
	return options, nil
}

// requestOptions builds the per-request options object. Body sources are
// encoded in Go, so only the resulting bytes travel through `body_hex`.
func requestOptions(cfg *Config, prepared *prepared, sessionProfile string) (map[string]any, error) {
	options := map[string]any{}
	if pairs := headerOptionList(prepared.headers, cfg.RemoveHeaders); len(pairs) > 0 {
		options["headers"] = pairs
	}
	// The options ABI applies credentials from the request, not the handle's
	// `auth` field, so the session default has to travel here too.
	if cfg.Auth != nil {
		options["auth"] = [2]string{cfg.Auth.Username, cfg.Auth.Password}
	}
	if prepared.hasBody {
		options["body"] = hexBody(prepared.body)
		options["body_hex"] = true
	}
	if pairs := queryPairs(cfg.Params); len(pairs) > 0 {
		options["params"] = pairs
	}
	if cfg.Quote != nil {
		options["quote"] = *cfg.Quote
	}
	if pairs := cookiePairs(cfg.Cookies); len(pairs) > 0 {
		options["cookies"] = pairs
	}
	if cfg.Timeout > 0 {
		options["timeout_ms"] = cfg.Timeout.Milliseconds()
	}
	if cfg.ConnectTimeout > 0 {
		options["connect_timeout_ms"] = cfg.ConnectTimeout.Milliseconds()
	}
	if value := redirectOption(cfg.Redirects); value != nil {
		options["allow_redirects"] = value
	}
	if cfg.MaxRedirects != 0 {
		options["max_redirects"] = cfg.MaxRedirects
	}
	if cfg.HTTP1Only {
		options["http1_only"] = true
	}
	if cfg.HTTPVersion != "" {
		options["http_version"] = cfg.HTTPVersion
	}
	if route := cfg.HTTP3Route; route != nil {
		object := map[string]any{"addr": route.Addr}
		if route.Host != "" {
			object["host"] = route.Host
		}
		if route.Path != "" {
			object["path"] = route.Path
		}
		if route.Fallback {
			object["fallback"] = true
		}
		if route.FollowRedirects {
			object["follow_redirects"] = true
		}
		if route.RedirectOn3xx {
			object["redirect_on_3xx"] = true
		}
		options["http3"] = object
	}
	if cfg.Proxy != "" {
		options["proxy"] = cfg.Proxy
	}
	if len(cfg.Proxies) > 0 {
		if cfg.Proxy != "" {
			return nil, localizedError(fmt.Errorf("proxy and proxies cannot be combined"))
		}
		options["proxies"] = cfg.Proxies
	}
	if cfg.ProxyAuth != nil {
		options["proxy_auth"] = [2]string{cfg.ProxyAuth.Username, cfg.ProxyAuth.Password}
	}
	if cfg.Verify != nil {
		options["verify"] = *cfg.Verify
	}
	if cfg.Interface != "" {
		options["interface"] = cfg.Interface
	}
	if cfg.DNS != "" {
		options["dns"] = cfg.DNS
	}
	if cfg.DoHURL != "" {
		options["doh_url"] = cfg.DoHURL
	}
	if len(cfg.CertPEM) > 0 && len(cfg.KeyPEM) > 0 {
		options["cert_pem_base64"] = base64.StdEncoding.EncodeToString(cfg.CertPEM)
		options["key_pem_base64"] = base64.StdEncoding.EncodeToString(cfg.KeyPEM)
	}
	if len(cfg.PKCS12) > 0 {
		options["pkcs12_base64"] = base64.StdEncoding.EncodeToString(cfg.PKCS12)
		if cfg.PKCS12Password != "" {
			options["pkcs12_password"] = cfg.PKCS12Password
		}
	}
	if cfg.DefaultEncoding != "" {
		options["default_encoding"] = cfg.DefaultEncoding
	}
	if cfg.Debug {
		options["debug"] = true
	}
	if len(cfg.CurlInfos) > 0 {
		options["curl_infos"] = cfg.CurlInfos
	}
	if len(cfg.CurlOptions) > 0 {
		options["curl_options"] = cfg.CurlOptions
	}
	if cfg.MaxRecvSpeed > 0 {
		options["max_recv_speed"] = cfg.MaxRecvSpeed
	}
	if cfg.DiscardCookies {
		options["discard_cookies"] = true
	}
	if cfg.SplitCookies {
		options["split_cookies"] = true
	}
	if cfg.JA3 != "" {
		options["ja3"] = cfg.JA3
	}
	if cfg.Akamai != "" {
		options["akamai"] = cfg.Akamai
	}
	if cfg.Perk != "" {
		options["perk"] = cfg.Perk
	}
	if cfg.Impersonate != "" && cfg.Impersonate != sessionProfile {
		options["impersonate"] = cfg.Impersonate
	}
	putFingerprintOptions(options, cfg, false)
	for key, value := range cfg.Extra {
		options[key] = value
	}
	return options, nil
}

// putFingerprintOptions encodes the extra_fp knobs. `handle` selects the
// handle-level option set, which has a few keys the per-request set does not
// (target_name, retry jitter/backoff) and lacks one the request set has
// (key_usage_no_check).
func putFingerprintOptions(options map[string]any, cfg *Config, handle bool) {
	putStringOption(options, "ciphers", cfg.Ciphers)
	putStringOption(options, "curves", cfg.Curves)
	putStringOption(options, "sigalgs", cfg.Sigalgs)
	putStringOption(options, "extension_order", cfg.ExtensionOrder)
	putStringOption(options, "header_order", cfg.HeaderOrder)
	putStringOption(options, "tls_min_version", cfg.TLSMinVersion)
	putStringOption(options, "cert_compression", cfg.CertCompression)
	putStringOption(options, "trust_anchors", cfg.TrustAnchors)
	putStringOption(options, "delegated_credentials", cfg.DelegatedCredentials)
	putStringOption(options, "ech_config", cfg.ECHConfig)
	putStringOption(options, "form_boundary", firstNonEmpty(cfg.FormBoundary, cfg.MultipartBoundary))
	putStringOption(options, "http2_settings", cfg.HTTP2Settings)
	putStringOption(options, "http2_pseudo_order", cfg.HTTP2PseudoOrder)
	putIntOption(options, "http2_window_update", cfg.HTTP2WindowUpdate)
	putIntOption(options, "http2_initial_window_size", cfg.HTTP2InitialWindowSize)
	putIntOption(options, "http2_streams", cfg.HTTP2Streams)
	putIntOption(options, "http2_stream_weight", cfg.HTTP2StreamWeight)
	putStringOption(options, "http3_settings", cfg.HTTP3Settings)
	putStringOption(options, "http3_curves", cfg.HTTP3Curves)
	putStringOption(options, "http3_sigalgs", cfg.HTTP3Sigalgs)
	putStringOption(options, "http3_extension_order", cfg.HTTP3ExtensionOrder)
	putStringOption(options, "http3_pseudo_order", cfg.HTTP3PseudoOrder)
	putStringOption(options, "http3_header_order", cfg.HTTP3HeaderOrder)
	putStringOption(options, "quic_cid", cfg.QUICCID)
	putStringOption(options, "quic_transport_parameters", cfg.QUICTransportParameters)
	putInt64Option(options, "initial_packet_number", cfg.InitialPacketNumber)
	putIntOption(options, "key_shares_limit", cfg.KeySharesLimit)
	putIntOption(options, "record_size_limit", cfg.RecordSizeLimit)
	putBoolOption(options, "grease", cfg.Grease)
	putBoolOption(options, "permute_extensions", cfg.PermuteExtensions)
	putBoolOption(options, "pre_shared_key", cfg.PreSharedKey)
	putBoolOption(options, "alps", cfg.ALPS)
	putBoolOption(options, "new_alps_codepoint", cfg.NewALPSCodepoint)
	putBoolOption(options, "session_ticket", cfg.SessionTicket)
	putBoolOption(options, "signed_cert_timestamps", cfg.SignedCertTimestamps)
	putBoolOption(options, "status_request", cfg.StatusRequest)
	putBoolOption(options, "base_headers", cfg.BaseHeaders)
	putBoolOption(options, "default_headers", cfg.DefaultHeaders)
	putBoolOption(options, "http2_no_priority", cfg.HTTP2NoPriority)
	if cfg.HTTP2StreamExclusive != nil {
		options["http2_stream_exclusive"] = *cfg.HTTP2StreamExclusive
	}
	putIntOption(options, "stream_buffer_chunks", cfg.StreamBufferChunks)
	if handle {
		putStringOption(options, "target_name", cfg.TargetName)
		if cfg.RetryJitter > 0 {
			options["retry_jitter_ms"] = cfg.RetryJitter.Milliseconds()
		}
		putStringOption(options, "retry_backoff", cfg.RetryBackoff)
	} else {
		putBoolOption(options, "key_usage_no_check", cfg.KeyUsageNoCheck)
	}
}

func putStringOption(options map[string]any, key, value string) {
	if value != "" {
		options[key] = value
	}
}

func putIntOption(options map[string]any, key string, value int) {
	if value != 0 {
		options[key] = value
	}
}

func putInt64Option(options map[string]any, key string, value int64) {
	if value != 0 {
		options[key] = value
	}
}

func putBoolOption(options map[string]any, key string, value *bool) {
	if value != nil {
		options[key] = *value
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// redirectOption maps the public policy onto the ABI's follow value. The ABI
// accepts a boolean or a CurlFollow name.
func redirectOption(policy RedirectPolicy) any {
	switch policy {
	case "":
		return nil
	case RedirectFollow:
		return true
	case RedirectNone:
		return false
	case RedirectSafe:
		return "safe"
	case RedirectAll:
		return "all"
	case RedirectObeyCode:
		return "obeycode"
	case RedirectFirstOnly:
		return "firstonly"
	default:
		return string(policy)
	}
}

// headerOptionList encodes headers as the ABI's [name, value|null] pairs: a
// null value removes the emulated default, a string sends it. Removals go last
// so they win over a value set in the same request.
func headerOptionList(headers *Headers, removals []string) []any {
	if headers == nil {
		headers = &Headers{}
	}
	items := headers.Items()
	if len(items) == 0 && len(removals) == 0 {
		return nil
	}
	pairs := make([]any, 0, len(items)+len(removals))
	for _, pair := range items {
		pairs = append(pairs, [2]string{pair[0], pair[1]})
	}
	for _, name := range removals {
		pairs = append(pairs, [2]any{name, nil})
	}
	return pairs
}

func queryPairs(values url.Values) [][2]string {
	if len(values) == 0 {
		return nil
	}
	pairs := make([][2]string, 0, len(values))
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, value := range values[key] {
			pairs = append(pairs, [2]string{key, value})
		}
	}
	return pairs
}

func encodeOptions(options map[string]any) (string, error) {
	if len(options) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(options)
	if err != nil {
		return "", localizedError(fmt.Errorf("encode native options: %w", err))
	}
	return string(encoded), nil
}

// readerSource adapts an io.Reader to the binding's ReadSource.
type readerSource struct{ reader io.Reader }

func (s readerSource) Read(buffer []byte) (int, error) { return s.reader.Read(buffer) }
