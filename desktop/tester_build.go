package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/testrun"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// TesterBuilds lists the packages with a build script in key's repos under test.
func (a *App) TesterBuilds(key string) ([]testrun.BuildTarget, error) {
	out := []testrun.BuildTarget{}
	// Builds run the user's toolchain, which the sandbox can't reach.
	if sandboxed() {
		return out, nil
	}
	st, err := a.testStore().Load()
	s := st.Session(key)
	if err != nil || s == nil {
		return out, err
	}
	for _, r := range s.Repos {
		out = append(out, testrun.FindBuilds(r.Name, r.Dir)...)
	}
	for _, t := range a.alsoBuilds(s.Repos) {
		if slices.ContainsFunc(out, func(o testrun.BuildTarget) bool { return testrun.SameRepo(o.Repo, t.Repo) && o.Dir == t.Dir }) {
			continue
		}
		// A missing clone keeps the target listed, so building it shows why it can't.
		if root, err := a.buildRoot(s.Repos, t.Repo); err == nil {
			t.Name, t.Deps = testrun.Package(filepath.Join(root, filepath.FromSlash(t.Dir)))
		}
		out = append(out, t)
	}
	return testrun.OrderBuilds(out), nil
}

// alsoBuilds are the packages the AlsoBuild settings add for repos under test.
func (a *App) alsoBuilds(repos []testrun.Repo) []testrun.BuildTarget {
	var out []testrun.BuildTarget
	for _, ab := range a.Settings().Tester.AlsoBuild {
		if !slices.ContainsFunc(repos, func(r testrun.Repo) bool { return testrun.SameRepo(r.Name, ab.When) }) {
			continue
		}
		parts := strings.SplitN(ab.Build, "/", 3)
		t := testrun.BuildTarget{Repo: parts[0] + "/" + parts[1]}
		if len(parts) == 3 {
			t.Dir = parts[2]
		}
		out = append(out, t)
	}
	return out
}

// buildRoot is the checkout repo builds in: its dir under test, or the clone
// of a repo an AlsoBuild setting adds.
func (a *App) buildRoot(repos []testrun.Repo, repo string) (string, error) {
	if i := slices.IndexFunc(repos, func(r testrun.Repo) bool { return testrun.SameRepo(r.Name, repo) }); i >= 0 {
		return repos[i].Dir, nil
	}
	if !slices.ContainsFunc(a.alsoBuilds(repos), func(t testrun.BuildTarget) bool { return testrun.SameRepo(t.Repo, repo) }) {
		return "", fmt.Errorf("%s isn't under test", repo)
	}
	r, err := workspace.Resolve(a.codeRoots(), repo)
	return r.Path, err
}

// BuildEvent is a line of a build's output, or, with Done set, how it ended.
type BuildEvent struct {
	Repo  string `json:"repo"`
	Dir   string `json:"dir"`
	Line  string `json:"line"`
	Done  bool   `json:"done"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// TesterBuild installs and builds the package at dir in repo, one of key's
// repos under test, emitting "tester-build" for each line of output and when
// it ends.
func (a *App) TesterBuild(key, repo, dir string) error {
	if err := needToolchain("Building", "npm run build"); err != nil {
		return err
	}
	// Held until the build is registered, so a finish switching the repos runs before or after it, never during.
	a.testMu.Lock()
	defer a.testMu.Unlock()
	_, s, err := a.session(key)
	if err != nil {
		return err
	}
	root, err := a.buildRoot(s.Repos, repo)
	if err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(dir))
	if rel, err := filepath.Rel(root, path); err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%s is outside %s", dir, repo)
	}
	id := repo + "\x00" + dir
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Minute)
	name, deps := testrun.Package(path)
	b := &runningBuild{cancel: cancel, name: name, done: make(chan struct{})}
	a.mu.Lock()
	if _, running := a.builds[id]; running {
		a.mu.Unlock()
		cancel()
		return errors.New("that build is already running")
	}
	waitFor := a.runningDeps(deps)
	inRepo := a.repoBuilds(repo, waitFor)
	a.builds[id] = b
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			delete(a.builds, id)
			a.mu.Unlock()
			cancel()
			close(b.done)
		}()
		onLine := func(line string) { a.emit("tester-build", BuildEvent{Repo: repo, Dir: dir, Line: line}) }
		err := waitBuilds(ctx, waitFor, onLine)
		if err == nil {
			err = waitDone(ctx, inRepo, onLine)
		}
		if err == nil {
			err = testrun.Build(ctx, path, "", onLine)
		}
		b.ok = err == nil
		ev := BuildEvent{Repo: repo, Dir: dir, Done: true, OK: b.ok}
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			ev.Error = "stopped"
		case err != nil:
			ev.Error = core.FirstLine(err.Error())
		}
		a.emit("tester-build", ev)
	}()
	return nil
}

// runningBuild is a tester build in progress; ok is set before done closes.
type runningBuild struct {
	cancel context.CancelFunc
	name   string
	done   chan struct{}
	ok     bool
}

// runningDeps are the running builds of the packages in deps, such as a
// component library an app bundles. Callers hold a.mu.
func (a *App) runningDeps(deps []string) []*runningBuild {
	var out []*runningBuild
	for _, b := range a.builds {
		if b.name != "" && slices.Contains(deps, b.name) {
			out = append(out, b)
		}
	}
	return out
}

// repoBuilds are the builds running in repo other than skip: one npm ci
// rewrites node_modules under another's install in the same checkout.
func (a *App) repoBuilds(repo string, skip []*runningBuild) []*runningBuild {
	var out []*runningBuild
	for id, b := range a.builds {
		if name, _, _ := strings.Cut(id, "\x00"); testrun.SameRepo(name, repo) && !slices.Contains(skip, b) {
			out = append(out, b)
		}
	}
	return out
}

// waitDone waits for builds to finish, whether or not they built.
func waitDone(ctx context.Context, builds []*runningBuild, onLine func(string)) error {
	for _, b := range builds {
		onLine("waiting for another build in this repo to finish")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.done:
		}
	}
	return nil
}

// waitBuilds waits for deps to finish, failing if any of them failed.
func waitBuilds(ctx context.Context, deps []*runningBuild, onLine func(string)) error {
	for _, d := range deps {
		onLine("waiting for " + d.name + " to build")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.done:
		}
		if !d.ok {
			return fmt.Errorf("%s failed to build", d.name)
		}
	}
	return nil
}

// stopBuilds stops every build running in repo, or in every repo with "",
// and waits for them to end, so none writes into the checkout after it
// switches branch.
func (a *App) stopBuilds(repo string) {
	var running []*runningBuild
	a.mu.Lock()
	for id, b := range a.builds {
		if name, _, _ := strings.Cut(id, "\x00"); repo == "" || testrun.SameRepo(name, repo) {
			running = append(running, b)
		}
	}
	a.mu.Unlock()
	for _, b := range running {
		b.cancel()
		<-b.done
	}
}

// TesterBuildStop stops the build of dir in repo, if it's running.
func (a *App) TesterBuildStop(repo, dir string) {
	a.mu.Lock()
	b := a.builds[repo+"\x00"+dir]
	a.mu.Unlock()
	if b != nil {
		b.cancel()
	}
}
