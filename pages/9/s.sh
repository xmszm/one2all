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
version=v0.8.7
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
    one2all-linux-amd64) expected='0b10a753acc5392f9b7f62f9612c1359753f9510c48b63f3f6d16141bf9572b7';;
    one2all-linux-arm64) expected='e8ca38ee1ee080ca0b28b9c245636dd1ec6fa01073adb9ebfa90e1817da70c6c';;
    one2all-darwin-amd64) expected='b031d4e09bbe5b98fba91a8a189f8a1408c337dbdc2c196cbb8a79c21d8fcc66';;
    one2all-darwin-arm64) expected='eb40123e6292348234d872e97067a576714cabe04c033eab0ae5b171b5c871b4';;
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
