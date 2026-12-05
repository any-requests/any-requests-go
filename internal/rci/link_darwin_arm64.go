//go:build cgo && darwin && arm64

package rci

/*
#cgo LDFLAGS: -L${SRCDIR}/../../libs/darwin-arm64 -lrust_curl_impersonate_ffi
#cgo LDFLAGS: -Wl,-rpath,$ORIGIN -Wl,-rpath,${SRCDIR}/../../libs/darwin-arm64
#cgo LDFLAGS: -lc++ -lm -lpthread
*/
import "C"
