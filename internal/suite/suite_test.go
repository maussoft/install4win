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

func TestApps(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range Apps {
		if seen[a.Name] || !strings.HasSuffix(a.Name, "4win") || a.Description == "" {
			t.Errorf("bad app %+v", a)
		}
		seen[a.Name] = true
	}
}
