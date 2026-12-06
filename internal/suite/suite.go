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
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// App is one app of the series.
type App struct {
	Name        string
	Description string
	Replaces    string  // what of Windows it does the work of, if anything
	Selected    bool    // selected from the start
	Release     Release // its latest release
}

// Owner is the GitHub account of the series.
const Owner = "maussoft"

// Publisher is the name on the code signing certificate of the series.
const Publisher = "Maussoft B.V."

// notApps are the repositories of the series that are no app to install.
var notApps = map[string]bool{
	"clean4win":   true, // runs once, before install4win
	"tweak4win":   true, // portable, changes Windows
	"install4win": true, // this
	"bugs4win":    true, // for testers
}

// hint is what install4win knows of an app beyond its repository.
type hint struct {
	replaces string
	selected bool
}

// hints are the apps that do the work of an app that clean4win removes, or
// that most people want. They are selected. An app that is not here, such
// as one that is new in the series, is not.
var hints = map[string]hint{
	"calc4win":  {"Calculator", true},
	"cards4win": {"Solitaire & Casual Games", true},
	"mine4win":  {"", true},
	"note4win":  {"Notepad", true},
	"paint4win": {"Paint", true},
	"pdf4win":   {"", true},
	"photo4win": {"Photos", true},
	"psr4win":   {"Steps Recorder", true},
	"scan4win":  {"Windows Fax and Scan", true},
	"snip4win":  {"Snipping Tool", true},
	"word4win":  {"WordPad", true},
}

// RepoURL is the page of an app on GitHub.
func RepoURL(name string) string { return "https://github.com/" + Owner + "/" + name }

// apiURL is where the API of GitHub is.
const apiURL = "https://api.github.com"

func (c *Client) api() string {
	if c.API != "" {
		return c.API
	}
	return apiURL
}

// repo is the part of a repository in the GitHub API that install4win needs.
type repo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Private     bool   `json:"private"`
	Archived    bool   `json:"archived"`
	Fork        bool   `json:"fork"`
	Disabled    bool   `json:"disabled"`
}

// IsApp reports whether a repository of the series is an app to offer.
func IsApp(name string) bool {
	return strings.HasSuffix(name, "4win") && len(name) > len("4win") && !notApps[strings.ToLower(name)]
}

// ParseRepos reads a page of the public repositories of the account and
// returns the ones that are apps of the series.
func ParseRepos(data []byte) ([]App, int, error) {
	var repos []repo
	if err := json.Unmarshal(data, &repos); err != nil {
		return nil, 0, fmt.Errorf("cannot read the list of apps: %w", err)
	}
	var apps []App
	for _, r := range repos {
		if r.Private || r.Archived || r.Fork || r.Disabled || !IsApp(r.Name) {
			continue
		}
		h := hints[r.Name]
		apps = append(apps, App{
			Name:        r.Name,
			Description: cleanDescription(r.Description),
			Replaces:    h.replaces,
			Selected:    h.selected,
		})
	}
	return apps, len(repos), nil
}

// cleanDescription makes the description of a repository fit the list:
// that it is written in Go tells the user nothing.
func cleanDescription(d string) string {
	d = strings.Join(strings.Fields(d), " ")
	for _, tail := range []string{", written in Go", " written in Go"} {
		d = strings.TrimSuffix(d, tail)
	}
	return d
}

// SortApps puts the selected apps first, then the others, each by name.
func SortApps(apps []App) {
	sort.SliceStable(apps, func(i, j int) bool {
		if apps[i].Selected != apps[j].Selected {
			return apps[i].Selected
		}
		return apps[i].Name < apps[j].Name
	})
}

// Apps lists the apps of the series that have a release with an
// installer, from the public repositories of the account on GitHub. It asks
// GitHub once for the repositories and once for each app; an app that
// cannot be asked about is left out, and reported in skipped.
func (c *Client) Apps(ctx context.Context) (apps []App, skipped []error, err error) {
	for page := 1; page <= 10; page++ {
		url := fmt.Sprintf("%s/orgs/%s/repos?type=public&per_page=100&page=%d", c.api(), Owner, page)
		data, err := c.read(ctx, url, "application/vnd.github+json", 4<<20)
		if err != nil {
			return nil, nil, err
		}
		found, n, err := ParseRepos(data)
		if err != nil {
			return nil, nil, err
		}
		apps = append(apps, found...)
		if n < 100 {
			break
		}
	}
	// The releases, a few at a time.
	errs := make([]error, len(apps))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range apps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			apps[i].Release, errs[i] = c.Latest(ctx, apps[i].Name)
		}()
	}
	wg.Wait()
	var released []App
	for i, a := range apps {
		if errors.Is(errs[i], ErrNotFound) || errors.Is(errs[i], ErrNoInstaller) {
			continue // not released yet, or not as an MSI
		}
		if errs[i] != nil {
			skipped = append(skipped, errs[i])
			continue
		}
		released = append(released, a)
	}
	SortApps(released)
	return released, skipped, nil
}

func latestURL(api, name string) string {
	return api + "/repos/" + Owner + "/" + name + "/releases/latest"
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
		return Release{}, fmt.Errorf("%s: %w", name, ErrNotFound)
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
		return Release{}, fmt.Errorf("%s %s: %w", name, rel.Version, ErrNoInstaller)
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

// ErrNotFound is what GitHub says of a repository without a release.
var ErrNotFound = errors.New("not found")

// ErrNoInstaller tells that a release has no MSI for amd64.
var ErrNoInstaller = errors.New("no installer")

// Client talks to GitHub.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	API       string // the API of GitHub; empty is api.github.com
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
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%s: %w", url, ErrNotFound)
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
	data, err := c.read(ctx, latestURL(c.api(), name), "application/vnd.github+json", 1<<20)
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
