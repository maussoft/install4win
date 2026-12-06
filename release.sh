#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install jq gh
# go install github.com/mevdschee/simplysign-go/cmd/ssctl@latest
#
# Code signing uses ssctl (github.com/mevdschee/simplysign-go) with the Certum
# certificate of Maussoft B.V., whose key stays in the Certum cloud
# (SimplySign). Run "ssctl login" first, with a token from the SimplySign
# mobile app.
#
# Releases a new version of install4win:
#
#   ./release.sh          # 0.1.0 -> 0.1.1 (build, the default)
#   ./release.sh minor    # 0.1.1 -> 0.2.0
#   ./release.sh major    # 0.2.0 -> 1.0.0
#   ./release.sh exe      # only build the exes of the current version
#
# The version is file_version in winres/winres.json, as
# "major.minor.build.revision". The revision goes up on every release.
#
# install4win runs once on a new Windows and is not installed itself, so
# there is no MSI: the script builds the portable
# dist/install4win-<version>-amd64.exe and dist/install4win-<version>-arm64.exe
# and dist/SHA256SUMS, commits and pushes the version bump and creates the
# GitHub release v<version> with those three files. With "exe" it stops after
# building: nothing is changed, committed or published.
set -e
cd "$(dirname "$0")"

part=${1:-build}
case $part in major | minor | build | exe) ;; *)
	echo "usage: $0 [major|minor|build|exe]" >&2
	exit 1
	;;
esac
if [ $part != exe ] && [ -n "$(git status --porcelain)" ]; then
	echo "working tree not clean, commit first" >&2
	exit 1
fi

# Code signing, required for a release, optional for "exe".
signing=1
if ! command -v ssctl >/dev/null || ! ssctl info >/dev/null; then
	[ $part = exe ] || {
		echo "cannot sign: install ssctl and run \"ssctl login\", see the top of $0" >&2
		exit 1
	}
	echo "warning: building unsigned, ssctl not found or not logged in" >&2
	signing=
fi
sign() {
	[ -n "$signing" ] || return 0
	ssctl sign --name install4win --url https://github.com/maussoft/install4win "$1"
}

# Bump the version.
json=winres/winres.json
ver=$(jq -r '.RT_VERSION["#1"]["0000"].fixed.file_version' $json)
IFS=. read -r major minor build revision <<<"$ver"
case $part in
major) major=$((major + 1)) minor=0 build=0 ;;
minor) minor=$((minor + 1)) build=0 ;;
build) build=$((build + 1)) ;;
esac
[ $part = exe ] || revision=$((revision + 1))
version=$major.$minor.$build
if [ $part != exe ]; then
	jq --arg v "$version" --arg fv "$version.$revision" '
	  .RT_VERSION["#1"]["0000"].fixed.file_version = $fv |
	  .RT_VERSION["#1"]["0000"].fixed.product_version = $fv |
	  .RT_VERSION["#1"]["0000"].info["0409"].FileVersion = $v |
	  .RT_VERSION["#1"]["0000"].info["0409"].ProductVersion = $v
	' $json >$json.tmp && mv $json.tmp $json
	echo "Releasing install4win $version (revision $revision)"
fi

~/go/bin/go-winres make --arch amd64,arm64 --out cmd/install4win/rsrc
go test ./...
GOOS=windows go vet ./...
rm -rf dist && mkdir dist
amd=dist/install4win-$version-amd64.exe
arm=dist/install4win-$version-arm64.exe
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H windowsgui -s -w -X main.version=$version" -o $amd ./cmd/install4win
GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-H windowsgui -s -w -X main.version=$version" -o $arm ./cmd/install4win
sign $amd
sign $arm
(cd dist && sha256sum "$(basename $amd)" "$(basename $arm)" >SHA256SUMS)
ls -l $amd $arm
cat dist/SHA256SUMS
[ $part != exe ] || exit 0

# Commit, push and publish.
git commit -q -m "Release v$version" $json
git push
gh release create v$version --title v$version $amd $arm dist/SHA256SUMS
