# libs/

The cgo link directives in `internal/rci/link_*.go` point at
`libs/<goos>-<goarch>/`. The Go module does not build the native layer; it
links the shared library built by
[rust-curl-impersonate](../../rust-curl-impersonate) (C ABI v6).

```
libs/
  linux-amd64/librust_curl_impersonate_ffi.so     # bundled release build
  linux-arm64/librust_curl_impersonate_ffi.so     # created by install-native.sh
  darwin-amd64/librust_curl_impersonate_ffi.dylib
  darwin-arm64/librust_curl_impersonate_ffi.dylib
```

## Refresh the library

```sh
./scripts/install-native.sh
# or point at a release archive / system install:
RCI_LIB=/path/to/librust_curl_impersonate_ffi.so ./scripts/install-native.sh
```

The script copies the file and then runs `TestNativeABI`, so a wrong
architecture or an old ABI fails immediately instead of at the first request.

Build the native side yourself with:

```sh
cargo build -p rust-curl-impersonate-ffi --release \
  --manifest-path ../rust-curl-impersonate/Cargo.toml
```

## Other targets

There is no link directive for Windows or for 32-bit targets. For those, pass
the linker flags explicitly:

```sh
CGO_LDFLAGS="-L/path/to/lib -lrust_curl_impersonate_ffi" go build
```

On Windows the ABI is a DLL: it must sit beside the executable (or on `PATH`)
at run time, and cgo needs an import library (`.dll.a` with mingw,
`.dll.lib` with MSVC).

Two rpaths are baked in: `$ORIGIN` (the executable's own directory) and the
absolute `libs/<platform>` path of the checkout. So a checkout runs without
`LD_LIBRARY_PATH` / `DYLD_LIBRARY_PATH`, and a distributed binary finds a
`.so`/`.dylib` placed next to it even after the source tree is gone.
