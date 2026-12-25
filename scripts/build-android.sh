#!/usr/bin/env bash
# Build the Android binary of one architecture with the NDK. cgo is on, unlike
# the other platforms: without it Go cannot ask the system for DNS on Android
# (there is no resolv.conf) and cannot link anything but arm64.
#
# Usage: scripts/build-android.sh {arm64|arm|amd64|386} {OUTPUT}
# Environment: ANDROID_NDK_HOME or ANDROID_NDK_LATEST_HOME, VERSION (optional).
set -euo pipefail

arch="${1:?usage: build-android.sh {arm64|arm|amd64|386} {OUTPUT}}"
out="${2:?usage: build-android.sh {arm64|arm|amd64|386} {OUTPUT}}"
api=24
ndk="${ANDROID_NDK_HOME:-${ANDROID_NDK_LATEST_HOME:?no Android NDK found}}"

case "${arch}" in
  arm64) triple=aarch64-linux-android ;;
  arm) triple=armv7a-linux-androideabi ;;
  amd64) triple=x86_64-linux-android ;;
  386) triple=i686-linux-android ;;
  *)
    echo "unknown architecture: ${arch}" >&2
    exit 2
    ;;
esac

export GOOS=android GOARCH="${arch}" GOARM=7 CGO_ENABLED=1
export CC="${ndk}/toolchains/llvm/prebuilt/linux-x86_64/bin/${triple}${api}-clang"

# Devices with 16 KB memory pages refuse binaries aligned to 4 KB.
go build -trimpath \
  -ldflags "-s -w -X main.version=${VERSION:-dev} -extldflags=-Wl,-z,max-page-size=16384" \
  -o "${out}" ./cmd/netivri
