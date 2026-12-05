//go:build cgo && linux && amd64

package rci

// The native layer ships as a shared library in libs/<os>-<arch>/. The module
// carries the Linux x86_64 build; other platforms point CGO_LDFLAGS at the
// archive for their target (see scripts/install-native.sh).
//
// The rpath is resolved from this file's directory at build time, so a
// `go test ./...` in a checkout works without LD_LIBRARY_PATH.

/*
#cgo LDFLAGS: -L${SRCDIR}/../../libs/linux-amd64 -lrust_curl_impersonate_ffi
#cgo LDFLAGS: -Wl,-rpath,$ORIGIN -Wl,-rpath,${SRCDIR}/../../libs/linux-amd64
#cgo LDFLAGS: -lstdc++ -lm -ldl -lpthread
*/
import "C"
