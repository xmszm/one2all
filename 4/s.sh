(
set -eu
exec </dev/tty
[ -t 0 ] || exit 1
case ${1-} in
    o2a2:*) set -- link "$1" ;;
    o2n2:*) set -- join "$1" ;;
    help) set -- help ;;
    ??????|??????.*) set -- pair "$1" ;;
    *) set -- pair "o2p3:${1:?Missing invitation}" ;;
esac
#!/bin/sh
# Install for this user only. The invitation is local argv, never a query string.
set -eu
umask 077
case ${1-} in link|join|pair|help) ;; *) echo 'Expected link, join, pair or help' >&2; exit 2;; esac
version=v0.8.2
base="https://github.com/xmszm/one2all/releases/download/$version"
case $(uname -s) in Linux) os=linux;; Darwin) os=darwin;; *) echo 'Unsupported OS' >&2; exit 1;; esac
case $(uname -m) in x86_64|amd64) cpu=amd64;; aarch64|arm64) cpu=arm64;; *) echo 'Unsupported CPU' >&2; exit 1;; esac
asset="one2all-$os-$cpu"
dir="${HOME:?}/.local/share/one2all/$version"
exe="$dir/one2all"
mkdir -p "$dir"
tmp=$(mktemp -d "$dir/download.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
fetch() { curl -q -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 20 --max-time 180 "$base/$1" -o "$tmp/$1"; }
case $asset in
    one2all-linux-amd64) expected='95f6022fe528f4111d9033e9d36f3a35123b4696c10a08e8cace98c0d10b5461';;
    one2all-linux-arm64) expected='995f53a70efe994aec38cdc5818fe5f075f565d6e3ea03f348e0081c964b341e';;
    one2all-darwin-amd64) expected='6488c88927089403fade729e4b2b393d71b4db5754c281a7d8cde5dd9e72506e';;
    one2all-darwin-arm64) expected='53415db0585b7b3f8802c505db512353de445a3f3a3325560e7913c6508e2635';;
esac
case $expected in ''|*[!a-f0-9]*) echo 'Invalid checksum' >&2; exit 1;; esac
[ ${#expected} -eq 64 ] || exit 1
verify() {
    if command -v sha256sum >/dev/null; then value=$(sha256sum <"$1"); else value=$(shasum -a 256 <"$1"); fi
    [ "${value%% *}" = "$expected" ] || { echo "Checksum mismatch: $1" >&2; exit 1; }
}
if [ ! -e "$exe" ]; then
    fetch "$asset"
    verify "$tmp/$asset"
    chmod 700 "$tmp/$asset"
    mv "$tmp/$asset" "$exe"
fi
verify "$exe"
printf 'one2all %s : %s\n' "$version" "$exe"
"$exe" "$@"

)
