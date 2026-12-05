// Package rci is a cgo binding for the rust-curl-impersonate C ABI.
//
// It is the native layer of requests-go: a thin, typed wrapper over the
// `rci_*` functions in `rci.h`. The public requests package never imports C.
//
// The binding is adapted from the upstream `bindings/ffi/go` package so it can
// be pinned to the native library vendored in this module. Ownership follows
// the ABI: every `char *` the library returns is freed with rci_string_free,
// and a handle is released with rci_client_free.
package rci
