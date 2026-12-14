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
version=v0.8.1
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
    one2all-linux-amd64) expected='776c507dee10b14309bb90e99f6eeb1ea8563f861273684352db141187b2c0f2';;
    one2all-linux-arm64) expected='a63fa45e59eee63cdc21ecda72a085ee3971dc976971e72eaf5fd9107c640360';;
    one2all-darwin-amd64) expected='6453466bff7364752065be105d84ef7c5b8724f88b0b8325e8c3aa684f86afe1';;
    one2all-darwin-arm64) expected='4080c65e1e7f115b37d29d13eb79914e2c5979b9f792026465cec42c59bbd2f9';;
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
