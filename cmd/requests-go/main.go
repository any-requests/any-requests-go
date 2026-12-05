// Command requests-go is a curl-like client for the requests-go library. It
// exercises the same public API an application uses, so it doubles as a
// manual integration check.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	requests "github.com/cc11001100/crawler-requests/requests-go"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "requests-go:", err)
		os.Exit(1)
	}
}

func run() error {
	flags := flag.NewFlagSet("requests-go", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)

	var (
		method         = flags.String("X", "GET", "HTTP method")
		headers        stringList
		data           = flags.String("d", "", "request body ('@file' reads a file)")
		jsonBody       = flags.String("json", "", "JSON request body")
		formParts      stringList
		output         = flags.String("o", "", "write the body to this file")
		profile        = flags.String("profile", "", "impersonation profile (default chrome150)")
		proxy          = flags.String("x", "", "proxy URL")
		timeout        = flags.Duration("timeout", 30*time.Second, "total timeout")
		connectTimeout = flags.Duration("connect-timeout", 0, "connect timeout")
		insecure       = flags.Bool("k", false, "skip TLS certificate verification")
		noRedirects    = flags.Bool("no-redirects", false, "return the first 3xx response")
		maxRedirects   = flags.Int("max-redirects", 0, "redirect cap (0 = engine default)")
		headOnly       = flags.Bool("I", false, "send HEAD")
		userAgent      = flags.String("A", "", "User-Agent header")
		user           = flags.String("u", "", "basic auth user:password")
		cookie         = flags.String("b", "", "cookie header value or 'name=value'")
		http1          = flags.Bool("http1.1", false, "force HTTP/1.1")
		httpVersion    = flags.String("http-version", "", "protocol preference (1.1, 2.0, 3, v3only)")
		verbose        = flags.Bool("v", false, "print status, protocol and headers to stderr")
		showProfiles   = flags.Bool("profiles", false, "list selectable profiles")
		profileInfo    = flags.String("profile-info", "", "print metadata for a profile")
		showVersion    = flags.Bool("version", false, "print the native ABI version")
	)
	flags.Var(&headers, "H", "request header name:value (repeatable)")
	flags.Var(&formParts, "F", "multipart field name=value or name=@path (repeatable)")

	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}

	if *showVersion {
		fmt.Println(requests.Version())
		return nil
	}
	if *showProfiles {
		profiles, err := requests.Profiles()
		if err != nil {
			return err
		}
		for _, name := range profiles {
			fmt.Println(name)
		}
		return nil
	}
	if *profileInfo != "" {
		info, err := requests.LookupProfile(*profileInfo)
		if err != nil {
			return err
		}
		encoded, _ := json.MarshalIndent(info, "", "  ")
		fmt.Println(string(encoded))
		return nil
	}

	if flags.NArg() != 1 {
		flags.Usage()
		return fmt.Errorf("exactly one URL is required")
	}
	target := flags.Arg(0)

	// Like curl, a body turns an implicit GET (no -X) into POST.
	methodSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "X" {
			methodSet = true
		}
	})
	if !methodSet && *method == http.MethodGet &&
		(*data != "" || *jsonBody != "" || len(formParts) > 0) {
		*method = http.MethodPost
	}

	options := []requests.Option{requests.WithTimeout(*timeout)}
	if *profile != "" {
		options = append(options, requests.WithImpersonate(*profile))
	}
	if *connectTimeout > 0 {
		options = append(options, requests.WithConnectTimeout(*connectTimeout))
	}
	if *proxy != "" {
		options = append(options, requests.WithProxy(*proxy))
	}
	if *insecure {
		options = append(options, requests.Insecure())
	}
	if *noRedirects {
		options = append(options, requests.WithAllowRedirects(false))
	}
	if *maxRedirects > 0 {
		options = append(options, requests.WithMaxRedirects(*maxRedirects))
	}
	if *http1 {
		options = append(options, requests.WithHTTP1(true))
	}
	if *httpVersion != "" {
		options = append(options, requests.WithHTTPVersion(*httpVersion))
	}
	if *userAgent != "" {
		options = append(options, requests.WithHeader("User-Agent", *userAgent))
	}
	if *user != "" {
		username, password, _ := strings.Cut(*user, ":")
		options = append(options, requests.WithAuth(username, password))
	}
	if *cookie != "" {
		options = append(options, requests.WithHeader("Cookie", *cookie))
	}
	for _, header := range headers {
		name, value, ok := strings.Cut(header, ":")
		if !ok {
			return fmt.Errorf("invalid header %q, want name:value", header)
		}
		options = append(options, requests.WithHeader(strings.TrimSpace(name), strings.TrimSpace(value)))
	}
	if *data != "" {
		body, err := readBody(*data)
		if err != nil {
			return err
		}
		options = append(options, requests.WithBody(body))
	}
	if *jsonBody != "" {
		options = append(options, requests.WithBody([]byte(*jsonBody)))
		options = append(options, requests.WithHeader("Content-Type", "application/json"))
	}
	for _, part := range formParts {
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("invalid -F %q, want name=value or name=@path", part)
		}
		if strings.HasPrefix(value, "@") {
			options = append(options, requests.WithFile(requests.FilePath(name, strings.TrimPrefix(value, "@"))))
		} else {
			options = append(options, requests.WithFile(requests.FormValue(name, value)))
		}
	}

	if *headOnly {
		*method = http.MethodHead
	}

	response, err := requests.Request(*method, target, options...)
	if err != nil {
		return err
	}
	defer response.Close()
	if *verbose {
		fmt.Fprintf(os.Stderr, "%s %s %s\n", response.HTTPVersion, response.Status, response.URL)
		for _, pair := range response.Headers.Items() {
			fmt.Fprintf(os.Stderr, "%s: %s\n", pair[0], pair[1])
		}
		fmt.Fprintf(os.Stderr, "elapsed=%s size=%d remote=%s:%d\n",
			response.Elapsed, len(response.Content), response.PrimaryIP, response.PrimaryPort)
	}
	if *output != "" {
		return response.Save(*output)
	}
	_, err = io.Copy(os.Stdout, response.Reader())
	return err
}

func readBody(value string) ([]byte, error) {
	if strings.HasPrefix(value, "@") {
		return os.ReadFile(strings.TrimPrefix(value, "@"))
	}
	return []byte(value), nil
}
