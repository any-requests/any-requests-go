package requests

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Cookie is one cookie with its attributes, mirroring curl_cffi's Cookie.
// Expires is the zero time for a session cookie.
type Cookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain,omitempty"`
	Path     string    `json:"path,omitempty"`
	Secure   bool      `json:"secure,omitempty"`
	HTTPOnly bool      `json:"http_only,omitempty"`
	Expires  time.Time `json:"-"`
}

// String renders the cookie as a Cookie request header value.
func (c Cookie) String() string { return c.Name + "=" + c.Value }

// Cookies is an ordered cookie collection. It is the response cookie set and
// the value Session.Cookies returns for the jar.
type Cookies struct {
	items []Cookie
}

// NewCookies builds a collection from name/value pairs. An odd number of
// arguments panics.
func NewCookies(kv ...string) *Cookies {
	if len(kv)%2 != 0 {
		panic("requests.NewCookies: odd number of arguments")
	}
	c := &Cookies{}
	for i := 0; i < len(kv); i += 2 {
		c.Add(Cookie{Name: kv[i], Value: kv[i+1], Path: "/"})
	}
	return c
}

// Add appends a cookie.
func (c *Cookies) Add(cookie Cookie) *Cookies {
	if cookie.Path == "" {
		cookie.Path = "/"
	}
	c.items = append(c.items, cookie)
	return c
}

// Get returns the value for name and whether it exists. When several cookies
// share the name, the last one wins, matching a Cookie header's build order.
func (c *Cookies) Get(name string) (string, bool) {
	if c == nil {
		return "", false
	}
	for i := len(c.items) - 1; i >= 0; i-- {
		if c.items[i].Name == name {
			return c.items[i].Value, true
		}
	}
	return "", false
}

// GetAll returns every cookie named name.
func (c *Cookies) GetAll(name string) []Cookie {
	if c == nil {
		return nil
	}
	var out []Cookie
	for _, cookie := range c.items {
		if cookie.Name == name {
			out = append(out, cookie)
		}
	}
	return out
}

// Items returns a copy of the cookies in order.
func (c *Cookies) Items() []Cookie {
	if c == nil || len(c.items) == 0 {
		return nil
	}
	out := make([]Cookie, len(c.items))
	copy(out, c.items)
	return out
}

// Len returns the number of cookies.
func (c *Cookies) Len() int {
	if c == nil {
		return 0
	}
	return len(c.items)
}

// Map collapses the cookies into a name->value map.
func (c *Cookies) Map() map[string]string {
	out := map[string]string{}
	if c == nil {
		return out
	}
	for _, cookie := range c.items {
		out[cookie.Name] = cookie.Value
	}
	return out
}

// String renders the Cookie header value.
func (c *Cookies) String() string {
	if c == nil || len(c.items) == 0 {
		return ""
	}
	var b strings.Builder
	for i, cookie := range c.items {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(cookie.String())
	}
	return b.String()
}

// parseSetCookies parses the Set-Cookie header values of one response. Two
// cookies may arrive in one field value, separated by a comma; an Expires date
// also contains a comma, so a comma only separates when the next character is
// not the start of a day-of-month.
func parseSetCookies(values []string) *Cookies {
	out := &Cookies{}
	for _, value := range values {
		for _, piece := range splitSetCookieHeader(value) {
			if cookie, ok := parseSetCookie(piece); ok {
				out.Add(cookie)
			}
		}
	}
	return out
}

func splitSetCookieHeader(value string) []string {
	var pieces []string
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] != ',' {
			continue
		}
		// "Wed, 09 Jun 2021 ..." is part of an Expires attribute.
		if i+2 < len(value) && value[i+1] == ' ' && value[i+2] >= '0' && value[i+2] <= '9' {
			continue
		}
		piece := strings.TrimSpace(value[start:i])
		if piece != "" {
			pieces = append(pieces, piece)
		}
		start = i + 1
	}
	if piece := strings.TrimSpace(value[start:]); piece != "" {
		pieces = append(pieces, piece)
	}
	return pieces
}

func parseSetCookie(text string) (Cookie, bool) {
	parts := strings.Split(text, ";")
	cookie := Cookie{Path: "/"}
	first := strings.TrimSpace(parts[0])
	name, value, found := strings.Cut(first, "=")
	if !found {
		return Cookie{}, false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Cookie{}, false
	}
	cookie.Name = name
	cookie.Value = strings.TrimSpace(value)

	var maxAge time.Duration
	hasMaxAge := false
	for _, attribute := range parts[1:] {
		attribute = strings.TrimSpace(attribute)
		if attribute == "" {
			continue
		}
		key, attributeValue, _ := strings.Cut(attribute, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		attributeValue = strings.TrimSpace(attributeValue)
		switch key {
		case "domain":
			cookie.Domain = strings.TrimPrefix(attributeValue, ".")
		case "path":
			if attributeValue != "" {
				cookie.Path = attributeValue
			}
		case "secure":
			cookie.Secure = true
		case "httponly":
			cookie.HTTPOnly = true
		case "expires":
			if parsed, ok := parseCookieTime(attributeValue); ok {
				cookie.Expires = parsed
			}
		case "max-age":
			if seconds, err := strconv.Atoi(attributeValue); err == nil {
				hasMaxAge = true
				maxAge = time.Duration(seconds) * time.Second
			}
		}
	}
	if hasMaxAge {
		if maxAge <= 0 {
			cookie.Expires = time.Unix(1, 0)
		} else {
			cookie.Expires = time.Now().Add(maxAge)
		}
	}
	return cookie, true
}

func parseCookieTime(value string) (time.Time, bool) {
	layouts := []string{
		http.TimeFormat,
		time.RFC1123,
		time.RFC1123Z,
		time.RFC850,
		time.ANSIC,
		"Mon, 02-Jan-2006 15:04:05 MST",
		"Mon, 02-Jan-06 15:04:05 MST",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// cookiePairs renders cookies as the [name, value] pairs the native options
// JSON expects.
func cookiePairs(cookies map[string]string) [][2]string {
	if len(cookies) == 0 {
		return nil
	}
	keys := make([]string, 0, len(cookies))
	for key := range cookies {
		keys = append(keys, key)
	}
	// Small maps; a stable order keeps request bytes reproducible.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	pairs := make([][2]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, [2]string{key, cookies[key]})
	}
	return pairs
}

func cookieHeader(cookies map[string]string) string {
	if len(cookies) == 0 {
		return ""
	}
	pairs := cookiePairs(cookies)
	var b strings.Builder
	for i, pair := range pairs {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(pair[0])
		b.WriteByte('=')
		b.WriteString(pair[1])
	}
	return b.String()
}

func cookieTimeString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(http.TimeFormat)
}

func (c Cookie) validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("cookie name is required")
	}
	if strings.ContainsAny(c.Name, "=; \t\r\n") {
		return fmt.Errorf("cookie name %q contains an invalid character", c.Name)
	}
	return nil
}
