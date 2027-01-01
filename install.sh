#!/bin/sh
set -eu

repository="daussho/demiurge"
install_dir="${DEMIURGE_INSTALL_DIR:-${HOME:?HOME must be set}/.local/bin}"
os="$(uname -s)"
arch="$(uname -m)"

case "$os" in
  Linux) os="linux" ;;
  Darwin) os="darwin" ;;
  *) echo "Demiurge supports Linux and macOS; found $os." >&2; exit 1 ;;
esac

case "$arch" in
  x86_64|amd64) arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *) echo "Demiurge supports amd64 and arm64; found $arch." >&2; exit 1 ;;
esac

if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1; then
  echo "curl and tar are required." >&2
  exit 1
fi
if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
  echo "sha256sum or shasum is required to verify the download." >&2
  exit 1
fi

asset="demiurge_${os}_${arch}.tar.gz"
base="https://github.com/${repository}/releases/latest/download"
tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/demiurge-install.XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT HUP INT TERM

curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
  "$base/checksums.txt" -o "$tmp_dir/checksums.txt"
curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
  "$base/$asset" -o "$tmp_dir/$asset"

expected="$(awk -v name="$asset" '$2 == name || $2 == "*" name { print $1; exit }' "$tmp_dir/checksums.txt")"
case "$expected" in
  ''|*[!0-9a-fA-F]*) echo "No valid checksum found for $asset." >&2; exit 1 ;;
esac
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp_dir/$asset" | awk '{ print $1 }')"
else
  actual="$(shasum -a 256 "$tmp_dir/$asset" | awk '{ print $1 }')"
fi
if [ "$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')" != "$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')" ]; then
  echo "Checksum verification failed for $asset." >&2
  exit 1
fi

tar -xzf "$tmp_dir/$asset" -C "$tmp_dir" demiurge
mkdir -p "$install_dir"
install -m 0755 "$tmp_dir/demiurge" "$install_dir/demiurge"
echo "Installed $("$install_dir/demiurge" version) to $install_dir/demiurge"
case ":${PATH:-}:" in
  *":$install_dir:"*) ;;
  *) echo "Add $install_dir to PATH to run 'demiurge' directly." ;;
esac
