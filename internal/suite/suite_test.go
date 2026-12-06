package suite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const release = `{"tag_name":"v0.1.6","draft":false,"prerelease":false,"assets":[
 {"name":"calc4win-0.1.6-amd64.exe","browser_download_url":"https://github.com/maussoft/calc4win/releases/download/v0.1.6/calc4win-0.1.6-amd64.exe","size":10},
 {"name":"calc4win-0.1.6-amd64.msi","browser_download_url":"https://github.com/maussoft/calc4win/releases/download/v0.1.6/calc4win-0.1.6-amd64.msi","size":1234},
 {"name":"SHA256SUMS","browser_download_url":"https://github.com/maussoft/calc4win/releases/download/v0.1.6/SHA256SUMS","size":300}]}`

func TestParseRelease(t *testing.T) {
	r, err := ParseRelease("calc4win", []byte(release))
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "0.1.6" || r.MsiName != "calc4win-0.1.6-amd64.msi" || r.MsiSize != 1234 || !strings.HasSuffix(r.SumsURL, "/SHA256SUMS") {
		t.Errorf("got %+v", r)
	}
	// The assets of another repository are not taken.
	if _, err := ParseRelease("note4win", []byte(release)); err == nil {
		t.Error("the MSI of calc4win was taken for note4win")
	}
	if _, err := ParseRelease("calc4win", []byte(`{"tag_name":"v1","prerelease":true}`)); err == nil {
		t.Error("a prerelease was taken")
	}
}

func TestParseSums(t *testing.T) {
	h := strings.Repeat("ab", 32)
	sums := "0000 short.msi\n" + h + "  calc4win-0.1.6-amd64.msi\n" + strings.Repeat("cd", 32) + " *other.exe\n"
	got, err := ParseSums([]byte(sums), "calc4win-0.1.6-amd64.msi")
	if err != nil || got != h {
		t.Errorf("got %q, %v", got, err)
	}
	if got, _ := ParseSums([]byte(sums), "other.exe"); got != strings.Repeat("cd", 32) {
		t.Errorf("binary mode: got %q", got)
	}
	if _, err := ParseSums([]byte(sums), "short.msi"); err == nil {
		t.Error("a short hash was taken")
	}
}

func TestDownload(t *testing.T) {
	msi := []byte("not really an MSI")
	sum := sha256.Sum256(msi)
	sums := hex.EncodeToString(sum[:]) + "  app-1.0.0-amd64.msi\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA256SUMS":
			w.Write([]byte(sums))
		case "/app.msi":
			w.Write(msi)
		case "/bad.msi":
			w.Write([]byte("something else entirely"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{UserAgent: "test"}
	rel := Release{MsiName: "app-1.0.0-amd64.msi", MsiURL: srv.URL + "/app.msi", SumsURL: srv.URL + "/SHA256SUMS"}

	var last int64
	path, err := c.Download(context.Background(), rel, t.TempDir(), func(done, _ int64) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != string(msi) || last != int64(len(msi)) {
		t.Errorf("got %q, progress %d", b, last)
	}

	dir := t.TempDir()
	rel.MsiURL = srv.URL + "/bad.msi"
	if _, err := c.Download(context.Background(), rel, dir, nil); err == nil || !strings.Contains(err.Error(), "SHA256SUMS") {
		t.Errorf("a file with another hash was accepted: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("the bad download was left behind")
	}
}

func TestParseRepos(t *testing.T) {
	data := `[
	 {"name":"calc4win","description":"Calculator for Windows with numbers of any size, written in Go"},
	 {"name":"clean4win"},{"name":"install4win"},{"name":"bugs4win"},{"name":"tweak4win"},
	 {"name":"mvc","description":"Simple C# web framework"},
	 {"name":"old4win","archived":true},
	 {"name":"forked4win","fork":true},
	 {"name":"secret4win","private":true},
	 {"name":"4win"},
	 {"name":"deck4win","description":"Slide decks for Windows in Markdown"}]`
	apps, n, err := ParseRepos([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if n != 11 || len(apps) != 2 {
		t.Fatalf("got %d of %d: %+v", len(apps), n, apps)
	}
	calc, deck := apps[0], apps[1]
	if calc.Description != "Calculator for Windows with numbers of any size" || calc.Replaces != "Calculator" || !calc.Selected {
		t.Errorf("calc4win = %+v", calc)
	}
	if deck.Selected || deck.Replaces != "" {
		t.Errorf("a new app is selected: %+v", deck)
	}
}

func TestClientApps(t *testing.T) {
	asset := func(name, file string) string {
		return `{"name":"` + file + `","browser_download_url":"https://github.com/maussoft/` + name + `/releases/download/v1.0.0/` + file + `","size":1}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orgs/maussoft/repos":
			if r.URL.Query().Get("type") != "public" {
				t.Errorf("not only the public repositories: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`[{"name":"note4win"},{"name":"mine4win"},{"name":"deck4win"},{"name":"exe4win"},{"name":"install4win"}]`))
		case "/repos/maussoft/note4win/releases/latest", "/repos/maussoft/mine4win/releases/latest":
			name := strings.Split(r.URL.Path, "/")[3]
			w.Write([]byte(`{"tag_name":"v1.0.0","assets":[` + asset(name, name+"-1.0.0-amd64.msi") + `,` + asset(name, "SHA256SUMS") + `]}`))
		case "/repos/maussoft/exe4win/releases/latest":
			w.Write([]byte(`{"tag_name":"v1.0.0","assets":[` + asset("exe4win", "exe4win-1.0.0-amd64.exe") + `]}`))
		default:
			http.NotFound(w, r) // deck4win has no release yet
		}
	}))
	defer srv.Close()
	c := &Client{UserAgent: "test", API: srv.URL}
	apps, skipped, err := c.Apps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range apps {
		names = append(names, a.Name+" "+a.Release.Version)
	}
	if strings.Join(names, ",") != "mine4win 1.0.0,note4win 1.0.0" || len(skipped) != 0 {
		t.Errorf("got %q, skipped %v", names, skipped)
	}
}
