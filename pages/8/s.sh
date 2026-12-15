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
version=v0.8.6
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
    one2all-linux-amd64) expected='ac8de5c584a5ff3ebdcab6daaa8941315b41ab554afc3118b5fdf03cad6ab060';;
    one2all-linux-arm64) expected='37701372ca32c08bc0653de72ab641d097ea60dd9c7b846c3cd93f6d6b179b16';;
    one2all-darwin-amd64) expected='e6944ed890d60df464b22441d92a87845f5e13d7eec6b63a185c786c8f756571';;
    one2all-darwin-arm64) expected='c9b0f4e3f98781e93638b928e84d2f62408bea573f18d535bcd4a33daebac927';;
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
