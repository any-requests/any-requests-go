// Package requests is a Go HTTP client with curl_cffi-style browser
// impersonation. The TLS ClientHello, HTTP/2 settings, header order and other
// wire details come from the rust-curl-impersonate C ABI, linked through cgo;
// this package is the ergonomic layer on top.
//
// One-shot requests use package-level helpers:
//
//	response, err := requests.Get("https://example.com",
//	    requests.WithQuery("page", "2"),
//	    requests.WithHeader("Accept-Language", "zh-CN"))
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(response.StatusCode, response.Text())
//
// State that should survive between requests (cookies, headers, a proxy,
// connection pools) belongs to a Session:
//
//	session, err := requests.NewSession(
//	    requests.WithImpersonate("chrome150"),
//	    requests.WithTimeout(15*time.Second),
//	)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer session.Close()
//
//	response, err := session.Post("https://example.com/api",
//	    requests.WithJSON(map[string]any{"hello": "world"}))
//
// The default profile is chrome150. Profiles() lists all 360 selectable
// browser/fingerprint-library profiles, and LookupProfile returns one profile's
// metadata.
//
// Beyond HTTP the same handle drives WebSocket (Session.WSConnect,
// WSConnectHandlers + Run), FTP/FTPS (FTPGet), SMTP/IMAP/POP3/LDAP/MQTT/RTSP
// (ProtocolRun), raw TLS streams (TLSConnect) and HTTP/3 over QUIC (HTTP3Do,
// or WithHTTPVersion("v3") / WithHTTP3Route on the ordinary request path).
// Session.Start runs one request on the native library's own thread and
// returns a Job to poll or wait on. The extra_fp fingerprint knobs are exposed
// through WithCiphers, WithCurves, WithHTTP2Settings and the rest of
// options_fingerprint.go.
package requests
