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
	Installed() map[string]string
	Install(ctx context.Context, name string, progress func(done, total int64)) (string, error)
}

// real changes Windows.
type real struct {
	client *suite.Client
	dir    string // the folder for the downloads, made at the first one
}

func (r *real) Installed() map[string]string { return suite.Installed() }

func (r *real) Install(ctx context.Context, name string, progress func(done, total int64)) (string, error) {
	if r.dir == "" {
		dir, err := suite.WorkFolder()
		if err != nil {
			return "", err
		}
		r.dir = dir
	}
	return r.client.Install(ctx, name, r.dir, progress)
}

// demo shows what install4win does, and touches nothing.
type demo struct{}

func (demo) Installed() map[string]string { return map[string]string{"note4win": "0.1.11"} }

func (demo) Install(ctx context.Context, name string, progress func(done, total int64)) (string, error) {
	if name == "scan4win" {
		time.Sleep(300 * time.Millisecond)
		return "", errors.New("GitHub says 403 Forbidden: too many requests from this address, try again in an hour (demo)")
	}
	const total = 4 << 20
	for done := int64(0); done <= total; done += total / 10 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		progress(done, total)
		time.Sleep(60 * time.Millisecond)
	}
	return "0.1.0", nil
}
