#!/usr/bin/env bash
# Put the rust-curl-impersonate shared library where the cgo link directives
# expect it: libs/<goos>-<goarch>/.
#
#   ./scripts/install-native.sh                 # from ../rust-curl-impersonate
#   RCI_REPO=/path/to/rust-curl-impersonate ./scripts/install-native.sh
#   RCI_LIB=/path/to/librust_curl_impersonate_ffi.so ./scripts/install-native.sh
#
# The library is looked for in the sibling repository's Cargo target
# directories (host, then --target triple, then release/debug). Pass RCI_LIB to
# use an archive or a system install instead.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
goos="$(go env GOOS)"
goarch="$(go env GOARCH)"

case "$goos/$goarch" in
  linux/amd64)  dir=linux-amd64;  triple=x86_64-unknown-linux-gnu;  lib=librust_curl_impersonate_ffi.so ;;
  linux/arm64)  dir=linux-arm64;  triple=aarch64-unknown-linux-gnu; lib=librust_curl_impersonate_ffi.so ;;
  darwin/amd64) dir=darwin-amd64; triple=x86_64-apple-darwin;       lib=librust_curl_impersonate_ffi.dylib ;;
  darwin/arm64) dir=darwin-arm64; triple=aarch64-apple-darwin;      lib=librust_curl_impersonate_ffi.dylib ;;
  *)
    echo "unsupported host $goos/$goarch; set CGO_LDFLAGS manually" >&2
    exit 1
    ;;
esac

dest="$root/libs/$dir"
mkdir -p "$dest"

candidates=()
if [[ -n "${RCI_LIB:-}" ]]; then
  candidates+=("$RCI_LIB")
else
  repo="${RCI_REPO:-$root/../rust-curl-impersonate}"
  candidates+=(
    "$repo/target/$triple/release/$lib"
    "$repo/target/release/$lib"
    "$repo/target/debug/$lib"
    "$repo/bindings/ffi/target/$triple/release/$lib"
    "$repo/bindings/ffi/target/release/$lib"
  )
fi

source_path=""
for candidate in "${candidates[@]}"; do
  if [[ -f "$candidate" ]]; then
    source_path="$candidate"
    break
  fi
done

if [[ -z "$source_path" ]]; then
  cat >&2 <<MSG
native library not found ($lib for $goos/$goarch). Tried:
$(printf '  %s\n' "${candidates[@]}")

Build it first:
  cargo build -p rust-curl-impersonate-ffi --release \\
    --manifest-path "${RCI_REPO:-$root/../rust-curl-impersonate}/Cargo.toml"

or point the script at an existing file:
  RCI_LIB=/path/to/$lib ./scripts/install-native.sh
MSG
  exit 1
fi

cp -f "$source_path" "$dest/$lib"
chmod 0644 "$dest/$lib"
echo "installed $source_path -> $dest/$lib"

# A cheap proof that the copied bytes are loadable and the ABI is current.
(cd "$root" && go test ./tests -run TestNativeABI -count=1)
