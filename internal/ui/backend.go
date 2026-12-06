//go:build windows

package ui

import (
	"context"
	"errors"
	"time"

	"github.com/maussoft/install4win/internal/suite"
)

// backend is what the window does to Windows. The demo has one that only
// pretends.
type backend interface {
	Apps(ctx context.Context) ([]suite.App, []error, error)
	Installed() map[string]string
	Install(ctx context.Context, app suite.App, progress func(done, total int64)) error
}

// real changes Windows.
type real struct {
	client *suite.Client
	dir    string // the folder for the downloads, made at the first one
}

func (r *real) Apps(ctx context.Context) ([]suite.App, []error, error) { return r.client.Apps(ctx) }

func (r *real) Installed() map[string]string { return suite.Installed() }

func (r *real) Install(ctx context.Context, app suite.App, progress func(done, total int64)) error {
	if r.dir == "" {
		dir, err := suite.WorkFolder()
		if err != nil {
			return err
		}
		r.dir = dir
	}
	return r.client.Install(ctx, app, r.dir, progress)
}

// demo shows what install4win does, and touches nothing.
type demo struct{}

// demoRepos are what the public repositories of the series looked like.
const demoRepos = `[
 {"name":"calc4win","description":"Calculator for Windows with numbers of any size, written in Go"},
 {"name":"cards4win","description":"Solitaire, FreeCell and Spider for Windows, without ads, account or subscription, written in Go"},
 {"name":"lock4win","description":"Puts a password on files and folders as an AES zip, or takes it off a zip, 7z or rar archive, written in Go"},
 {"name":"mine4win","description":"Minesweeper for Windows, without ads, account or subscription, written in Go"},
 {"name":"note4win","description":"Notepad clone for Windows that opens huge files, written in Go"},
 {"name":"otp4win","description":"Lightweight TOTP authenticator for Windows written in Go"},
 {"name":"paint4win","description":"Classic Paint for Windows with text and shapes you can still change after saving, written in Go"},
 {"name":"pdf4win","description":"PDF reader for Windows with tabs, annotations, form filling and printing, written in Go"},
 {"name":"photo4win","description":"Basic photo viewer for Windows that zooms, rotates and plays a slide show, written in Go"},
 {"name":"psr4win","description":"Problem Steps Recorder clone for Windows that saves video, written in Go"},
 {"name":"scan4win","description":"Scan to PDF or PNG on Windows with a scanner or a webcam, written in Go"},
 {"name":"scp4win","description":"Explorer-like cloud storage on top of SSH/SFTP for Windows"},
 {"name":"sfw4win","description":"Simple firewall for Windows like Kerio or ufw, on top of the Windows firewall, written in Go"},
 {"name":"snip4win","description":"Snipping Tool clone for Windows with black out, written in Go"},
 {"name":"srdp4win","description":"Remote desktop client for Windows that only connects through SSH, written in Go"},
 {"name":"ssha4win","description":"SSH agent for Windows in the notification area, written in Go"},
 {"name":"word4win","description":"WordPad replacement for Windows with Markdown, RTF, HTML, DOCX, ODT and PDF support"}]`

func (demo) Apps(ctx context.Context) ([]suite.App, []error, error) {
	time.Sleep(time.Second)
	apps, _, err := suite.ParseRepos([]byte(demoRepos))
	for i := range apps {
		apps[i].Release.Version = "0.1.0"
	}
	suite.SortApps(apps)
	return apps, nil, err
}

func (demo) Installed() map[string]string { return map[string]string{"note4win": "0.1.0"} }

func (demo) Install(ctx context.Context, app suite.App, progress func(done, total int64)) error {
	if app.Name == "scan4win" {
		time.Sleep(300 * time.Millisecond)
		return errors.New("scan4win-0.1.0-amd64.msi does not match SHA256SUMS (demo)")
	}
	const total = 4 << 20
	for done := int64(0); done <= total; done += total / 10 {
		if err := ctx.Err(); err != nil {
			return err
		}
		progress(done, total)
		time.Sleep(60 * time.Millisecond)
	}
	return nil
}
