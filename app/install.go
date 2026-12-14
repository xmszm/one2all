package main

import (
	"regexp"
	"strings"

	"one2all/core/online"
)

const releaseBase = "https://github.com/xmszm/one2all/releases/download/" + installerTag + "/"

const quickBase = "https://xmszm.github.io/one2all/" + quickRevision + "/"

var invitationArgs = regexp.MustCompile(`^one2all (link o2a2:|join o2n2:)[A-Za-z0-9_-]+$`)

// The parent shell may be either cmd.exe or PowerShell. No dollar variables
// inside the double-quoted child command: the parent would expand them first.
// Verify the exact downloaded bytes before interpreting either installer.
func installCommand(command string, platform int) string {
	if strings.HasPrefix(command, "one2all pair ") {
		t, err := online.ParseTicket(strings.TrimPrefix(command, "one2all pair "))
		if err != nil || t.Command() != command {
			text := strings.TrimPrefix(command, "one2all pair ")
			if short, e := online.ParseShort(text); e == nil && short.Token() == text {
				if platform == 2 {
					return "one2all " + text
				}
			} else {
				return ""
			}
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

// Pages paths are versioned but not immutable. For independent verification
// of the script itself, use installCommand rather than the quick path.
func quickInstall(command string, platform int) string {
	if installCommand(command, 2) == "" {
		return ""
	}
	_, token, _ := strings.Cut(strings.TrimPrefix(command, "one2all "), " ")
	token = strings.TrimPrefix(token, "o2p3:")
	switch platform {
	case 0:
		// No $ expansion in the calling shell. Both CMD and PowerShell run
		// the same child command; the token is a separate literal argument.
		return `powershell -c "&(iex(irm ` + quickBase + `w.txt)) '` + token + `'"`
	case 1:
		// The wrapper parses as a single subshell and reopens /dev/tty for
		// consent. Never pass the invitation to curl or in the request URL.
		return `curl -qfsS ` + quickBase + `s.sh|sh -s -- ` + token
	}
	return ""
}
