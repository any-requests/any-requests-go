package requests

import (
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// DefaultProfile is the browser fingerprint used when none is selected. It is
// a real Chrome 150 capture: the TLS ClientHello, HTTP/2 SETTINGS and header
// order all match it.
const DefaultProfile = "chrome150"

// DefaultTimeout matches curl_cffi's default.
const DefaultTimeout = 30 * time.Second

// BasicAuth is an HTTP Basic credential pair.
type BasicAuth struct {
	Username string
	Password string
}

// RedirectPolicy selects the redirect behaviour.
type RedirectPolicy string

const (
	// RedirectFollow follows redirects (the default).
	RedirectFollow RedirectPolicy = "follow"
	// RedirectNone returns the first 3xx response unchanged.
	RedirectNone RedirectPolicy = "none"
	// RedirectSafe follows only GET and HEAD redirects.
	RedirectSafe RedirectPolicy = "safe"
	// RedirectAll follows every redirect.
	RedirectAll RedirectPolicy = "all"
	// RedirectObeyCode follows the status semantics (303 becomes GET).
	RedirectObeyCode RedirectPolicy = "obeycode"
	// RedirectFirstOnly applies the caller's method to the first request
	// only (curl's CURLFOLLOW_FIRSTONLY).
	RedirectFirstOnly RedirectPolicy = "firstonly"
)

// HTTP version selectors.
const (
	HTTPVersion10              = "1.0"
	HTTPVersion11              = "1.1"
	HTTPVersion2               = "2.0"
	HTTPVersion2TLS            = "2tls"
	HTTPVersion2PriorKnowledge = "2_prior_knowledge"
	HTTPVersion3               = "3"
	HTTPVersion3WithFallback   = "v3"
	HTTPVersion3Only           = "v3only"
	HTTPVersionDefault         = ""
)

// File is one multipart form part. Set exactly one of Reader, Data or Path for
// a file part; leave all three unset for a plain text field (Value is used).
type File struct {
	// Field is the form field name.
	Field string
	// Name is the remote file name; defaults to Field.
	Name string
	// ContentType is the part's content type; inferred when empty.
	ContentType string
	// Reader streams the part. It is read once.
	Reader io.Reader
	// Data is the part body, used when Reader is nil.
	Data []byte
	// Path reads the part from a local file.
	Path string
	// Value is the value of a plain text field (Reader/Data/Path all nil).
	Value string
}

// FileBytes builds a file part from memory.
func FileBytes(field, filename string, data []byte) File {
	return File{Field: field, Name: filename, Data: data}
}

// FileReader builds a streaming file part.
func FileReader(field, filename string, reader io.Reader) File {
	return File{Field: field, Name: filename, Reader: reader}
}

// FilePath builds a file part read from disk.
func FilePath(field, path string) File {
	return File{Field: field, Path: path}
}

// FormValue builds a plain multipart text field.
func FormValue(field, value string) File {
	return File{Field: field, Value: value}
}

// Config is the full set of request and session settings. The public API is
// built from functional options; Config is exported so an advanced caller can
// inspect or copy a prepared configuration.
type Config struct {
	Method string
	URL    string

	Params        url.Values
	Headers       *Headers
	RemoveHeaders []string
	Cookies       map[string]string
	Body          []byte
	HasBody       bool
	JSON          any
	Data          url.Values
	Files         []File
	Upload        io.Reader

	Auth *BasicAuth

	Timeout        time.Duration
	ConnectTimeout time.Duration
	Redirects      RedirectPolicy
	MaxRedirects   int
	Verify         *bool

	Proxy     string
	Proxies   map[string]string
	ProxyAuth *BasicAuth

	Impersonate string
	JA3         string
	Akamai      string
	Perk        string

	HTTPVersion string
	HTTP1Only   bool
	HTTP3Route  *HTTP3Route
	Stream      bool

	MaxRecvSpeed    int
	Interface       string
	DNS             string
	DoHURL          string
	DefaultEncoding string
	Debug           bool

	CA             string
	CertPEM        []byte
	KeyPEM         []byte
	PKCS12         []byte
	PKCS12Password string

	BaseURL        string
	TrustEnv       *bool
	DiscardCookies bool
	SplitCookies   bool
	PoolMaxIdle    int
	Retry          int
	RetryStatuses  []int
	RetryDelay     time.Duration
	Cache          any
	CurlOptions    map[string]any
	CurlInfos      []int

	AcceptEncoding    string
	Referer           string
	Quote             *bool
	MultipartBoundary string

	// Fingerprint overrides (curl_cffi's extra_fp). The string fields are
	// native spellings: colon-separated cipher/curve/signature lists, an
	// extension permutation, an HTTP/2 SETTINGS string, and so on.
	Ciphers                 string
	Curves                  string
	Sigalgs                 string
	ExtensionOrder          string
	HeaderOrder             string
	TargetName              string
	TLSMinVersion           string
	CertCompression         string
	TrustAnchors            string
	DelegatedCredentials    string
	ECHConfig               string
	FormBoundary            string
	KeySharesLimit          int
	RecordSizeLimit         int
	HTTP2Settings           string
	HTTP2PseudoOrder        string
	HTTP2WindowUpdate       int
	HTTP2InitialWindowSize  int
	HTTP2Streams            int
	HTTP2StreamWeight       int
	HTTP3Settings           string
	HTTP3Curves             string
	HTTP3Sigalgs            string
	HTTP3ExtensionOrder     string
	HTTP3PseudoOrder        string
	HTTP3HeaderOrder        string
	QUICCID                 string
	QUICTransportParameters string
	InitialPacketNumber     int64
	StreamBufferChunks      int
	RetryJitter             time.Duration
	RetryBackoff            string

	Grease               *bool
	PermuteExtensions    *bool
	PreSharedKey         *bool
	ALPS                 *bool
	NewALPSCodepoint     *bool
	SessionTicket        *bool
	SignedCertTimestamps *bool
	StatusRequest        *bool
	KeyUsageNoCheck      *bool
	BaseHeaders          *bool
	DefaultHeaders       *bool
	HTTP2NoPriority      *bool
	HTTP2StreamExclusive *int

	// WebSocket handshake and socket settings (curl_cffi's ws_connect).
	Protocols            []string
	Bearer               string
	MaxMessageSize       int
	MaxFrameSize         int
	ReadBufferSize       int
	WriteBufferSize      int
	MaxWriteBufferSize   int
	AcceptUnmaskedFrames *bool

	// Handle-level knobs without a request-level counterpart: the redirect
	// follower's private-target filter, the proxy connection reuse policy and
	// the WebSocket handshake's own fingerprint.
	FollowSafe             *bool
	ProxyCredentialNoReuse *bool
	WSHeaderOrder          string
	WSDisableTicket        *bool
	WSCertCompression      string

	// Raw TLS stream settings (TLSConnect): the certificate name and the ALPN
	// list. A nil ALPN keeps the profile's own list; an empty non-nil list
	// sends none.
	SNI  string
	ALPN []string

	// Extra carries per-request keys for rci_request_with_options verbatim.
	Extra map[string]any
	// SessionExtra carries handle-level keys for rci_client_new_with_options
	// verbatim.
	SessionExtra map[string]any
}

func defaultConfig() *Config {
	return &Config{
		Method:    "GET",
		Headers:   &Headers{},
		Timeout:   DefaultTimeout,
		Redirects: RedirectFollow,
	}
}

// Clone deep-copies the configuration so a session's defaults are not mutated
// by a request.
func (c *Config) Clone() *Config {
	out := *c
	out.Params = cloneValues(c.Params)
	out.Headers = c.Headers.Clone()
	out.RemoveHeaders = append([]string(nil), c.RemoveHeaders...)
	out.Cookies = cloneStringMap(c.Cookies)
	out.Body = append([]byte(nil), c.Body...)
	out.Data = cloneValues(c.Data)
	out.Files = append([]File(nil), c.Files...)
	if c.Auth != nil {
		auth := *c.Auth
		out.Auth = &auth
	}
	if c.Verify != nil {
		verify := *c.Verify
		out.Verify = &verify
	}
	out.Proxies = cloneStringMap(c.Proxies)
	if c.ProxyAuth != nil {
		auth := *c.ProxyAuth
		out.ProxyAuth = &auth
	}
	out.CertPEM = append([]byte(nil), c.CertPEM...)
	out.KeyPEM = append([]byte(nil), c.KeyPEM...)
	out.PKCS12 = append([]byte(nil), c.PKCS12...)
	if c.TrustEnv != nil {
		trust := *c.TrustEnv
		out.TrustEnv = &trust
	}
	out.RetryStatuses = append([]int(nil), c.RetryStatuses...)
	out.CurlInfos = append([]int(nil), c.CurlInfos...)
	out.CurlOptions = cloneAnyMap(c.CurlOptions)
	out.Extra = cloneAnyMap(c.Extra)
	out.SessionExtra = cloneAnyMap(c.SessionExtra)
	if c.Quote != nil {
		quote := *c.Quote
		out.Quote = &quote
	}
	out.Protocols = append([]string(nil), c.Protocols...)
	out.ALPN = append([]string(nil), c.ALPN...)
	if c.HTTP3Route != nil {
		route := *c.HTTP3Route
		out.HTTP3Route = &route
	}
	out.Grease = cloneBoolPointer(c.Grease)
	out.PermuteExtensions = cloneBoolPointer(c.PermuteExtensions)
	out.PreSharedKey = cloneBoolPointer(c.PreSharedKey)
	out.ALPS = cloneBoolPointer(c.ALPS)
	out.NewALPSCodepoint = cloneBoolPointer(c.NewALPSCodepoint)
	out.SessionTicket = cloneBoolPointer(c.SessionTicket)
	out.SignedCertTimestamps = cloneBoolPointer(c.SignedCertTimestamps)
	out.StatusRequest = cloneBoolPointer(c.StatusRequest)
	out.KeyUsageNoCheck = cloneBoolPointer(c.KeyUsageNoCheck)
	out.BaseHeaders = cloneBoolPointer(c.BaseHeaders)
	out.DefaultHeaders = cloneBoolPointer(c.DefaultHeaders)
	out.HTTP2NoPriority = cloneBoolPointer(c.HTTP2NoPriority)
	out.AcceptUnmaskedFrames = cloneBoolPointer(c.AcceptUnmaskedFrames)
	out.FollowSafe = cloneBoolPointer(c.FollowSafe)
	out.ProxyCredentialNoReuse = cloneBoolPointer(c.ProxyCredentialNoReuse)
	out.WSDisableTicket = cloneBoolPointer(c.WSDisableTicket)
	out.HTTP2StreamExclusive = cloneIntPointer(c.HTTP2StreamExclusive)
	return &out
}

func cloneBoolPointer(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneValues(values url.Values) url.Values {
	if values == nil {
		return nil
	}
	out := make(url.Values, len(values))
	for key, list := range values {
		out[key] = append([]string(nil), list...)
	}
	return out
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func cloneAnyMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// Option customises a request or a session. The same options work at both
// levels; a value set on a session becomes the default for its requests.
type Option func(*Config) error

// WithMethod sets the HTTP method used when the request helper is called with
// an empty method (otherwise the helper's method argument wins).
func WithMethod(method string) Option {
	return func(c *Config) error {
		c.Method = strings.ToUpper(strings.TrimSpace(method))
		if c.Method == "" {
			return fmt.Errorf("method is empty")
		}
		return nil
	}
}

// WithParams replaces the query parameters. Values are encoded by the native
// layer, including repeated keys.
func WithParams(values url.Values) Option {
	return func(c *Config) error {
		c.Params = cloneValues(values)
		return nil
	}
}

// WithQuery appends one query parameter.
func WithQuery(name, value string) Option {
	return func(c *Config) error {
		if c.Params == nil {
			c.Params = url.Values{}
		}
		c.Params.Add(name, value)
		return nil
	}
}

// WithQueryPairs appends name/value pairs in order.
func WithQueryPairs(pairs ...string) Option {
	return func(c *Config) error {
		if len(pairs)%2 != 0 {
			return fmt.Errorf("WithQueryPairs: odd number of arguments")
		}
		if c.Params == nil {
			c.Params = url.Values{}
		}
		for i := 0; i < len(pairs); i += 2 {
			c.Params.Add(pairs[i], pairs[i+1])
		}
		return nil
	}
}

// WithHeaders replaces the request/session headers.
func WithHeaders(headers *Headers) Option {
	return func(c *Config) error {
		c.Headers = headers.Clone()
		return nil
	}
}

// WithHeader sets one header, replacing any existing value.
func WithHeader(name, value string) Option {
	return func(c *Config) error {
		c.Headers.Set(name, value)
		return nil
	}
}

// WithRemoveHeader removes a header from the emulated browser's defaults
// (curl_cffi's headers={"Name": None}). It is sent as a null entry in the
// per-request headers array; the streaming path does not support it.
func WithRemoveHeader(name string) Option {
	return func(c *Config) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("header name is empty")
		}
		c.RemoveHeaders = append(c.RemoveHeaders, name)
		return nil
	}
}

// WithAddedHeader appends one header value without removing existing ones.
func WithAddedHeader(name, value string) Option {
	return func(c *Config) error {
		c.Headers.Add(name, value)
		return nil
	}
}

// WithCookie adds one cookie to the request (or the session jar).
func WithCookie(name, value string) Option {
	return func(c *Config) error {
		if c.Cookies == nil {
			c.Cookies = map[string]string{}
		}
		c.Cookies[name] = value
		return nil
	}
}

// WithCookies replaces the request cookies. On a session these seed the jar.
func WithCookies(cookies map[string]string) Option {
	return func(c *Config) error {
		c.Cookies = cloneStringMap(cookies)
		return nil
	}
}

// WithBody sets a raw request body. Arbitrary bytes are preserved.
func WithBody(body []byte) Option {
	return func(c *Config) error {
		c.Body = append([]byte(nil), body...)
		c.HasBody = true
		return nil
	}
}

// WithTextBody sets a UTF-8 text body.
func WithTextBody(body string) Option { return WithBody([]byte(body)) }

// WithUpload streams a request body from reader (curl_cffi's content= with a
// file-like object). It is incompatible with WithBody/WithJSON/WithData/
// WithFiles and with streaming responses.
func WithUpload(reader io.Reader) Option {
	return func(c *Config) error {
		c.Upload = reader
		return nil
	}
}

// WithJSON sets a JSON body; it is marshalled with encoding/json and sent with
// Content-Type: application/json unless the caller set one.
func WithJSON(value any) Option {
	return func(c *Config) error {
		c.JSON = value
		return nil
	}
}

// WithData sets an application/x-www-form-urlencoded body.
func WithData(values url.Values) Option {
	return func(c *Config) error {
		c.Data = cloneValues(values)
		return nil
	}
}

// WithFormValue adds one form field.
func WithFormValue(name, value string) Option {
	return func(c *Config) error {
		if c.Data == nil {
			c.Data = url.Values{}
		}
		c.Data.Add(name, value)
		return nil
	}
}

// WithFiles sets the multipart parts. Parts are assembled in Go, so io.Reader
// and local paths work.
func WithFiles(files ...File) Option {
	return func(c *Config) error {
		c.Files = append([]File(nil), files...)
		return nil
	}
}

// WithFile adds one multipart part.
func WithFile(file File) Option {
	return func(c *Config) error {
		c.Files = append(c.Files, file)
		return nil
	}
}

// WithBasicAuth sets HTTP Basic credentials.
func WithAuth(username, password string) Option {
	return func(c *Config) error {
		c.Auth = &BasicAuth{Username: username, Password: password}
		return nil
	}
}

// WithTimeout bounds the whole request.
func WithTimeout(timeout time.Duration) Option {
	return func(c *Config) error {
		if timeout < 0 {
			return fmt.Errorf("timeout must not be negative")
		}
		c.Timeout = timeout
		return nil
	}
}

// WithConnectTimeout bounds connection establishment alone.
func WithConnectTimeout(timeout time.Duration) Option {
	return func(c *Config) error {
		if timeout < 0 {
			return fmt.Errorf("connect timeout must not be negative")
		}
		c.ConnectTimeout = timeout
		return nil
	}
}

// WithRedirects selects a redirect policy.
func WithRedirects(policy RedirectPolicy) Option {
	return func(c *Config) error {
		switch policy {
		case RedirectFollow, RedirectNone, RedirectSafe, RedirectAll,
			RedirectObeyCode, RedirectFirstOnly, "":
			c.Redirects = policy
			return nil
		default:
			return fmt.Errorf("unknown redirect policy %q", policy)
		}
	}
}

// WithAllowRedirects is the boolean form of WithRedirects.
func WithAllowRedirects(allow bool) Option {
	if allow {
		return WithRedirects(RedirectFollow)
	}
	return WithRedirects(RedirectNone)
}

// WithFollowSafe makes redirect following refuse a loopback or private target
// (native's `follow_safe`). It is a session-level option: the filter lives on
// the handle's redirect policy.
func WithFollowSafe(safe bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.FollowSafe = value }, safe)
}

// WithMaxRedirects caps a followed redirect chain.
func WithMaxRedirects(limit int) Option {
	return func(c *Config) error {
		c.MaxRedirects = limit
		return nil
	}
}

// WithVerify controls TLS certificate and hostname verification. false is
// curl's -k: the ClientHello is unchanged.
func WithVerify(verify bool) Option {
	return func(c *Config) error {
		value := verify
		c.Verify = &value
		return nil
	}
}

// Insecure is WithVerify(false).
func Insecure() Option { return WithVerify(false) }

// WithProxy sets one proxy for every scheme.
func WithProxy(proxy string) Option {
	return func(c *Config) error {
		c.Proxy = proxy
		return nil
	}
}

// WithProxies sets per-scheme proxies, e.g. {"http": ..., "https": ...}.
func WithProxies(proxies map[string]string) Option {
	return func(c *Config) error {
		c.Proxies = cloneStringMap(proxies)
		return nil
	}
}

// WithProxyCredentialNoReuse gives each proxy session its own TLS connection
// (native's `proxy_credential_no_reuse`), so a pooled connection is never
// reused after one proxy's credentials were sent. Session-level.
func WithProxyCredentialNoReuse(enabled bool) Option {
	return boolPointerOption(func(c *Config, value *bool) { c.ProxyCredentialNoReuse = value }, enabled)
}

// WithProxyAuth sets proxy credentials.
func WithProxyAuth(username, password string) Option {
	return func(c *Config) error {
		c.ProxyAuth = &BasicAuth{Username: username, Password: password}
		return nil
	}
}

// WithImpersonate selects a browser profile by name (e.g. "chrome150",
// "firefox155", "safari260", "go1.26"). An empty name means "inherit the
// session/profile default".
func WithImpersonate(profile string) Option {
	return func(c *Config) error {
		c.Impersonate = strings.TrimSpace(profile)
		return nil
	}
}

// WithJA3 overrides the TLS fingerprint with a JA3 string for this request or
// handle.
func WithJA3(ja3 string) Option {
	return func(c *Config) error {
		c.JA3 = ja3
		return nil
	}
}

// WithAkamai overrides the HTTP/2 fingerprint ("settings|window|pseudo").
func WithAkamai(akamai string) Option {
	return func(c *Config) error {
		c.Akamai = akamai
		return nil
	}
}

// WithPerk overrides the HTTP/3 fingerprint (settings|pseudo|transport).
func WithPerk(perk string) Option {
	return func(c *Config) error {
		c.Perk = perk
		return nil
	}
}

// WithHTTPVersion selects the protocol preference: "1.0", "1.1", "2.0",
// "2tls", "2_prior_knowledge", "3", "v3" or "v3only".
func WithHTTPVersion(version string) Option {
	return func(c *Config) error {
		c.HTTPVersion = version
		return nil
	}
}

// WithHTTP1 forces HTTP/1.1.
func WithHTTP1(only bool) Option {
	return func(c *Config) error {
		c.HTTP1Only = only
		return nil
	}
}

// WithStream returns the response as soon as headers arrive and lets the body
// be read incrementally.
func WithStream(stream bool) Option {
	return func(c *Config) error {
		c.Stream = stream
		return nil
	}
}

// WithMaxRecvSpeed caps the download rate in bytes per second.
func WithMaxRecvSpeed(bytesPerSecond int) Option {
	return func(c *Config) error {
		if bytesPerSecond < 0 {
			return fmt.Errorf("max receive speed must not be negative")
		}
		c.MaxRecvSpeed = bytesPerSecond
		return nil
	}
}

// WithInterface binds outbound sockets to a network interface.
func WithInterface(name string) Option {
	return func(c *Config) error {
		c.Interface = name
		return nil
	}
}

// WithDNS sets the DNS servers ("1.1.1.1,8.8.8.8").
func WithDNS(servers string) Option {
	return func(c *Config) error {
		c.DNS = servers
		return nil
	}
}

// WithDoH resolves names through DNS-over-HTTPS.
func WithDoH(endpoint string) Option {
	return func(c *Config) error {
		c.DoHURL = endpoint
		return nil
	}
}

// WithDefaultEncoding sets the charset used when Content-Type names none.
func WithDefaultEncoding(encoding string) Option {
	return func(c *Config) error {
		c.DefaultEncoding = encoding
		return nil
	}
}

// WithDebug records a verbose trace in Response.Debug.
func WithDebug(debug bool) Option {
	return func(c *Config) error {
		c.Debug = debug
		return nil
	}
}

// WithCA adds PEM trust roots.
func WithCA(pem string) Option {
	return func(c *Config) error {
		c.CA = pem
		return nil
	}
}

// WithClientCertPEM configures an mTLS client certificate and PKCS#8 key.
func WithClientCertPEM(certPEM, keyPEM []byte) Option {
	return func(c *Config) error {
		c.CertPEM = append([]byte(nil), certPEM...)
		c.KeyPEM = append([]byte(nil), keyPEM...)
		return nil
	}
}

// WithClientCertPKCS12 configures an mTLS client certificate from a PKCS#12
// bundle.
func WithClientCertPKCS12(bundle []byte, password string) Option {
	return func(c *Config) error {
		c.PKCS12 = append([]byte(nil), bundle...)
		c.PKCS12Password = password
		return nil
	}
}

// WithBaseURL resolves a relative request URL against base (curl_cffi's
// base_url=).
func WithBaseURL(base string) Option {
	return func(c *Config) error {
		c.BaseURL = base
		return nil
	}
}

// WithTrustEnv controls whether http_proxy/https_proxy/all_proxy and the CA
// bundle environment variables are read. curl_cffi's trust_env.
func WithTrustEnv(trust bool) Option {
	return func(c *Config) error {
		value := trust
		c.TrustEnv = &value
		return nil
	}
}

// WithDiscardCookies records Set-Cookie without ever sending cookies back.
func WithDiscardCookies(discard bool) Option {
	return func(c *Config) error {
		c.DiscardCookies = discard
		return nil
	}
}

// WithSplitCookies sends one Cookie header per cookie over HTTP/2.
func WithSplitCookies(split bool) Option {
	return func(c *Config) error {
		c.SplitCookies = split
		return nil
	}
}

// WithPoolMaxIdle caps idle connections per host.
func WithPoolMaxIdle(limit int) Option {
	return func(c *Config) error {
		if limit < 0 {
			return fmt.Errorf("pool max idle must not be negative")
		}
		c.PoolMaxIdle = limit
		return nil
	}
}

// WithRetry retries transient protocol errors, and optionally the given
// response statuses.
func WithRetry(attempts int, statuses ...int) Option {
	return func(c *Config) error {
		c.Retry = attempts
		c.RetryStatuses = append([]int(nil), statuses...)
		return nil
	}
}

// WithRetryDelay sets the base wait before a retry.
func WithRetryDelay(delay time.Duration) Option {
	return func(c *Config) error {
		c.RetryDelay = delay
		return nil
	}
}

// WithCache enables the engine's response cache. It accepts true, a TTL in
// seconds, or a map with expires_seconds/methods/ignored/max_entries/dir.
func WithCache(cache any) Option {
	return func(c *Config) error {
		c.Cache = cache
		return nil
	}
}

// WithCurlOption passes a numeric CURLOPT_* code and value through.
func WithCurlOption(code int, value any) Option {
	return func(c *Config) error {
		if c.CurlOptions == nil {
			c.CurlOptions = map[string]any{}
		}
		c.CurlOptions[fmt.Sprintf("%d", code)] = value
		return nil
	}
}

// WithCurlInfo asks the response Info map to include a numeric CURLINFO_* code.
func WithCurlInfo(codes ...int) Option {
	return func(c *Config) error {
		c.CurlInfos = append(c.CurlInfos, codes...)
		return nil
	}
}

// WithAcceptEncoding overrides the advertised Accept-Encoding.
func WithAcceptEncoding(value string) Option {
	return func(c *Config) error {
		c.AcceptEncoding = value
		return nil
	}
}

// WithReferer sets the Referer header.
func WithReferer(referer string) Option {
	return func(c *Config) error {
		c.Referer = referer
		return nil
	}
}

// WithQuote controls whether query parameters are percent-encoded (default
// true; false passes them through verbatim).
func WithQuote(quote bool) Option {
	return func(c *Config) error {
		value := quote
		c.Quote = &value
		return nil
	}
}

// WithExtra passes a per-request key to the native options object verbatim.
// The native layer rejects unknown keys, so a typo surfaces as an error.
func WithExtra(key string, value any) Option {
	return func(c *Config) error {
		if c.Extra == nil {
			c.Extra = map[string]any{}
		}
		c.Extra[key] = value
		return nil
	}
}

// WithSessionExtra passes a handle-level key to the native options object
// verbatim.
func WithSessionExtra(key string, value any) Option {
	return func(c *Config) error {
		if c.SessionExtra == nil {
			c.SessionExtra = map[string]any{}
		}
		c.SessionExtra[key] = value
		return nil
	}
}
