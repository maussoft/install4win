#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install wine
#
# Cross compiles install4win.exe for Windows and runs it with Wine:
#
#   ./run.sh --demo       # pretends to install, nothing is changed
#
# Wine has no Windows Installer that installs the MSIs of the series, so try
# it with --demo. INSTALL4WIN_THEME=dark shows the dark colours.
set -e
cd "$(dirname "$0")"

missing=
command -v go >/dev/null || missing="$missing go"
command -v wine >/dev/null || missing="$missing wine"
winres=$(command -v go-winres || echo ~/go/bin/go-winres)
[ -x "$winres" ] || missing="$missing go-winres"
if [ -n "$missing" ]; then
	echo "missing:$missing" >&2
	echo "install with: sudo apt install golang wine" >&2
	echo "              go install github.com/tc-hib/go-winres@latest" >&2
	exit 1
fi

"$winres" make --in winres/winres.json --arch amd64 --out cmd/install4win/rsrc
GOOS=windows GOARCH=amd64 go build -ldflags=-H=windowsgui -o install4win.exe ./cmd/install4win
exec wine install4win.exe "$@"
