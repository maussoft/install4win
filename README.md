# install4win

**Alpha.** The 4win series is not complete yet, and install4win has not
been run on many computers. Check the list before you start.

Installs the apps of the 4win series that you choose: small and free apps
for Windows, without account, ads or AI, that take the place of Notepad,
Paint, Photos, the Snipping Tool, WordPad and more. Written in Go with
[Windigo](https://github.com/rodrigocfd/windigo).

On a new Windows 11, run [clean4win](https://github.com/maussoft/clean4win)
first: it removes the apps that came with Windows, such as the ones that
these apps take the place of.

## Using it

Download `install4win-<version>-amd64.exe` from the
[releases](https://github.com/maussoft/install4win/releases) and run it.
It needs the rights of an administrator, so Windows asks for them. It is not
installed itself: delete it when you are done.

The window is a wizard of three pages:

1. What is going to happen.
2. The apps to install. The list is made from the public repositories of
   [maussoft](https://github.com/maussoft) on GitHub: every repository whose
   name ends in `4win` and whose latest release has an MSI, apart from
   clean4win, tweak4win, install4win and bugs4win. So a new app of the series shows up
   once it is released. The ones that take the place of an app of Windows
   are selected; the column "Instead of" tells which. An app that is new to
   install4win, or installed already, is not selected.
3. The work, with what was installed and what went wrong. Running
   install4win again tries again what went wrong.

The apps are downloaded from their latest release on GitHub and installed
for all users, without questions, in `C:\Program Files`. They are in the
Start menu afterwards and update themselves the way they always do: Check
for updates in their menu.

Not done yet: the 4win apps are not in winget, so their updates are not in
`winget upgrade`.

## Security

- An app is only installed when its MSI has the hash that its `SHA256SUMS`
  lists, and Windows accepts its signature of Maussoft B.V., certificate
  withdrawal included. Otherwise it is skipped with an error.
- The downloads are kept in a new folder in the temporary folder of Windows
  (`C:\Windows\Temp\install4win-*`), where a program without the rights of
  an administrator cannot change them before they are installed. The log
  of each installer is there too.
- Nothing is sent anywhere apart from the requests to GitHub for the
  releases. GitHub allows 60 of those an hour from one address, which is
  more than one run needs.

## Install

Download `install4win-<version>-amd64.exe` from the
[releases](https://github.com/maussoft/install4win/releases). For Windows
on ARM there is `install4win-<version>-arm64.exe`; the 4win apps it
installs are the amd64 builds, which Windows on ARM runs emulated.

Each release has a `SHA256SUMS` file. To check a download, compare its hash
with the one listed there, for example in PowerShell:

    Get-FileHash install4win-<version>-amd64.exe

The exes are signed with a Certum code signing certificate issued to
Maussoft B.V. To check, right-click the file in Explorer, choose Properties
and open the "Digital Signatures" tab. SmartScreen may warn about a new
release until enough people have downloaded it ("More info", "Run anyway").

## Data

install4win keeps no log. When you record a problem in bugs4win, install4win sends to
it what you do and what it does, with pictures of its windows, until you stop the
recording. What you type in password boxes is left out.

## Build (on Linux)

Install the tools once:

    sudo apt install jq wine
    go install github.com/tc-hib/go-winres@latest

    go test ./...
    ./run.sh --demo

`run.sh` builds `install4win.exe` and runs it with Wine. Wine cannot install
the MSIs of the series, so `--demo` pretends to download and install them:
nothing is changed. `INSTALL4WIN_THEME=dark ./run.sh --demo` shows the dark
colours.

`go test ./...` tests the reading of the releases and `SHA256SUMS`, and the
download with its hash check.

The icon is `winres/icon.svg`. After changing it, run `go run ./tools/genicon`
(needs Inkscape) to render the PNG files next to it.

## Release

    ./release.sh          # 0.1.0 -> 0.1.1 (build, the default)
    ./release.sh minor    # 0.1.1 -> 0.2.0
    ./release.sh major    # 0.2.0 -> 1.0.0
    ./release.sh exe      # only build the exes of the current version

`release.sh` needs a clean working tree. It raises the version in
`winres/winres.json`, runs the tests, builds and signs the portable exes for
amd64 and arm64 and `dist/SHA256SUMS`, commits and pushes the version bump
and creates the GitHub release with those three files. It needs `gh` and
[ssctl](https://github.com/mevdschee/simplysign-go), see the top of the
script.

## Layout

- `internal/suite`: the 4win series. `suite.go` is the list of apps, their
  releases on GitHub and the download with its hash check;
  `install_windows.go` checks the signature, runs the installer and finds
  the apps that are installed.
- `internal/ui`: the window. `app.go` is the wizard, `backend.go` what it
  does to Windows (and the demo that only pretends), `theme.go` light and
  dark.
- `cmd/install4win`: the program.
- `tools/genicon`: renders the icon.
