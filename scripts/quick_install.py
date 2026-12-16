"""Wrap exact, already pinned Release scripts for interactive GitHub Pages setup."""
from pathlib import Path
import re
import sys

root = Path(__file__).resolve().parents[1]


def wrappers(bootstrap):
    # Parse as one compound command: a truncated response must not run a
    # prefix. Never let shell source or piped input answer any consent prompt.
    unix = '''(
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
'''
    # Return a script block, not a function installed in the caller's session.
    # All arguments are values, never part of the downloaded source.
    win = '''{
param([string]$Token)
$ErrorActionPreference = 'Stop'
if (!$Token) { throw 'Missing invitation' }
if ($Token -clike 'o2a2:*') { $Mode = 'link' }
elseif ($Token -clike 'o2n2:*') { $Mode = 'join' }
elseif ($Token -cmatch '^[A-Z2-9]{6}([.]|$)') { $Mode = 'pair' }
elseif ($Token -ceq 'help') { $Mode = 'help'; $Token = '' }
else { $Mode = 'pair'; $Token = 'o2p3:' + $Token }
& {
'''
    return {
        's.sh': unix.encode() + (bootstrap/'install.sh').read_bytes() + b'\n)\n',
        'w.txt': win.encode() + (bootstrap/'install.ps1').read_bytes() + b'\n} $Mode $Token\n}\n',
    }


def check(revision, write=False):
    if not re.fullmatch('[1-9][0-9]*|[a-z]', revision):
        sys.exit('Expected a positive integer or a single lowercase letter')
    folder = root/'pages'/revision
    if write:
        folder.mkdir(parents=True, exist_ok=False)  # Never change a published path.
    for name, data in wrappers(root/'bootstrap').items():
        path = folder/name
        if write:
            path.write_bytes(data)
        if not path.exists() or path.read_bytes() != data:
            sys.exit(f'{path} differs from bootstrap; generate a new revision')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('Usage: python scripts/quick_install.py NEW_REVISION')
    check(sys.argv[1], write=True)
