//go:build cgo && darwin && amd64

package rci

/*
#cgo LDFLAGS: -L${SRCDIR}/../../libs/darwin-amd64 -lrust_curl_impersonate_ffi
#cgo LDFLAGS: -Wl,-rpath,$ORIGIN -Wl,-rpath,${SRCDIR}/../../libs/darwin-amd64
#cgo LDFLAGS: -lc++ -lm -lpthread
*/
import "C"
