package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// The demo is a set of sample repos, with bare remotes standing in for GitHub,
// in the app's own folder, so Tandem can be tried without a GitHub account.

var demoUser = gh.User{ID: 1, Login: "you", Name: "Demo User", Email: "demo@example.com"}

const demoChange = "DEMO-12"

// demoDir holds the demo: code/ with the clones and their .tandem changes,
// and remotes/ with the bare repos and github.json. It is on while github.json exists.
func demoDir() (string, error) {
	dir, err := gitConfigDir()
	return filepath.Join(dir, "demo"), err
}

func demoOn() (string, bool) {
	dir, err := demoDir()
	if err != nil {
		return "", false
	}
	_, err = os.Stat(filepath.Join(dir, "remotes", "github.json"))
	return dir, err == nil
}

// Demo reports whether the app is showing the sample data.
func (a *App) Demo() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.demo
}

// StartDemo builds the sample repos, a change with two open PRs and a few
// review requests, then switches the app over to them.
func (a *App) StartDemo() error {
	dir, err := demoDir()
	if err != nil {
		return err
	}
	a.mu.Lock()
	training := len(a.trains) > 0
	a.mu.Unlock()
	if training {
		return errors.New("a merge train is running: let it finish or stop it, then start the demo")
	}
	if _, on := demoOn(); on && a.enterDemo(dir) == nil {
		return nil
	}
	// Clears what a demo that was cut off or can't be read left behind.
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := buildDemo(a.ctx, dir); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("build the demo: %w", err)
	}
	return a.enterDemo(dir)
}

// StopDemo deletes the sample data and goes back to the user's own repos.
func (a *App) StopDemo() error {
	dir, err := demoDir()
	if err != nil {
		return err
	}
	a.mu.Lock()
	for _, stop := range a.trains {
		stop()
	}
	a.mu.Unlock()
	gh.UseDemo("", gh.User{})
	a.switchTo(change.Store{Home: changeHome(a.Settings().Roots)}, workspace.Roots(), false)
	return os.RemoveAll(dir)
}

func (a *App) enterDemo(dir string) error {
	if err := gh.UseDemo(filepath.Join(dir, "remotes"), demoUser); err != nil {
		return err
	}
	code := filepath.Join(dir, "code")
	a.switchTo(change.Store{Home: filepath.Join(code, ".tandem")}, []string{code}, true)
	return nil
}

func (a *App) switchTo(store change.Store, roots []string, demo bool) {
	a.mu.Lock()
	a.store, a.roots, a.demo = store, roots, demo
	a.views = map[string]core.ChangeView{}
	a.remoteAt = map[string]time.Time{}
	a.account, a.inbox, a.reviewBase = nil, nil, nil
	a.inboxAt = time.Time{}
	a.mu.Unlock()
	a.loadCached()
}

type demoFile struct{ path, text string }

var demoRepos = []struct {
	name  string
	files []demoFile
}{
	{"acme/ui", []demoFile{
		{"package.json", `{ "name": "@acme/ui", "version": "1.4.0" }` + "\n"},
		{"src/theme.js", "export const light = { background: '#ffffff', text: '#1d1d1b' }\n"},
		{"src/button.js", "import { light } from './theme.js'\n\nexport const button = (label) => ({ label, colors: light })\n"},
	}},
	{"acme/web", []demoFile{
		{"package.json", `{ "name": "@acme/web", "version": "0.9.0", "dependencies": { "@acme/ui": "^1.4.0" } }` + "\n"},
		{"src/app.js", "import { button } from '@acme/ui'\n\nexport const save = button('Save')\n"},
	}},
	{"acme/api", []demoFile{
		{"go.mod", "module github.com/acme/api\n\ngo 1.22\n"},
		{"main.go", "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"acme api\") }\n"},
	}},
}

var demoEdits = map[string]struct {
	msg   string
	files []demoFile
}{
	"acme/ui": {"Add a dark palette", []demoFile{
		{"src/theme.js", "export const light = { background: '#ffffff', text: '#1d1d1b' }\nexport const dark = { background: '#16171c', text: '#eceae4' }\n"},
	}},
	"acme/web": {"Follow the system's dark mode", []demoFile{
		{"src/app.js", "import { button, dark, light } from '@acme/ui'\n\nconst prefersDark = matchMedia('(prefers-color-scheme: dark)').matches\nexport const save = button('Save', prefersDark ? dark : light)\n"},
	}},
}

const demoBody = "## Why\n\nPeople working late asked for a dark theme.\n\n## What changed\n\n- **ui**: a dark palette next to the light one\n- **web**: follows the system's appearance\n"

func buildDemo(ctx context.Context, dir string) error {
	code, remotes := filepath.Join(dir, "code"), filepath.Join(dir, "remotes")
	git := func(dir string, args ...string) error {
		_, err := gitx.Run(ctx, dir, args...)
		return err
	}
	commit := func(dir, msg string, files []demoFile) error {
		for _, f := range files {
			p := filepath.Join(dir, f.path)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(p, []byte(f.text), 0o644); err != nil {
				return err
			}
		}
		if err := git(dir, "add", "-A"); err != nil {
			return err
		}
		return git(dir, "commit", "--quiet", "-m", msg)
	}
	var repos []workspace.Repo
	for _, r := range demoRepos {
		bare, work := filepath.Join(remotes, r.name+".git"), filepath.Join(code, r.name)
		for _, d := range []string{bare, work} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		steps := [][]string{{"init", "--quiet", "--bare", "-b", "main", bare}, {"init", "--quiet", "-b", "main", work}}
		for _, s := range steps {
			if err := git(dir, s...); err != nil {
				return err
			}
		}
		// The user's own signing and hooks could stop the sample commits.
		for _, kv := range [][2]string{{"user.name", demoUser.Name}, {"user.email", demoUser.Email}, {"commit.gpgsign", "false"}, {"core.hooksPath", os.DevNull}} {
			if err := git(work, "config", kv[0], kv[1]); err != nil {
				return err
			}
		}
		if err := commit(work, "Initial commit", r.files); err != nil {
			return err
		}
		for _, s := range [][]string{{"remote", "add", "origin", bare}, {"push", "--quiet", "-u", "origin", "main"}, {"remote", "set-head", "origin", "main"}} {
			if err := git(work, s...); err != nil {
				return err
			}
		}
		if _, ok := demoEdits[r.name]; ok {
			repos = append(repos, workspace.Repo{Name: r.name, Path: work})
		}
	}
	store := change.Store{Home: filepath.Join(code, ".tandem")}
	if _, _, err := core.Start(ctx, store, demoChange, "Add a dark theme", repos, core.StartOptions{}); err != nil {
		return err
	}
	for _, r := range repos {
		e := demoEdits[r.Name]
		if err := commit(r.Path, e.msg, e.files); err != nil {
			return err
		}
		if err := git(r.Path, "push", "--quiet", "-u", "origin", demoChange); err != nil {
			return err
		}
	}
	at := time.Now()
	return gh.SeedDemo(ctx, remotes, demoUser, []gh.DemoSeed{
		{Repo: "acme/ui", Branch: demoChange, Title: demoChange + ": Add a dark theme", Body: demoBody, Age: 3 * time.Hour},
		{Repo: "acme/web", Branch: demoChange, Title: demoChange + ": Add a dark theme", Body: demoBody, Age: 2 * time.Hour, FailingTest: true,
			Threads: []gh.Thread{{ID: "demo-thread-1", Path: "src/app.js", Line: 3, CanReply: true, CanResolve: true,
				Comments: []gh.Comment{{Author: "maya-chen", Body: "Should this also update when the system appearance changes while the page is open?",
					At: at.Add(-90 * time.Minute), DiffHunk: "@@ -1,3 +1,4 @@\n-import { button } from '@acme/ui'\n+import { button, dark, light } from '@acme/ui'\n+\n+const prefersDark = matchMedia('(prefers-color-scheme: dark)').matches"}}}}},
		{Repo: "acme/billing", Branch: "retry-webhooks", Title: "Retry failed webhooks with backoff", Author: "maya-chen", Age: 26 * time.Hour, ReviewRequested: true},
		{Repo: "acme/docs", Branch: "theme-tokens", Title: "Document the theme tokens", Author: "jordan-lee", Age: 5 * time.Hour, ReviewRequested: true},
	})
}
