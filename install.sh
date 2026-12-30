#!/bin/sh
# Installs inco on Linux or macOS from its GitHub releases:
#
#   curl -fsSL https://raw.githubusercontent.com/itevia/inco/main/install.sh | sh
#
# Variables:
#   INCO_VERSION      release to install, such as v0.1.0 (default: the latest)
#   INCO_INSTALL_DIR  folder of the binary (default: ~/.local/bin)
#
# The archive is checked against the checksums.txt of the release before
# anything is installed. No administrator right is needed.
set -eu

repo="itevia/inco"
# INCO_BASE_URL serves the release files from elsewhere, for tests only.
base_url="${INCO_BASE_URL:-https://github.com/$repo/releases}"
version="${INCO_VERSION:-latest}"
install_dir="${INCO_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
	echo "inco install: $*" >&2
	exit 1
}

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "unsupported system $(uname -s): use install.ps1 on Windows, or download inco from https://github.com/$repo/releases" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported architecture $(uname -m): inco is published for amd64 and arm64" ;;
esac

asset="inco_${os}_${arch}.tar.gz"
if [ "$version" = latest ]; then
	url="$base_url/latest/download"
else
	url="$base_url/download/$version"
fi

download() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		fail "curl or wget is needed"
	fi
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		fail "sha256sum or shasum is needed to check the download"
	fi
}

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $asset ($version)"
for file in "$asset" checksums.txt; do
	download "$url/$file" "$tmp/$file" ||
		fail "cannot download $url/$file; check that release $version exists and holds $file: https://github.com/$repo/releases"
done

expected="$(awk -v name="$asset" '$2 == name { print $1 }' "$tmp/checksums.txt")"
[ -n "$expected" ] || fail "$asset is not listed in checksums.txt"
actual="$(sha256 "$tmp/$asset")"
[ "$actual" = "$expected" ] || fail "checksum mismatch for $asset: nothing was installed"

tar -xzf "$tmp/$asset" -C "$tmp" inco
mkdir -p "$install_dir"
mv "$tmp/inco" "$install_dir/inco"
chmod 755 "$install_dir/inco"
if [ "$os" = darwin ]; then
	# curl sets no quarantine flag, but a copy made by other means may have one.
	xattr -d com.apple.quarantine "$install_dir/inco" 2>/dev/null || true
fi

echo "Installed $("$install_dir/inco" version) in $install_dir"
case ":$PATH:" in
*":$install_dir:"*) ;;
*)
	case "${SHELL:-}" in
	*/zsh) profile="$HOME/.zshrc" ;;
	*/bash) profile="$HOME/.bashrc" ;;
	*) profile="your shell profile" ;;
	esac
	echo "$install_dir is not on your PATH. Add this line to $profile, then open a new terminal:"
	echo "  export PATH=\"$install_dir:\$PATH\""
	;;
esac
