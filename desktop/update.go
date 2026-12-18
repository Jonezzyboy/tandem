package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// caskURL is the Homebrew cask, the source of truth for the latest version:
// the release workflow rewrites it only after the release's downloads are
// attached, so a version read from it can always be installed.
var caskURL = "https://raw.githubusercontent.com/Jonezzyboy/homebrew-tandem/main/Casks/tandem-repos.rb"

var (
	caskVersion = regexp.MustCompile(`(?m)^\s*version\s+"([^"]+)"`)
	caskSHA256  = regexp.MustCompile(`(?m)^\s*sha256\s+"([0-9a-f]{64})"`)
)

type Update struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	// Newer is whether Version is ahead of the running app.
	Newer bool `json:"newer"`
	// SHA256 is the release zip's checksum from the cask. It lives in a
	// different repo from the release, so one leaked token can't swap both.
	SHA256 string `json:"-"`
}

var errAppStoreUpdates = errors.New("the App Store keeps this version of Tandem up to date")

// CheckUpdate reads the latest installable version from the cask. A dev
// build is never behind.
func (a *App) CheckUpdate() (Update, error) {
	if sandboxed() {
		return Update{}, errAppStoreUpdates
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, caskURL, nil)
	if err != nil {
		return Update{}, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Update{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Update{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Update{}, err
	}
	m := caskVersion.FindSubmatch(body)
	if m == nil {
		return Update{}, errors.New("the Homebrew cask names no version")
	}
	v := string(m[1])
	u := Update{Version: v, URL: "https://github.com/Jonezzyboy/tandem/releases/tag/v" + v, Newer: newerVersion(v, version)}
	if m := caskSHA256.FindSubmatch(body); m != nil {
		u.SHA256 = string(m[1])
	}
	return u, nil
}

// newerVersion reports whether a is a higher x.y.z than b; anything that
// doesn't parse, such as "dev", is never newer or older.
func newerVersion(a, b string) bool {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka || !okb {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
