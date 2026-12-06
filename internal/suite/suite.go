// Package suite is the 4win series: the apps there are, where their
// releases are, and how one is downloaded, checked and installed.
//
// Each app is a repository of Maussoft on GitHub, whose latest release has
// an MSI for amd64 and a SHA256SUMS file. An MSI is only installed when its
// hash is the one in SHA256SUMS and Windows accepts its signature of
// Maussoft B.V.
package suite

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// App is one app of the series.
type App struct {
	Name        string
	Description string
	Replaces    string // what of Windows it does the work of, if anything
	Selected    bool   // selected from the start
}

// Apps are the released apps of the series. The ones that do the work of
// an app that clean4win removes are selected.
var Apps = []App{
	{"calc4win", "Calculator, with numbers of any size", "Calculator", true},
	{"cards4win", "Solitaire, FreeCell and Spider", "Solitaire & Casual Games", true},
	{"mine4win", "Minesweeper", "", true},
	{"note4win", "Notepad, that also opens files of many gigabytes", "Notepad", true},
	{"paint4win", "Paint, with shapes and text you can change later", "Paint", true},
	{"pdf4win", "PDF reader with tabs, annotations, forms and printing", "", true},
	{"photo4win", "Photo viewer that zooms, rotates and plays a slide show", "Photos", true},
	{"psr4win", "Steps Recorder, which records what you click and type", "Steps Recorder", true},
	{"scan4win", "Scan to PDF or PNG with a scanner or a webcam", "Windows Fax and Scan", true},
	{"snip4win", "Snipping Tool, with a pen, a highlighter and black out", "Snipping Tool", true},
	{"word4win", "WordPad, that also does Markdown, Word documents and PDF", "WordPad", true},
	{"otp4win", "Two-factor codes on your desktop, without a phone", "", false},
	{"scp4win", "Cloud storage on any server you can SSH into", "", false},
	{"sfw4win", "A simple firewall on top of the one of Windows", "", false},
	{"srdp4win", "Remote desktop that only connects through SSH", "", false},
	{"ssha4win", "An SSH agent in the notification area", "", false},
}

// Owner is the GitHub account of the series.
const Owner = "maussoft"

// Publisher is the name on the code signing certificate of the series.
const Publisher = "Maussoft B.V."

// RepoURL is the page of an app on GitHub.
func RepoURL(name string) string { return "https://github.com/" + Owner + "/" + name }

func latestURL(name string) string {
	return "https://api.github.com/repos/" + Owner + "/" + name + "/releases/latest"
}

// Release is what install4win needs of the latest release of an app.
type Release struct {
	Version string // without the leading "v"
	MsiName string
	MsiURL  string
	MsiSize int64
	SumsURL string
}

// ParseRelease reads a GitHub "latest release" response of an app and
// finds its amd64 MSI and its SHA256SUMS. Windows on ARM installs the
// amd64 MSI too, and runs it emulated: wixl builds no arm64 MSI.
func ParseRelease(name string, data []byte) (Release, error) {
	var r struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Release{}, fmt.Errorf("%s: cannot read the release: %w", name, err)
	}
	if r.Draft || r.Prerelease {
		return Release{}, fmt.Errorf("%s: no release yet", name)
	}
	rel := Release{Version: strings.TrimPrefix(r.TagName, "v")}
	ghPrefix := "https://github.com/" + Owner + "/" + name + "/releases/download/"
	for _, a := range r.Assets {
		if !strings.HasPrefix(a.URL, ghPrefix) {
			continue
		}
		switch {
		case a.Name == "SHA256SUMS":
			rel.SumsURL = a.URL
		case strings.HasPrefix(a.Name, name+"-") && strings.HasSuffix(a.Name, "-amd64.msi"):
			rel.MsiName, rel.MsiURL, rel.MsiSize = a.Name, a.URL, a.Size
		}
	}
	switch {
	case rel.MsiURL == "":
		return Release{}, fmt.Errorf("%s %s has no installer", name, rel.Version)
	case rel.SumsURL == "":
		return Release{}, fmt.Errorf("%s %s has no SHA256SUMS", name, rel.Version)
	}
	return rel, nil
}

// ParseSums finds the hash of a file in a SHA256SUMS file, as sha256sum
// writes it: the hash, a space, a space or a star, and the name.
func ParseSums(data []byte, file string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		hash, name, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		name = strings.TrimPrefix(strings.TrimLeft(name, " "), "*")
		if name == file && len(hash) == 64 {
			if _, err := hex.DecodeString(hash); err == nil {
				return strings.ToLower(hash), nil
			}
		}
	}
	return "", fmt.Errorf("%s is not in SHA256SUMS", file)
}

// Client talks to GitHub.
type Client struct {
	HTTP      *http.Client
	UserAgent string
}

func (c *Client) get(ctx context.Context, url string, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("GitHub says %s: too many requests from this address, try again in an hour", resp.Status)
		}
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

func (c *Client) read(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := c.get(ctx, url, accept)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// Latest asks GitHub for the latest release of an app.
func (c *Client) Latest(ctx context.Context, name string) (Release, error) {
	data, err := c.read(ctx, latestURL(name), "application/vnd.github+json", 1<<20)
	if err != nil {
		return Release{}, err
	}
	return ParseRelease(name, data)
}

// Download saves the MSI of a release in dir and checks it against
// SHA256SUMS. dir has to be a new folder that only administrators can
// write to: the MSI is installed with their rights.
func (c *Client) Download(ctx context.Context, r Release, dir string, progress func(done, total int64)) (string, error) {
	sums, err := c.read(ctx, r.SumsURL, "", 64<<10)
	if err != nil {
		return "", err
	}
	want, err := ParseSums(sums, r.MsiName)
	if err != nil {
		return "", err
	}
	resp, err := c.get(ctx, r.MsiURL, "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	path := filepath.Join(dir, filepath.Base(r.MsiName))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	total := r.MsiSize
	if total <= 0 {
		total = resp.ContentLength
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), &progressReader{r: io.LimitReader(resp.Body, 500<<20), total: total, fn: progress})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && r.MsiSize > 0 && n != r.MsiSize {
		err = fmt.Errorf("download incomplete: %d of %d bytes", n, r.MsiSize)
	}
	if err == nil {
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			err = fmt.Errorf("%s does not match SHA256SUMS", r.MsiName)
		}
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

type progressReader struct {
	r     io.Reader
	done  int64
	total int64
	fn    func(done, total int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if p.fn != nil && n > 0 {
		p.fn(p.done, p.total)
	}
	return n, err
}
