package main

import (
	"regexp"
	"strings"
)

const releaseBase = "https://github.com/xmszm/one2all/releases/download/" + installerTag + "/"

var invitationArgs = regexp.MustCompile(`^one2all (link o2a2:|join o2n2:)[A-Za-z0-9_-]+$`)

// Only insert locally generated, shell-safe tokens. Keep the invitation out of
// URLs; verify the installer against the digest built into this phone release.
func installCommand(command string, platform int) string {
	if !invitationArgs.MatchString(command) {
		return ""
	}
	args := strings.TrimPrefix(command, "one2all ")
	switch platform {
	case 0:
		return `& { $ErrorActionPreference='Stop'; $p=[IO.Path]::GetTempFileName(); try { Invoke-WebRequest -UseBasicParsing '` + releaseBase + `install.ps1' -OutFile $p -TimeoutSec 60; if ((Get-FileHash -LiteralPath $p).Hash -ne '` + psHash + `') { throw 'one2all: invalid installer checksum' }; & ([scriptblock]::Create([IO.File]::ReadAllText($p))) ` + args + ` } finally { Remove-Item -LiteralPath $p -Force } }`
	case 1:
		return `( set -eu; p=$(mktemp); trap 'rm -f "$p"' EXIT; curl -fsSL --proto '=https' --proto-redir '=https' --max-time 60 '` + releaseBase + `install.sh' -o "$p"; if command -v sha256sum >/dev/null; then h=$(sha256sum <"$p"); else h=$(shasum -a 256 <"$p"); fi; [ "${h%% *}" = '` + shHash + `' ] || { echo 'one2all: invalid installer checksum' >&2; exit 1; }; sh "$p" ` + args + ` )`
	case 2:
		return command
	}
	return ""
}
