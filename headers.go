package requests

import (
	"net/textproto"
	"sort"
	"strings"
)

// Headers is an ordered, case-insensitive multi-value header container.
//
// Names keep the spelling they were added with; lookups are case-insensitive.
// Duplicate names are preserved in arrival order, like curl_cffi's Headers.
// The zero value is empty and safe to use.
type Headers struct {
	pairs [][2]string
}

// NewHeaders builds a Headers from alternating name/value arguments. An odd
// number of arguments panics, which is a programmer error at construction.
func NewHeaders(kv ...string) *Headers {
	if len(kv)%2 != 0 {
		panic("requests.NewHeaders: odd number of arguments")
	}
	h := &Headers{}
	for i := 0; i < len(kv); i += 2 {
		h.Add(kv[i], kv[i+1])
	}
	return h
}

// HeadersFromMap builds a Headers from a map. Map iteration order is not
// preserved; use NewHeaders when order matters. A nil map yields empty
// Headers.
func HeadersFromMap(values map[string]string) *Headers {
	h := &Headers{}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		h.Add(key, values[key])
	}
	return h
}

// Set replaces every existing value for name with value. The new pair keeps
// the position (and spelling) of the first existing value, so replacing a
// header does not move it in the header order.
func (h *Headers) Set(name, value string) *Headers {
	name = strings.TrimSpace(name)
	if name == "" {
		return h
	}
	replaced := false
	kept := h.pairs[:0]
	for _, pair := range h.pairs {
		if strings.EqualFold(pair[0], name) {
			if !replaced {
				kept = append(kept, [2]string{pair[0], value})
				replaced = true
			}
			continue
		}
		kept = append(kept, pair)
	}
	h.pairs = kept
	if !replaced {
		h.pairs = append(h.pairs, [2]string{name, value})
	}
	return h
}

// Add appends a value without removing existing ones.
func (h *Headers) Add(name, value string) *Headers {
	name = strings.TrimSpace(name)
	if name == "" {
		return h
	}
	h.pairs = append(h.pairs, [2]string{name, value})
	return h
}

// Get returns the first value for name, or "".
func (h *Headers) Get(name string) string {
	for _, pair := range h.pairs {
		if strings.EqualFold(pair[0], name) {
			return pair[1]
		}
	}
	return ""
}

// Values returns every value for name in order.
func (h *Headers) Values(name string) []string {
	var values []string
	for _, pair := range h.pairs {
		if strings.EqualFold(pair[0], name) {
			values = append(values, pair[1])
		}
	}
	return values
}

// Has reports whether name is present, even with an empty value.
func (h *Headers) Has(name string) bool {
	for _, pair := range h.pairs {
		if strings.EqualFold(pair[0], name) {
			return true
		}
	}
	return false
}

// Del removes every value for name.
func (h *Headers) Del(name string) *Headers {
	kept := h.pairs[:0]
	for _, pair := range h.pairs {
		if !strings.EqualFold(pair[0], name) {
			kept = append(kept, pair)
		}
	}
	h.pairs = kept
	return h
}

// Items returns the pairs in order. The caller owns the returned slice.
func (h *Headers) Items() [][2]string {
	if h == nil || len(h.pairs) == 0 {
		return nil
	}
	out := make([][2]string, len(h.pairs))
	copy(out, h.pairs)
	return out
}

// Len returns the number of name/value pairs, duplicates included.
func (h *Headers) Len() int {
	if h == nil {
		return 0
	}
	return len(h.pairs)
}

// Clone returns an independent copy.
func (h *Headers) Clone() *Headers {
	if h == nil {
		return &Headers{}
	}
	return &Headers{pairs: append([][2]string(nil), h.pairs...)}
}

// ToMap collapses duplicates into a map of value slices.
func (h *Headers) ToMap() map[string][]string {
	out := map[string][]string{}
	if h == nil {
		return out
	}
	for _, pair := range h.pairs {
		key := textproto.CanonicalMIMEHeaderKey(pair[0])
		if key == "" {
			key = pair[0]
		}
		out[key] = append(out[key], pair[1])
	}
	return out
}

// String renders the header block the way it appears on the wire.
func (h *Headers) String() string {
	if h == nil {
		return ""
	}
	var b strings.Builder
	for _, pair := range h.pairs {
		b.WriteString(pair[0])
		b.WriteString(": ")
		b.WriteString(pair[1])
		b.WriteString("\r\n")
	}
	return b.String()
}

// headerPairsFromMap converts a map for the native options JSON. It sorts keys
// so two runs produce the same bytes.
func headerPairsFromMap(values map[string]string) [][2]string {
	if len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([][2]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, [2]string{key, values[key]})
	}
	return pairs
}
