#!/bin/sh
# one2all signaling Hub, Linux/systemd only. Does not edit any reverse proxy.
set -eu
umask 077
version=v0.5.0
base=https://github.com/xmszm/one2all/releases/download/$version
usage() {
    echo 'Usage: sh install-hub.sh --admin SHA256:... --domain hub.example.com (--accept-tos | --proxy) [--check]'
    echo '  --accept-tos: agree to Let’s Encrypt terms; use a dedicated domain and TCP 443.'
    echo '  --proxy: listen only on 127.0.0.1:8787 behind your own HTTPS proxy.'
    echo '  --check: verify download and configuration only; make no system changes.'
}
die() { echo "one2all: $*" >&2; exit 1; }
admin= domain= mode= check=no
while [ $# -gt 0 ]; do
    case $1 in
        --admin) [ $# -ge 2 ] || die 'missing fingerprint'; admin=$2; shift;;
        --domain) [ $# -ge 2 ] || die 'missing domain'; domain=$2; shift;;
        --accept-tos|--proxy) [ -z "$mode" ] || die 'choose exactly one TLS mode'; mode=$1;;
        --check) check=yes;;
        -h|--help) usage; exit 0;;
        *) usage; exit 2;;
    esac
    shift
done
[ -n "$mode" ] || { usage; exit 2; }
export LC_ALL=C
case $admin in *[!A-Za-z0-9:/+]*) die 'invalid admin fingerprint';; esac
printf '%s\n' "$admin" | grep -Eq '^SHA256:[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]$' || die 'copy the complete SHA256 fingerprint from the phone'
case $domain in ''|*[!a-z0-9.-]*) die 'invalid domain';; esac
[ ${#domain} -le 253 ] && printf '%s\n' "$domain" | grep -Eq '^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$' || die 'use a lowercase DNS name without https://, port or path'
[ "$(uname -s)" = Linux ] || die 'Linux required'
case $(uname -m) in
    amd64|x86_64) cpu=amd64; expected='@one2all-hub-linux-amd64@';;
    aarch64|arm64) cpu=arm64; expected='@one2all-hub-linux-arm64@';;
    *) die 'unsupported CPU';;
esac
printf '%s\n' "$expected" | grep -Eq '^[0-9a-f]{64}$' || die 'use the installer from GitHub Releases, not the source template'
for cmd in curl sha256sum mktemp; do command -v "$cmd" >/dev/null || die "missing $cmd"; done
name=one2all-hub
unit=/etc/systemd/system/$name.service
bin=/usr/local/lib/one2all/$version/$name
opts='-listen 127.0.0.1:8787'
cap=
if [ "$mode" = --accept-tos ]; then
    opts="-listen :443 -domain $domain -cert-dir /var/lib/$name/certs -accept-tos"
    cap=CAP_NET_BIND_SERVICE
fi
if [ "$check" = no ]; then
    [ "$(id -u)" = 0 ] || die 'run with sudo to install the system service'
    [ -d /run/systemd/system ] && command -v systemctl >/dev/null || die 'systemd is required'
    [ ! -e "$unit" ] && [ ! -L "$unit" ] && [ ! -e "$bin" ] && [ ! -L "$bin" ] || die 'existing installation found; refusing to overwrite'
    if systemctl cat "$name.service" >/dev/null 2>&1; then die 'existing service found'; fi
    if command -v ss >/dev/null; then
        port=8787; [ -z "$cap" ] || port=443
        [ -z "$(ss -H -ltn "sport = :$port")" ] || die "port $port is busy; use --proxy if HTTPS is already configured"
    fi
fi
tmp=$(mktemp -d /tmp/one2all-hub.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
curl -q -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 --max-time 180 "$base/$name-linux-$cpu" -o "$tmp/hub"
printf '%s  %s\n' "$expected" "$tmp/hub" | sha256sum -c - >/dev/null || die 'SHA-256 mismatch'
cat >"$tmp/unit" <<UNIT
[Unit]
Description=one2all signaling Hub $version
After=network-online.target
Wants=network-online.target
[Service]
ExecStart=$bin -admin $admin $opts
DynamicUser=yes
StateDirectory=$name
StateDirectoryMode=0700
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
CapabilityBoundingSet=$cap
AmbientCapabilities=$cap
Restart=on-failure
RestartSec=5s
[Install]
WantedBy=multi-user.target
UNIT
printf 'Verified %s %s (%s) for https://%s\n' "$name" "$version" "$cpu" "$domain"
[ "$check" = no ] || exit 0
install -d -m 0755 /usr/local/lib/one2all "$(dirname "$bin")"
install -m 0755 "$tmp/hub" "$bin"
install -m 0644 "$tmp/unit" "$unit"
if ! systemctl daemon-reload || ! systemctl enable --now "$name.service"; then
    systemctl disable --now "$name.service" >/dev/null 2>&1 || true
    rm -f "$unit" "$bin"; systemctl daemon-reload || true
    die 'service setup failed; rolled back files'
fi
if [ -n "$cap" ]; then
    health=$(curl -q -fsS --noproxy '*' --resolve "$domain:443:127.0.0.1" --retry 2 --retry-connrefused --max-time 65 "https://$domain/one2all/healthz") || health=''
else
    health=$(curl -q -fsS --noproxy '*' --retry 2 --retry-connrefused --max-time 8 http://127.0.0.1:8787/one2all/healthz) || health=''
    echo 'Configure your HTTPS proxy: /one2all/v2 (WebSocket) -> 127.0.0.1:8787; keep the path.'
fi
[ "$health" = one2all-signal-v2 ] || die 'service installed but health check failed. Inspect: journalctl -u one2all-hub -n 40'
printf 'Local health OK. Phone URL after DNS/TLS setup: https://%s\n' "$domain"
