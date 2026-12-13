#!/bin/sh
# Standalone release installer for https://github.com/key-zhzr/farlink-openwrt
set -eu
umask 077

fail() {
	printf '%s\n' "$*" >&2
	exit 1
}

architecture() {
	cpu=$(uname -m)
	case "$cpu" in
		x86_64|amd64) echo amd64 ;;
		aarch64|arm64) echo arm64 ;;
		armv7*|armv8l) echo armv7 ;;
		riscv64) echo riscv64 ;;
		mipsel*|mipsle*) echo mipsle ;;
		mips*)
			# uname commonly says mips for both byte orders.
			arches=$(opkg print-architecture 2>/dev/null || apk --print-arch 2>/dev/null || true)
			case "$arches" in
				*mipsel*|*mipsle*) echo mipsle ;;
				*mips_*) echo mips ;;
				*)
					case $(od -An -tu1 -j5 -N1 /bin/busybox 2>/dev/null | tr -d ' ') in
						1) echo mipsle ;;
						2) echo mips ;;
						*) fail 'Cannot determine MIPS byte order. Set FARLINK_ARCH=mips or mipsle.' ;;
					esac ;;
			esac ;;
		*) fail "Unsupported CPU $cpu" ;;
	esac
}

fetch() {
	if command -v uclient-fetch >/dev/null; then
		uclient-fetch -q -O "$2" "$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$1"
	else
		curl -fsSL -o "$2" "$1"
	fi
}

[ "$(id -u)" = 0 ] || fail 'Run as root on OpenWrt.'
if [ ! -f /etc/openwrt_release ] || [ ! -f /etc/rc.common ]; then
	fail 'Expected OpenWrt with procd.'
fi
service=/etc/init.d/farlink-router
config=/etc/config/farlink-router
binary=/usr/sbin/farlink-router
case ${1:-install} in
	--uninstall|--purge)
		if [ -x "$service" ]; then
			"$service" stop || true
			"$service" disable
		fi
		rm -f "$service" "$binary"
		if [ "$1" = --purge ]; then
			rm -f "$config" /etc/farlink-router/binding.json
			rmdir /etc/farlink-router 2>/dev/null || true
		fi
		echo 'Farlink Router removed. Remove the router from the Farlink account to revoke its credential.'
		exit 0 ;;
	install|--local) ;;
	*) fail 'Usage: install-openwrt.sh [--local DIRECTORY | --uninstall | --purge]' ;;
esac

arch=${FARLINK_ARCH:-$(architecture)}
case "$arch" in
	amd64|arm64|armv7|mipsle|mips|riscv64) ;;
	*) fail "Unsupported architecture $arch" ;;
esac
work=$(mktemp -d /tmp/farlink.XXXXXX)
trap 'rm -rf "$work"; rm -f "$binary.new" "$service.new"' EXIT
trap 'exit 1' HUP INT TERM
if [ "${1:-}" = --local ]; then
	src=${2:?Supply the extracted package directory}
else
	base=https://github.com/key-zhzr/farlink-openwrt/releases
	if [ -n "${FARLINK_VERSION:-}" ]; then
		base=$base/download/$FARLINK_VERSION
	else
		base=$base/latest/download
	fi
	archive=farlink-router-linux-$arch.tar.gz
	fetch "$base/SHA256SUMS.txt" "$work/SHA256SUMS.txt"
	fetch "$base/$archive" "$work/$archive"
	expected=$(awk -v file="$archive" '$2 == file {print $1}' "$work/SHA256SUMS.txt")
	actual=$(sha256sum "$work/$archive")
	if [ -z "$expected" ] || [ "${actual%% *}" != "$expected" ]; then
		fail 'Archive SHA-256 mismatch.'
	fi
	tar -xzf "$work/$archive" -C "$work"
	src=$work/farlink-router-linux-$arch
fi

if [ ! -f "$src/farlink-router" ] || [ ! -f "$src/farlink-router.init" ] || [ ! -f "$src/farlink-router.config" ]; then
	fail 'Incomplete Farlink Router package.'
fi
mkdir -p /usr/sbin /etc/config /etc/init.d
cp "$src/farlink-router" "$binary.new"
cp "$src/farlink-router.init" "$service.new"
chmod 755 "$binary.new" "$service.new"
version=$("$binary.new" -version) || fail "Binary cannot run on $arch. Check FARLINK_ARCH."
if [ -x "$service" ]; then
	"$service" stop || true
fi
mv -f "$binary.new" "$binary"
mv -f "$service.new" "$service"
[ -f "$config" ] || cp "$src/farlink-router.config" "$config"
identity=$("$binary" -identity)
"$service" enable
"$service" start
listen=$(uci -q get farlink-router.main.listen || echo 127.0.0.1:9098)
printf 'Farlink Router %s installed (%s)\nRouter identity: %s\nLocal setup: http://%s/\n' "$version" "$arch" "$identity" "$listen"
printf 'On your computer, run ssh -N -L 9098:%s root@ROUTER_IP and open http://127.0.0.1:9098/ to enter the Farlink pairing code.\n' "$listen"
