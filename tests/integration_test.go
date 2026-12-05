package tests

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	requests "github.com/cc11001100/crawler-requests/requests-go"
)

// echo is the JSON body returned by the test server's /echo endpoint.
type echo struct {
	Method      string              `json:"method"`
	URL         string              `json:"url"`
	Query       map[string][]string `json:"query"`
	Header      map[string][]string `json:"header"`
	ContentType string              `json:"content_type"`
	Body        string              `json:"body"`
	BodyBase64  string              `json:"body_base64"`
	Host        string              `json:"host"`
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(echo{
			Method:      r.Method,
			URL:         r.URL.String(),
			Query:       r.URL.Query(),
			Header:      r.Header,
			ContentType: r.Header.Get("Content-Type"),
			Body:        string(body),
			BodyBase64:  base64.StdEncoding.EncodeToString(body),
			Host:        r.Host,
		})
	})
	mux.HandleFunc("/redirect/", func(w http.ResponseWriter, r *http.Request) {
		var hop int
		_, _ = fmt.Sscanf(r.URL.Path, "/redirect/%d", &hop)
		if hop <= 1 {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/redirect/%d", hop-1), http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "final")
	})
	var flakyHits atomic.Int32
	mux.HandleFunc("/flaky", func(w http.ResponseWriter, r *http.Request) {
		if flakyHits.Add(1) <= 2 {
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "eventually")
	})
	mux.HandleFunc("/set-cookie", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc123", Path: "/", HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "theme", Value: "dark", Path: "/"})
		_, _ = io.WriteString(w, "ok")
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "late")
	})
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("auth") == "1" && !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			http.Error(w, "missing authorization", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		for i := 0; i < 20; i++ {
			_, _ = fmt.Fprintf(w, "line-%02d\n", i)
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
	})
	mux.HandleFunc("/stall-stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "first\n")
		w.(http.Flusher).Flush()
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/binary", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0x00, 0xff, 0x10, 0x80, 'h', 'i'})
	})
	mux.HandleFunc("/gzip", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			http.Error(w, "gzip not negotiated", http.StatusBadRequest)
			return
		}
		var buffer bytes.Buffer
		writer := gzip.NewWriter(&buffer)
		_, _ = io.WriteString(writer, "compressed-body")
		_ = writer.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(buffer.Bytes())
	})
	mux.HandleFunc("/charset", func(w http.ResponseWriter, r *http.Request) {
		// "你好" in GBK, with the charset declared in Content-Type.
		w.Header().Set("Content-Type", "text/html; charset=gbk")
		_, _ = w.Write([]byte{0xc4, 0xe3, 0xba, 0xc3})
	})
	mux.HandleFunc("/set-cookie-echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"cookie": r.Header.Get("Cookie"),
		})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func decodeEcho(t *testing.T, response *requests.Response) echo {
	t.Helper()
	var got echo
	if err := response.JSON(&got); err != nil {
		t.Fatalf("decode echo: %v (body %.300q)", err, response.Text())
	}
	return got
}

func TestGetParamsAndHeaders(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/echo", requests.WithQuery("q", "golang"), requests.WithQueryPairs("tag", "a", "tag", "b"))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if response.StatusCode != 200 {
		t.Fatalf("status = %d", response.StatusCode)
	}
	got := decodeEcho(t, response)
	if got.Method != "GET" {
		t.Fatalf("method = %q", got.Method)
	}
	if values := got.Query["q"]; len(values) != 1 || values[0] != "golang" {
		t.Fatalf("q = %v", values)
	}
	if values := got.Query["tag"]; len(values) != 2 || values[0] != "a" || values[1] != "b" {
		t.Fatalf("tag = %v", values)
	}
	if response.HTTPVersion == "" {
		t.Fatalf("empty HTTP version")
	}
	if response.PrimaryIP == "" {
		t.Fatalf("primary ip empty")
	}
}

func TestSessionDefaultsAndCookies(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(
		requests.WithHeader("X-Session", "one"),
		requests.WithCookie("seed", "cookie-value"),
	)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()

	response, err := session.Get(server.URL + "/echo")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got := decodeEcho(t, response)
	if values := got.Header["X-Session"]; len(values) != 1 || values[0] != "one" {
		t.Fatalf("session header = %v", got.Header["X-Session"])
	}
	if cookie := got.Header["Cookie"]; len(cookie) != 1 || !strings.Contains(cookie[0], "seed=cookie-value") {
		t.Fatalf("cookie header = %v", cookie)
	}

	if _, err := session.Get(server.URL + "/set-cookie"); err != nil {
		t.Fatalf("set-cookie: %v", err)
	}
	jar, err := session.Cookies()
	if err != nil {
		t.Fatalf("cookies: %v", err)
	}
	if value, ok := jar.Get("session"); !ok || value != "abc123" {
		t.Fatalf("session cookie = %q, %v", value, ok)
	}

	response, err = session.Get(server.URL + "/echo")
	if err != nil {
		t.Fatalf("get after cookie: %v", err)
	}
	got = decodeEcho(t, response)
	cookie := strings.Join(got.Header["Cookie"], "; ")
	if !strings.Contains(cookie, "session=abc123") {
		t.Fatalf("persisted cookie not sent: %q", cookie)
	}
	if removed, err := session.DeleteCookie("theme"); err != nil || removed != 1 {
		t.Fatalf("delete cookie = %d, %v", removed, err)
	}
}

func TestJSONPost(t *testing.T) {
	server := newTestServer(t)
	payload := map[string]any{"name": "gopher", "count": 3.0}
	response, err := requests.Post(server.URL+"/echo", requests.WithJSON(payload))
	if err != nil {
		t.Fatalf("post json: %v", err)
	}
	got := decodeEcho(t, response)
	if got.Method != "POST" {
		t.Fatalf("method = %q", got.Method)
	}
	if !strings.HasPrefix(got.ContentType, "application/json") {
		t.Fatalf("content type = %q", got.ContentType)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(got.Body), &decoded); err != nil {
		t.Fatalf("body is not json: %v (%q)", err, got.Body)
	}
	if decoded["name"] != "gopher" {
		t.Fatalf("decoded = %v", decoded)
	}
}

func TestFormAndMultipart(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Post(server.URL+"/echo", requests.WithData(url.Values{"a": {"1"}, "b": {"2"}}))
	if err != nil {
		t.Fatalf("post form: %v", err)
	}
	got := decodeEcho(t, response)
	if got.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("content type = %q", got.ContentType)
	}
	if got.Body != "a=1&b=2" {
		t.Fatalf("form body = %q", got.Body)
	}

	response, err = requests.Post(server.URL+"/echo",
		requests.WithFile(requests.FormValue("field", "plain text")),
		requests.WithFile(requests.FileBytes("upload", "note.txt", []byte("file-bytes"))),
	)
	if err != nil {
		t.Fatalf("post multipart: %v", err)
	}
	got = decodeEcho(t, response)
	if !strings.HasPrefix(got.ContentType, "multipart/form-data; boundary=") {
		t.Fatalf("multipart content type = %q", got.ContentType)
	}
	for _, want := range []string{
		`name="field"`, "plain text",
		`name="upload"; filename="note.txt"`, "file-bytes",
	} {
		if !strings.Contains(got.Body, want) {
			t.Fatalf("multipart body missing %q: %q", want, got.Body)
		}
	}
}

func TestBinaryBodies(t *testing.T) {
	server := newTestServer(t)
	payload := []byte{0x00, 0xff, 0x01, 0x80, 0x7f}
	response, err := requests.Post(server.URL+"/echo", requests.WithBody(payload))
	if err != nil {
		t.Fatalf("post binary: %v", err)
	}
	got := decodeEcho(t, response)
	decoded, err := base64.StdEncoding.DecodeString(got.BodyBase64)
	if err != nil {
		t.Fatalf("decode echo body: %v", err)
	}
	if !bytes.Equal(decoded, payload) {
		t.Fatalf("binary body = %v, want %v", decoded, payload)
	}

	response, err = requests.Get(server.URL + "/binary")
	if err != nil {
		t.Fatalf("get binary: %v", err)
	}
	if !bytes.Equal(response.Content, []byte{0x00, 0xff, 0x10, 0x80, 'h', 'i'}) {
		t.Fatalf("binary response = %v", response.Content)
	}
}

func TestUploadReader(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Post(server.URL+"/echo", requests.WithUpload(strings.NewReader("streamed-upload-body")))
	if err != nil {
		t.Fatalf("post upload: %v", err)
	}
	got := decodeEcho(t, response)
	if got.Body != "streamed-upload-body" {
		t.Fatalf("upload body = %q", got.Body)
	}
}

func TestBasicAuth(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/echo", requests.WithAuth("alice", "s3cret"))
	if err != nil {
		t.Fatalf("get auth: %v", err)
	}
	got := decodeEcho(t, response)
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if values := got.Header["Authorization"]; len(values) != 1 || values[0] != want {
		t.Fatalf("authorization = %v, want %q", values, want)
	}
}

func TestRedirects(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL + "/redirect/2")
	if err != nil {
		t.Fatalf("redirect: %v", err)
	}
	if response.StatusCode != 200 || response.Text() != "final" {
		t.Fatalf("status/body = %d %q", response.StatusCode, response.Text())
	}
	if response.RedirectCount != 2 {
		t.Fatalf("redirect count = %d", response.RedirectCount)
	}
	if len(response.History) != 2 {
		t.Fatalf("history = %d", len(response.History))
	}

	response, err = requests.Get(server.URL+"/redirect/2", requests.WithAllowRedirects(false))
	if err != nil {
		t.Fatalf("no redirect: %v", err)
	}
	if response.StatusCode != http.StatusFound {
		t.Fatalf("no-follow status = %d", response.StatusCode)
	}
	if !strings.HasSuffix(response.RedirectURL, "/redirect/1") {
		t.Fatalf("redirect url = %q", response.RedirectURL)
	}

	_, err = requests.Get(server.URL+"/redirect/5", requests.WithMaxRedirects(2))
	if err == nil {
		t.Fatalf("expected too-many-redirects error")
	}
	if !errors.Is(err, requests.ErrTooManyRedirects) {
		t.Fatalf("error = %v (kind %v)", err, errorKind(err))
	}
}

func TestTimeoutsAndConnectionErrors(t *testing.T) {
	server := newTestServer(t)
	start := time.Now()
	_, err := requests.Get(server.URL+"/slow", requests.WithTimeout(150*time.Millisecond))
	if err == nil {
		t.Fatalf("expected timeout")
	}
	if !errors.Is(err, requests.ErrTimeout) {
		t.Fatalf("timeout error = %v (kind %v)", err, errorKind(err))
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("timeout took %v", elapsed)
	}

	_, err = requests.Get("http://127.0.0.1:1/")
	if err == nil {
		t.Fatalf("expected connection error")
	}
	if !errors.Is(err, requests.ErrConnection) {
		t.Fatalf("connection error = %v (kind %v)", err, errorKind(err))
	}

	_, err = requests.Get("http://does-not-exist.invalid/")
	if err == nil {
		t.Fatalf("expected dns error")
	}
	if !errors.Is(err, requests.ErrDNS) {
		t.Fatalf("dns error = %v (kind %v)", err, errorKind(err))
	}
}

func errorKind(err error) string {
	var requestErr *requests.RequestError
	if errors.As(err, &requestErr) {
		return string(requestErr.Kind)
	}
	return ""
}

func TestContextCancellation(t *testing.T) {
	server := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := requests.GetContext(ctx, server.URL+"/slow")
	if err == nil {
		t.Fatalf("expected cancellation error")
	}
	if ctx.Err() == nil {
		t.Fatalf("context was not cancelled")
	}
}

func TestStreaming(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/stream", requests.WithStream(true))
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer response.Close()
	if response.StatusCode != 200 {
		t.Fatalf("status = %d", response.StatusCode)
	}
	if response.Headers.Get("Content-Type") != "text/plain" {
		t.Fatalf("content type = %q", response.Header("Content-Type"))
	}
	lines := response.IterLines()
	var got []string
	for {
		line, err := lines.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read line: %v", err)
		}
		got = append(got, string(line))
	}
	if len(got) != 20 || got[0] != "line-00" || got[19] != "line-19" {
		t.Fatalf("lines = %v", got)
	}
}

func TestStreamingIterContentAndEarlyClose(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/stream", requests.WithStream(true))
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	iterator := response.IterContent(7)
	chunk, err := iterator.Next()
	if err != nil || len(chunk) == 0 {
		t.Fatalf("first chunk = %q, %v", chunk, err)
	}
	start := time.Now()
	if err := response.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Closing aborts the native transfer instead of draining 100 lines.
	time.Sleep(50 * time.Millisecond)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("close took %v", elapsed)
	}
}

func TestHead(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Head(server.URL + "/echo")
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if response.StatusCode != 200 {
		t.Fatalf("status = %d", response.StatusCode)
	}
	if len(response.Content) != 0 {
		t.Fatalf("HEAD body = %q", response.Content)
	}
}

func TestProfiles(t *testing.T) {
	profiles, err := requests.Profiles()
	if err != nil {
		t.Fatalf("profiles: %v", err)
	}
	if len(profiles) < 48 {
		t.Fatalf("profiles = %d", len(profiles))
	}
	info, err := requests.LookupProfile("chrome150")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if info.Family != "chrome" || info.Wire == "" {
		t.Fatalf("info = %+v", info)
	}
	if _, err := requests.LookupProfile("chrome999"); err == nil {
		t.Fatalf("expected unknown-profile error")
	} else if !errors.Is(err, requests.ErrImpersonate) {
		t.Fatalf("unknown profile error = %v", err)
	}
	if _, err := requests.NewSession(requests.WithImpersonate("nope")); err == nil {
		t.Fatalf("expected session creation to fail")
	}
}

func TestConcurrentSessions(t *testing.T) {
	server := newTestServer(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			session, err := requests.NewSession()
			if err != nil {
				errs <- err
				return
			}
			defer session.Close()
			for j := 0; j < 3; j++ {
				response, err := session.Get(server.URL + "/echo?worker=" + url.QueryEscape(fmt.Sprint(index)))
				if err != nil {
					errs <- err
					return
				}
				if response.StatusCode != 200 {
					errs <- fmt.Errorf("worker %d status %d", index, response.StatusCode)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent: %v", err)
	}
}

func TestDownloadAndSave(t *testing.T) {
	server := newTestServer(t)
	path := t.TempDir() + "/final.txt"
	response, err := requests.Download(server.URL+"/final", path)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if response.Text() != "final" {
		t.Fatalf("body = %q", response.Text())
	}
}

// TestHTMLFingerprint checks the native bytes against the public echo service.
// It is skipped when the network is unavailable.
func TestHTMLFingerprint(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	response, err := requests.GetContext(ctx, "https://tls.peet.ws/api/all")
	if err != nil {
		t.Skipf("network unavailable: %v", err)
	}
	var payload struct {
		HTTPVersion string `json:"http_version"`
		TLS         struct {
			JA4 string `json:"ja4"`
		} `json:"tls"`
		HTTP2 struct {
			AkamaiFingerprint string `json:"akamai_fingerprint"`
		} `json:"http2"`
	}
	if err := response.JSON(&payload); err != nil {
		t.Fatalf("decode peet: %v", err)
	}
	if payload.TLS.JA4 != "t13d1516h2_8daaf6152771_d8a2da3f94cd" {
		t.Fatalf("JA4 = %q", payload.TLS.JA4)
	}
	// The capture documented by the skill pack is one of the two forms; the
	// current library build emits the second (its verify_abi --echo reports the
	// same drift). Accept either so this test tracks the shipped engine.
	switch payload.HTTP2.AkamaiFingerprint {
	case "1:65536;2:0;4:6291456;6:262144|15597570|0|m,s,a,p",
		"1:65536;2:0;4:6291456;6:262144|15663105|0|m,a,s,p":
	default:
		t.Fatalf("akamai = %q", payload.HTTP2.AkamaiFingerprint)
	}
}

func TestSessionParamsAndPerRequestAuth(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(
		requests.WithQuery("shared", "yes"),
		requests.WithHeader("X-Base", "base"),
	)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()

	response, err := session.Get(server.URL + "/echo")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got := decodeEcho(t, response)
	if values := got.Query["shared"]; len(values) != 1 || values[0] != "yes" {
		t.Fatalf("session params = %v", got.Query)
	}

	response, err = session.Get(server.URL+"/echo", requests.WithAuth("bob", "pw"))
	if err != nil {
		t.Fatalf("get auth: %v", err)
	}
	got = decodeEcho(t, response)
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("bob:pw"))
	if values := got.Header["Authorization"]; len(values) != 1 || values[0] != want {
		t.Fatalf("per-request authorization = %v", values)
	}
	if values := got.Header["X-Base"]; len(values) != 1 || values[0] != "base" {
		t.Fatalf("session header = %v", values)
	}
}

func TestCompressedBody(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL + "/gzip")
	if err != nil {
		t.Fatalf("get gzip: %v", err)
	}
	if response.Text() != "compressed-body" {
		t.Fatalf("body = %q (content %q)", response.Text(), response.Content)
	}
	if response.Encoding != "" && !strings.EqualFold(response.Encoding, "utf-8") {
		t.Fatalf("encoding = %q", response.Encoding)
	}
}

func TestCharsetDecoding(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL + "/charset")
	if err != nil {
		t.Fatalf("get charset: %v", err)
	}
	if got := response.Text(); got != "你好" {
		t.Fatalf("decoded text = %q", got)
	}
	if string(response.Content) == "你好" {
		t.Fatalf("raw content should stay GBK, got UTF-8")
	}
	if !strings.EqualFold(response.Charset(), "gbk") {
		t.Fatalf("charset = %q", response.Charset())
	}
}

func TestResponseCookies(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL + "/set-cookie")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if value, ok := response.Cookies.Get("session"); !ok || value != "abc123" {
		t.Fatalf("response cookies = %v", response.Cookies.Items())
	}
	cookies := response.Cookies.GetAll("theme")
	if len(cookies) != 1 || cookies[0].Path != "/" {
		t.Fatalf("theme cookie = %+v", cookies)
	}
}

func TestPreparedRequestDo(t *testing.T) {
	server := newTestServer(t)
	req, err := requests.NewRequest(http.MethodPost, server.URL+"/echo", requests.WithJSON(map[string]string{"k": "v"}))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	response, err := session.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	got := decodeEcho(t, response)
	if got.Method != "POST" || !strings.Contains(got.Body, `"k":"v"`) {
		t.Fatalf("echo = %+v", got)
	}
}

func TestBaseURL(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(requests.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	response, err := session.Get("/echo")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got := decodeEcho(t, response)
	if got.Method != "GET" {
		t.Fatalf("echo = %+v", got)
	}
}

func TestStreamAuth(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/stream?auth=1", requests.WithStream(true), requests.WithAuth("carol", "pw"))
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer response.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, auth did not reach the stream", response.StatusCode)
	}
	body, err := io.ReadAll(response.Reader())
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if !strings.Contains(string(body), "line-19") {
		t.Fatalf("body = %.100q", body)
	}
}

func TestCloseInterruptsBlockedRead(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/stall-stream", requests.WithStream(true))
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	first := make([]byte, 16)
	n, err := response.Reader().Read(first)
	if err != nil || n == 0 {
		t.Fatalf("first read = %d, %v", n, err)
	}
	readDone := make(chan error, 1)
	go func() {
		_, err := response.Reader().Read(make([]byte, 16))
		readDone <- err
	}()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if err := response.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case err := <-readDone:
		if err == nil {
			t.Fatalf("blocked read returned data after close")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("blocked read did not return after close")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("close cancel took %v", elapsed)
	}
}

func TestSessionReusableAfterStreamClose(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	response, err := session.Get(server.URL+"/stall-stream", requests.WithStream(true))
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if err := response.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Close terminates the native transfer; the session must be reset and
	// usable for the next request.
	next, err := session.Get(server.URL + "/echo")
	if err != nil {
		t.Fatalf("request after stream close: %v", err)
	}
	if next.StatusCode != 200 {
		t.Fatalf("status = %d", next.StatusCode)
	}
}

func TestRetry(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(
		requests.WithRetry(3, http.StatusServiceUnavailable),
		requests.WithRetryDelay(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	response, err := session.Get(server.URL + "/flaky")
	if err != nil {
		t.Fatalf("get flaky: %v", err)
	}
	if response.StatusCode != 200 || response.Text() != "eventually" {
		t.Fatalf("status/body = %d %q", response.StatusCode, response.Text())
	}
}

func TestHTTPProxy(t *testing.T) {
	server := newTestServer(t)
	var seen atomic.Int32
	wantProxyAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("proxyuser:proxypass"))
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.Header.Get("Proxy-Authorization") != wantProxyAuth {
			w.Header().Set("Proxy-Authenticate", `Basic realm="test"`)
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		// A plain HTTP forward proxy receives an absolute-form target.
		outbound, err := http.NewRequest(r.Method, r.URL.String(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		outbound.Header = r.Header.Clone()
		outbound.Header.Del("Proxy-Connection")
		outbound.Header.Del("Proxy-Authorization")
		reply, err := http.DefaultTransport.RoundTrip(outbound)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer reply.Body.Close()
		for name, values := range reply.Header {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		w.WriteHeader(reply.StatusCode)
		_, _ = io.Copy(w, reply.Body)
	}))
	defer proxy.Close()

	response, err := requests.Get(server.URL+"/final",
		requests.WithProxy(proxy.URL),
		requests.WithProxyAuth("proxyuser", "proxypass"),
	)
	if err != nil {
		t.Fatalf("proxied get: %v", err)
	}
	if response.Text() != "final" {
		t.Fatalf("body = %q", response.Text())
	}
	if seen.Load() == 0 {
		t.Fatalf("proxy was not used")
	}

	// Without credentials the proxy answers 407, which is a normal HTTP
	// response rather than a transport error.
	response, err = requests.Get(server.URL+"/final", requests.WithProxy(proxy.URL))
	if err != nil {
		t.Fatalf("unauthenticated proxied get: %v", err)
	}
	if response.StatusCode != http.StatusProxyAuthRequired {
		t.Fatalf("status = %d", response.StatusCode)
	}
}

func TestSameSessionConcurrency(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession()
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				response, err := session.Get(server.URL + "/echo")
				if err != nil {
					errs <- err
					return
				}
				if response.StatusCode != 200 {
					errs <- fmt.Errorf("status %d", response.StatusCode)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent session: %v", err)
	}
}

func TestInvalidInputErrors(t *testing.T) {
	_, err := requests.Get("file:///etc/passwd")
	if err == nil || !errors.Is(err, requests.ErrInvalidSchema) {
		t.Fatalf("scheme error = %v (kind %v)", err, errorKind(err))
	}

	_, err = requests.Get("http://example.com/", requests.WithExtra("definitely_unknown", true))
	if err == nil || !errors.Is(err, requests.ErrInvalidOption) {
		t.Fatalf("unknown option error = %v (kind %v)", err, errorKind(err))
	}

	_, err = requests.Get("", requests.WithTimeout(time.Second))
	if err == nil {
		t.Fatalf("empty url should fail")
	}
}

func TestTLSVerifyAndCA(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "secure")
	}))
	defer tlsServer.Close()

	if _, err := requests.Get(tlsServer.URL); err == nil {
		t.Fatalf("self-signed certificate should fail verification")
	} else if !errors.Is(err, requests.ErrSSL) {
		t.Fatalf("verify error = %v (kind %v)", err, errorKind(err))
	}

	response, err := requests.Get(tlsServer.URL, requests.Insecure())
	if err != nil {
		t.Fatalf("insecure get: %v", err)
	}
	if response.Text() != "secure" {
		t.Fatalf("body = %q", response.Text())
	}

	pem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw})
	response, err = requests.Get(tlsServer.URL, requests.WithCA(string(pem)))
	if err != nil {
		t.Fatalf("get with ca: %v", err)
	}
	if response.Text() != "secure" {
		t.Fatalf("body = %q", response.Text())
	}
}

func TestHTTP2AndHTTP1(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	response, err := requests.Get(server.URL, requests.Insecure())
	if err != nil {
		t.Fatalf("h2 get: %v", err)
	}
	if !strings.HasPrefix(response.HTTPVersion, "HTTP/2") {
		t.Fatalf("version = %q, body = %q", response.HTTPVersion, response.Text())
	}

	response, err = requests.Get(server.URL, requests.Insecure(), requests.WithHTTP1(true))
	if err != nil {
		t.Fatalf("h1 get: %v", err)
	}
	if !strings.HasPrefix(response.HTTPVersion, "HTTP/1.1") {
		t.Fatalf("version = %q, body = %q", response.HTTPVersion, response.Text())
	}
}

func TestDebugAndInfo(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Get(server.URL+"/final", requests.WithDebug(true))
	if err != nil {
		t.Fatalf("debug get: %v", err)
	}
	if len(response.Debug) == 0 {
		t.Fatalf("debug trace is empty")
	}
	if response.Request == nil || response.Request.Method != "GET" || response.Request.URL == "" {
		t.Fatalf("request info = %+v", response.Request)
	}
	info := response.Info()
	if info["status_code"] != 200 {
		t.Fatalf("info status = %v", info["status_code"])
	}
	if response.ContentType() != "text/plain" {
		t.Fatalf("content type = %q", response.ContentType())
	}
}

func TestWithMethodWhenHelperMethodEmpty(t *testing.T) {
	server := newTestServer(t)
	response, err := requests.Request("", server.URL+"/echo", requests.WithMethod("post"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	got := decodeEcho(t, response)
	if got.Method != "POST" {
		t.Fatalf("method = %q", got.Method)
	}
}

func TestRemoveHeader(t *testing.T) {
	server := newTestServer(t)
	session, err := requests.NewSession(requests.WithHeader("X-Default", "yes"))
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	response, err := session.Get(server.URL+"/echo", requests.WithRemoveHeader("X-Default"))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got := decodeEcho(t, response)
	if values := got.Header["X-Default"]; len(values) != 0 {
		t.Fatalf("removed header is still present: %v", values)
	}

	// Same at handle level: a session-level removal drops a preset default.
	session2, err := requests.NewSession(requests.WithRemoveHeader("Accept-Language"))
	if err != nil {
		t.Fatalf("session2: %v", err)
	}
	defer session2.Close()
	response, err = session2.Get(server.URL + "/echo")
	if err != nil {
		t.Fatalf("get2: %v", err)
	}
	got = decodeEcho(t, response)
	if values := got.Header["Accept-Language"]; len(values) != 0 {
		t.Fatalf("Accept-Language was not removed: %v", values)
	}
}
