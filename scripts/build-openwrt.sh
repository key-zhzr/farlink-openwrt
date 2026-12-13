#!/bin/sh
# Build the release assets for github.com/key-zhzr/farlink-openwrt.
set -eu
cd "$(dirname "$0")/.."
version=${VERSION:-dev}
case "$version" in *[!a-zA-Z0-9._+-]*) echo 'Invalid VERSION' >&2; exit 1 ;; esac
out=${DIST_DIR:-dist}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/farlink-build.XXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
if [ "$#" -eq 0 ]; then
	set -- amd64 arm64 armv7 mipsle mips riscv64
fi
export CGO_ENABLED=0 GOOS=linux
export COPYFILE_DISABLE=1
cp install-openwrt.sh "$work/"
for arch do
	unset GOARM GOMIPS
	case "$arch" in
		amd64|arm64|riscv64) export GOARCH="$arch" ;;
		armv7) export GOARCH=arm GOARM=7 ;;
		mips|mipsle) export GOARCH="$arch" GOMIPS=softfloat ;;
		*) echo "Unsupported architecture $arch" >&2; exit 1 ;;
	esac
	base=farlink-router-linux-$arch
	printf 'Building %s %s\n' "$base" "$version"
	go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w -X main.version=$version" -o "$work/$base" .
	mkdir -p "$work/package/$base"
	cp "$work/$base" "$work/package/$base/farlink-router"
	cp openwrt/files/farlink-router.init openwrt/files/farlink-router.config install-openwrt.sh "$work/package/$base/"
	tar -czf "$work/$base.tar.gz" -C "$work/package" "$base"
done
(
	cd "$work"
	if command -v sha256sum >/dev/null; then
		sha256sum farlink-router-linux-* install-openwrt.sh > SHA256SUMS.txt
	else
		shasum -a 256 farlink-router-linux-* install-openwrt.sh > SHA256SUMS.txt
	fi
	mv farlink-router-linux-* install-openwrt.sh SHA256SUMS.txt "$out/"
)
