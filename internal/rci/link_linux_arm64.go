//go:build cgo && linux && arm64

package rci

/*
#cgo LDFLAGS: -L${SRCDIR}/../../libs/linux-arm64 -lrust_curl_impersonate_ffi
#cgo LDFLAGS: -Wl,-rpath,$ORIGIN -Wl,-rpath,${SRCDIR}/../../libs/linux-arm64
#cgo LDFLAGS: -lstdc++ -lm -ldl -lpthread
*/
import "C"
