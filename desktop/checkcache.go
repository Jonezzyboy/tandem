package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

const passedFile = "checks-passed.json"

// passedFileMu serialises Checks recording into the same change's file.
var passedFileMu sync.Mutex

// passedChecks remembers, per change, the state each leg was in when all its
// checks last passed, so an unchanged leg can be skipped.
type passedChecks struct {
	mu   sync.Mutex
	path string
	legs map[string]string
}

func (a *App) passedChecks(id string) *passedChecks {
	p := &passedChecks{path: filepath.Join(a.store.Dir(id), passedFile), legs: map[string]string{}}
	if data, err := os.ReadFile(p.path); err == nil {
		json.Unmarshal(data, &p.legs)
	}
	return p
}

func (p *passedChecks) same(leg, state string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return state != "" && p.legs[leg] == state
}

// record keeps state as leg's last passing state, or forgets it when the
// checks didn't all pass.
func (p *passedChecks) record(leg, state string, passed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	passedFileMu.Lock()
	defer passedFileMu.Unlock()
	// Another Check may have recorded legs since this one loaded the file.
	p.legs = map[string]string{}
	if data, err := os.ReadFile(p.path); err == nil {
		json.Unmarshal(data, &p.legs)
	}
	if passed && state != "" {
		p.legs[leg] = state
	} else {
		delete(p.legs, leg)
	}
	if data, err := json.Marshal(p.legs); err == nil {
		change.WriteFile(p.path, data)
	}
}

// legState fingerprints a working tree: its commit and every uncommitted
// change, untracked files included. It's "" when git can't say.
func legState(ctx context.Context, dir string) string {
	head, err := gitx.Run(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	status, err := gitx.Run(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return ""
	}
	diff, err := gitx.Run(ctx, dir, "diff", "HEAD")
	if err != nil {
		return ""
	}
	h := sha256.New()
	for _, s := range []string{head, status, diff} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	// -z leaves names with spaces or non-ASCII unquoted, so they can be read.
	for line := range strings.SplitSeq(status, "\x00") {
		if len(line) > 3 && line[:2] == "??" {
			if f, err := os.Open(filepath.Join(dir, line[3:])); err == nil {
				io.Copy(h, f)
				f.Close()
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
