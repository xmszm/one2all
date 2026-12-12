#!/bin/sh
# Linux, trusted checkout only. The optional start action can launch Docker and Certbot.
set -eu
umask 077
cd "$(dirname "$0")"
[ "$(id -u)" = 0 ] || { echo 'Run with sudo on the deployment host.' >&2; exit 1; }
# Prefer an installed Mosquitto 2.0 utility for offline use. Otherwise use
# the same pinned image, isolated from the network and the TLS key.
passwd_tool() {
    if command -v mosquitto_passwd >/dev/null; then
        (cd "$temp" && mosquitto_passwd "$@")
    else
        docker run --rm -it --network none --user 0:0 --entrypoint mosquitto_passwd \
            -v "$PWD/$temp:/work" -w /work eclipse-mosquitto:2.0.23 "$@"
    fi
}
[ ! -L private ] || exit 1
mkdir -p private
chown 0:1883 private
chmod 0750 private
case ${1:-} in
  start)
    # Explicit bootstrap for the private one2all endpoint only. Never replace
    # existing users, stop a web server, or request ACME without confirmation.
    [ $# = 1 ] || { echo 'Usage: setup.sh start' >&2; exit 1; }
    domain=mqtt.xmszm.top
    certdir=/etc/letsencrypt/live/$domain
    command -v openssl >/dev/null || { echo 'Install openssl first.' >&2; exit 1; }
    docker compose config --quiet
    if [ ! -s private/fullchain.pem ] || [ ! -s private/privkey.pem ]; then
      if [ ! -s "$certdir/fullchain.pem" ] || [ ! -s "$certdir/privkey.pem" ]; then
        command -v certbot >/dev/null || { echo 'Install certbot or supply a certificate using setup.sh cert FULLCHAIN PRIVKEY.' >&2; exit 1; }
        printf 'Issue a Let’s Encrypt certificate for %s via standalone TCP 80? Type yes to continue: ' "$domain"
        read -r answer
        [ "$answer" = yes ] || exit 1
        certbot certonly --standalone -d "$domain"
      fi
      sh setup.sh cert "$certdir/fullchain.pem" "$certdir/privkey.pem"
    fi
    openssl x509 -in private/fullchain.pem -checkend 0 -noout
    openssl x509 -in private/fullchain.pem -checkhost "$domain" -noout | grep -F 'does match certificate' >/dev/null || { echo 'Certificate does not match mqtt.xmszm.top.' >&2; exit 1; }
    docker compose pull
    for name in phone pc01; do
      if [ ! -f private/passwd ] || ! grep -q "^$name:" private/passwd; then
        printf 'Set a separate MQTT password for %s:\n' "$name"
        sh setup.sh user "$name"
      fi
    done
    [ -s private/acl ] || { echo 'Missing ACL: run setup.sh user phone to regenerate.' >&2; exit 1; }
    docker compose up -d
    docker compose ps
    echo 'Test from the phone: Settings > Signaling > one2all. Computer username: pc01.'
    ;;
  cert)
    [ $# = 3 ] && [ -s "$2" ] && [ -s "$3" ] || { echo 'cert /absolute/path/fullchain.pem /absolute/path/privkey.pem' >&2; exit 1; }
    openssl x509 -in "$2" -checkend 0 -noout
    openssl x509 -in "$2" -pubkey -noout >private/cert.pub
    openssl pkey -in "$3" -passin pass: -pubout >private/key.pub
    cmp -s private/cert.pub private/key.pub || { echo 'Certificate and key do not match.' >&2; exit 1; }
    rm -f private/cert.pub private/key.pub
    cp "$2" private/fullchain.tmp
    cp "$3" private/privkey.tmp
    for file in fullchain privkey; do
      chown 0:1883 "private/$file.tmp"; chmod 0640 "private/$file.tmp"; mv "private/$file.tmp" "private/$file.pem"
    done
    ;;
  user|remove)
    [ $# = 2 ] && printf '%s\n' "$2" | grep -Eq '^(phone|pc[0-9]{1,8})$' || { echo 'Use phone, pc01, pc02, etc.' >&2; exit 1; }
    case $2 in *[!a-z0-9]*) exit 1;; esac
    temp=$(mktemp -d private/work.XXXXXX)
    trap 'rm -rf "$temp"' EXIT
    if [ -e private/passwd ]; then cp private/passwd "$temp/passwd"; chmod 0600 "$temp/passwd"; fi
    if [ "$1" = remove ]; then
      passwd_tool -D passwd "$2"
    elif [ -f "$temp/passwd" ]; then
      passwd_tool passwd "$2"
    else
      passwd_tool -c passwd "$2"
    fi
    # No anonymous or global read/write rule. Only exact subscriptions are used.
    awk -F: 'NF >= 2 {
      if ($1 == "phone") {subto="phone";pubto="pc"}
      else if ($1 ~ /^pc[0-9]+$/) {subto="pc";pubto="phone"}
      else exit 1
      print "user " $1
      print "topic read one2all/v1/+/+/" subto
      print "topic write one2all/v1/+/+/" pubto
    }' "$temp/passwd" >"$temp/acl"
    for file in passwd acl; do chown 1883:1883 "$temp/$file"; chmod 0600 "$temp/$file"; mv "$temp/$file" "private/$file"; done
    ;;
  *) echo 'Usage: setup.sh start | cert FULLCHAIN PRIVKEY | user phone | user pc01 | remove pc01' >&2; exit 1;;
esac
echo 'Files prepared. Start or restart the signal service to apply.'
