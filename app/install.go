package main

import (
	"regexp"
	"strings"

	"one2all/core/online"
)

const releaseBase = "https://github.com/xmszm/one2all/releases/download/" + installerTag + "/"

var invitationArgs = regexp.MustCompile(`^one2all (link o2a2:|join o2n2:)[A-Za-z0-9_-]+$`)

// The parent shell may be either cmd.exe or PowerShell. No dollar variables
// inside the double-quoted child command: the parent would expand them first.
// Verify the exact downloaded bytes before interpreting either installer.
func installCommand(command string, platform int) string {
	if strings.HasPrefix(command, "one2all pair ") {
		t, err := online.ParseTicket(strings.TrimPrefix(command, "one2all pair "))
		if err != nil || t.Command() != command {
			return ""
		}
	} else if !invitationArgs.MatchString(command) {
		return ""
	}
	args := strings.TrimPrefix(command, "one2all ")
	switch platform {
	case 0:
		return `powershell.exe -NoProfile -Command "Set-Variable p ([IO.Path]::Combine([IO.Path]::GetTempPath(),[guid]::NewGuid().ToString()+'.ps1'));try{Invoke-WebRequest -UseBasicParsing '` + releaseBase + `install.ps1' -TimeoutSec 60 -OutFile (gv p -ValueOnly) -ErrorAction Stop;if((Get-FileHash -LiteralPath (gv p -ValueOnly)).Hash -ne '` + psHash + `'){throw 'SHA256'};& (gv p -ValueOnly) ` + args + `}finally{Remove-Item -LiteralPath (gv p -ValueOnly) -ErrorAction SilentlyContinue}"`
	case 1:
		return `(set -e; p=$(mktemp); trap 'rm -f "$p"' EXIT; curl -qfsSL --proto '=https' --max-time 60 ` + releaseBase + `install.sh -o "$p"; h=$(sha256sum <"$p" 2>/dev/null || shasum -a 256 <"$p"); [ "${h%% *}" = ` + shHash + ` ] || exit 1; sh "$p" ` + args + `)`
	case 2:
		return command
	}
	return ""
}
