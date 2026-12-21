package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/testrun"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// Tester mode finds changes to test from Jira (tickets in the ready status)
// and GitHub (open PRs whose head branch is the ticket key), so a tester needs
// nothing a developer recorded locally.

type PlanRepo struct {
	Name string `json:"name"`
	// Branch is the change's branch in this repo.
	Branch  string  `json:"branch"`
	Cloned  bool    `json:"cloned"`
	Current string  `json:"current"`
	Dirty   int     `json:"dirty"`
	PR      *TestPR `json:"pr"`
	// Testing is another change under test that holds this repo; testing this
	// one switches it away from that change.
	Testing string `json:"testing"`
}

type TesterPlan struct {
	Ticket    JiraTicket `json:"ticket"`
	Repos     []PlanRepo `json:"repos"`
	CloneRoot string     `json:"cloneRoot"`
	Error     string     `json:"error"`
	// Checklist is what to try, from the ticket's acceptance criteria.
	Checklist []testrun.Check `json:"checklist"`
	// Last is the previous test of this ticket on this machine, and Changes
	// what was pushed to each of its repos since.
	Last    *testrun.Record `json:"last"`
	Changes []RepoChanges   `json:"changes"`
	// Share is the developer's link this plan came from, if any.
	Share *Share `json:"share"`
}

type RepoChanges struct {
	Repo    string           `json:"repo"`
	Commits []testrun.Commit `json:"commits"`
	Error   string           `json:"error"`
}

// TesterPlan gathers what testing key would touch: its ticket, and every repo
// with its branch, from open PRs and from clones that have it on origin.
func (a *App) TesterPlan(key string) (TesterPlan, error) {
	key = strings.TrimSpace(key)
	if r, ok := jira.Parse(key); ok {
		key = r.Key
	}
	key = strings.ToUpper(key)
	share, shared := a.shares()[key]
	if !jira.IsKey(key) && !shared {
		return TesterPlan{}, fmt.Errorf("%q isn't a Jira ticket key or link", key)
	}
	s := a.Settings()
	p := TesterPlan{Repos: []PlanRepo{}, CloneRoot: a.cloneRoot(), Checklist: []testrun.Check{}, Changes: []RepoChanges{}}
	if shared {
		p.Share = &share
	}
	st, _ := a.testStore().Load()
	p.Last = st.Last(key)
	ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
	defer cancel()
	var prs []TestPR
	var prErr error
	var local []core.BranchRepo
	var wg sync.WaitGroup
	// A share without a ticket is keyed by its change name, which can be an
	// ordinary word in unrelated PRs and branches: its own repos are the plan.
	if jira.IsKey(key) || !shared {
		wg.Go(func() {
			all, err := a.openPRs(ctx)
			prs, prErr = prsFor(all, key), err
		})
		wg.Go(func() { local = core.FindBranch(ctx, workspace.List(a.codeRoots()), key) })
	}
	var merged []TestPR
	if jira.IsKey(key) {
		wg.Go(func() { merged = a.mergedPRs(ctx, key) })
	}
	switch {
	case shared && share.Ticket != "":
		wg.Go(func() { p.Ticket, _ = a.JiraLookup(share.Ticket) })
	case s.Jira.Site != "" && jira.IsKey(key):
		wg.Go(func() {
			p.Ticket, _ = a.JiraLookup(jira.Ref{Site: s.Jira.Site, Key: key}.URL())
		})
	}
	if p.Last != nil {
		p.Changes = make([]RepoChanges, len(p.Last.Repos))
		for i, t := range p.Last.Repos {
			wg.Go(func() {
				c := RepoChanges{Repo: t.Name, Commits: []testrun.Commit{}}
				if repo, err := workspace.Resolve(a.codeRoots(), t.Name); err != nil {
					c.Error = "not cloned on this machine"
				} else if commits, err := testrun.Since(ctx, repo.Path, t.Branch, t.SHA); err != nil {
					c.Error = core.FirstLine(err.Error())
				} else {
					c.Commits = commits
				}
				p.Changes[i] = c
			})
		}
	}
	wg.Wait()
	p.Checklist = checklist(p.Ticket.Description)
	if p.Ticket.Key == "" {
		p.Ticket = JiraTicket{Key: key, Error: "Add your Jira site in Settings to see the ticket."}
	}
	if shared && p.Ticket.Summary == "" {
		p.Ticket.Summary = share.Title
		if p.Ticket.URL == "" {
			p.Ticket.URL = share.Ticket
		}
	}
	if prErr != nil {
		p.Error = "Couldn't search all of GitHub, so a PR may be missing: " + core.FirstLine(prErr.Error())
	}
	byName := map[string]*PlanRepo{}
	add := func(name string) *PlanRepo {
		if r := byName[strings.ToLower(name)]; r != nil {
			return r
		}
		r := &PlanRepo{Name: name}
		byName[strings.ToLower(name)] = r
		return r
	}
	for _, pr := range prs {
		if r := add(pr.Repo); r.PR == nil {
			r.PR, r.Branch = &pr, pr.Branch
		}
	}
	live := make([]bool, len(local))
	for i, b := range local {
		if !b.Remote {
			continue
		}
		if r := byName[strings.ToLower(b.Repo.Name)]; r != nil && r.Branch != "" {
			live[i] = true
			continue
		}
		wg.Go(func() { live[i] = b.Ahead > 0 && onOrigin(ctx, b.Repo.Path, key) })
	}
	wg.Wait()
	for i, b := range local {
		if live[i] {
			if r := add(b.Repo.Name); r.Branch == "" {
				r.Branch = key
			}
		}
	}
	// A repo whose part already merged has no open PR or live branch: it's
	// tested on the branch the newest merged PR naming key went into.
	for _, pr := range merged {
		if byName[strings.ToLower(pr.Repo)] == nil {
			r := add(pr.Repo)
			r.PR, r.Branch = &pr, pr.Branch
		}
	}
	// A shared change names its repos and branches outright, so they win
	// over what searching found. A part already merged is tested on its base:
	// its branch is usually deleted, and if not, lacks what merged since.
	sharedMerged := make([]*gh.PR, len(share.Repos))
	for i, sr := range share.Repos {
		if sr.PR > 0 {
			wg.Go(func() {
				pr, err := gh.View(ctx, "", fmt.Sprintf("https://github.com/%s/pull/%d", sr.Name, sr.PR))
				if err == nil && pr != nil && pr.State == "MERGED" && pr.BaseRefName != "" {
					sharedMerged[i] = pr
				}
			})
		}
	}
	wg.Wait()
	for i, sr := range share.Repos {
		r := add(sr.Name)
		r.Branch = sr.Branch
		if pr := sharedMerged[i]; pr != nil {
			r.Branch = pr.BaseRefName
			r.PR = &TestPR{Repo: sr.Name, Branch: pr.BaseRefName, Number: sr.PR, URL: pr.URL, Merged: true}
		} else if r.PR == nil && sr.PR > 0 {
			r.PR = &TestPR{Repo: sr.Name, Branch: sr.Branch, Number: sr.PR, URL: sr.URL}
		}
	}
	for _, r := range byName {
		if o := holder(st, key, r.Name); o != nil {
			r.Testing = o.Key
		}
		if repo, err := workspace.Resolve(a.codeRoots(), r.Name); err == nil {
			r.Cloned = true
			r.Current = gitx.CurrentBranch(ctx, repo.Path)
			r.Dirty, _ = gitx.Dirty(ctx, repo.Path)
		}
		p.Repos = append(p.Repos, *r)
	}
	slices.SortFunc(p.Repos, func(x, y PlanRepo) int { return strings.Compare(x.Name, y.Name) })
	return p, nil
}

// mergedPRs is the newest merged PR per repo whose title names key, with
// Branch set to the branch it merged into.
func (a *App) mergedPRs(ctx context.Context, key string) []TestPR {
	owners := a.owners()
	// With no owner the search would span all of GitHub.
	if len(owners) == 0 {
		return nil
	}
	args := []string{key, "--merged", "--sort=updated"}
	for _, o := range owners {
		args = append(args, "--owner="+o)
	}
	found, err := gh.Search(ctx, args...)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var picked []gh.SearchPR
	for _, p := range found {
		repo := strings.ToLower(p.Repository.NameWithOwner)
		if !seen[repo] && mentions(p.Title, key) {
			seen[repo] = true
			picked = append(picked, p)
		}
	}
	out := make([]TestPR, len(picked))
	var wg sync.WaitGroup
	for i, p := range picked {
		wg.Go(func() {
			if pr, err := gh.View(ctx, "", p.URL); err == nil && pr != nil && pr.BaseRefName != "" {
				out[i] = TestPR{Repo: p.Repository.NameWithOwner, Branch: pr.BaseRefName, Number: p.Number, URL: p.URL, Author: p.Author.Login, Merged: true}
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(out, func(p TestPR) bool { return p.Branch == "" })
}

// onOrigin reports whether origin still has branch. Fetches don't prune, so a
// branch deleted when its PR merged lingers in refs/remotes/origin. It reports
// true when origin can't be reached.
func onOrigin(ctx context.Context, dir, branch string) bool {
	out, err := gitx.Run(ctx, dir, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	return err != nil || out != ""
}

func (a *App) cloneRoot() string {
	roots := a.codeRoots()
	if !a.Settings().Tester.CloneMissing || len(roots) == 0 {
		return ""
	}
	return roots[0]
}

// taken is a repo a start released from the session that held it.
type taken struct {
	from *testrun.Session
	repo testrun.Repo
}

// saveTaking saves st with each released repo that hasn't switched yet back in
// its old session, so a crash midway still restores it from there.
func (a *App) saveTaking(st testrun.State, released map[string]taken, switched map[string]bool) error {
	held := map[*testrun.Session]int{}
	for name, tk := range released {
		if switched[name] {
			continue
		}
		if _, ok := held[tk.from]; !ok {
			held[tk.from] = len(tk.from.Repos)
		}
		tk.from.Repos = append(tk.from.Repos, tk.repo)
	}
	defer func() {
		for s, n := range held {
			s.Repos = s.Repos[:n]
		}
	}()
	return a.testStore().Save(st)
}

func (a *App) testStore() testrun.Store {
	return testrun.Store{Path: filepath.Join(a.store.Home, "tester.json")}
}

// holder is the change other than key under test that holds repo, or nil.
func holder(st testrun.State, key, repo string) *testrun.Session {
	for _, s := range st.Sessions {
		if s.Key != key && slices.ContainsFunc(s.Repos, func(r testrun.Repo) bool { return testrun.SameRepo(r.Name, repo) }) {
			return s
		}
	}
	return nil
}

// sessionRepo is the repo named name in s, if s holds it.
func sessionRepo(s *testrun.Session, name string) *testrun.Repo {
	if s == nil {
		return nil
	}
	if i := slices.IndexFunc(s.Repos, func(r testrun.Repo) bool { return testrun.SameRepo(r.Name, name) }); i >= 0 {
		return &s.Repos[i]
	}
	return nil
}

// takeOver gives r, just switched, the branch and work had recorded to go
// back to; r's own stash, what the earlier test left, stays aside as Left.
func takeOver(r, had testrun.Repo) testrun.Repo {
	r.Left = cmp.Or(r.Stash, had.Left)
	r.From, r.Stash, r.Earlier = had.From, had.Stash, had.Earlier
	return r
}

// session loads the state and the change keyed key under test in it.
func (a *App) session(key string) (testrun.State, *testrun.Session, error) {
	st, err := a.testStore().Load()
	if err != nil {
		return st, nil, err
	}
	s := st.Session(key)
	if s == nil {
		return st, nil, fmt.Errorf("%s isn't being tested", key)
	}
	return st, s, nil
}

// TesterState is the changes under test and what was tested before.
func (a *App) TesterState() (testrun.State, error) {
	st, err := a.testStore().Load()
	// The sandbox can't read the change records until a folder holding them is granted.
	if errors.Is(err, fs.ErrPermission) && sandboxed() {
		err = nil
	}
	if st.Sessions == nil {
		st.Sessions = []*testrun.Session{}
	}
	if st.History == nil {
		st.History = []testrun.Record{}
	}
	return st, err
}

type TestStartRequest struct {
	Key      string          `json:"key"`
	Title    string          `json:"title"`
	URL      string          `json:"url"`
	Repos    []StartRepo     `json:"repos"`
	SetAside bool            `json:"setAside"`
	Checks   []testrun.Check `json:"checks"`
}

type StartRepo struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
}

// TesterStart switches every repo in req to the change's branch, emitting
// "tester-step" as each repo progresses. A repo another change under test
// holds is taken from it, along with any work it set aside.
func (a *App) TesterStart(req TestStartRequest) ([]testrun.Step, error) {
	a.testBusy.Add(1)
	defer a.testBusy.Add(-1)
	a.testMu.Lock()
	defer a.testMu.Unlock()
	st, err := a.testStore().Load()
	if err != nil {
		return nil, err
	}
	if len(req.Repos) == 0 {
		return nil, errors.New("no repos have this change's branch")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	released := map[string]taken{}
	var refused []testrun.Step
	var targets []testrun.Target
	prev := st.Session(req.Key)
	for _, sr := range req.Repos {
		t := testrun.Target{Name: sr.Name, Branch: sr.Branch}
		if r, err := workspace.Resolve(a.codeRoots(), sr.Name); err == nil {
			t.Dir = r.Path
		}
		o := holder(st, req.Key, sr.Name)
		stop := sr.Name
		// Builds are keyed by the name the session used, which may be spelled differently,
		// and its stash belongs to the clone it recorded.
		if had := sessionRepo(cmp.Or(o, prev), sr.Name); had != nil {
			stop, t.Dir = had.Name, cmp.Or(had.Dir, t.Dir)
		}
		a.stopBuilds(stop)
		if o != nil {
			r, err := testrun.Release(ctx, o, sr.Name)
			if err != nil {
				step := testrun.Step{Repo: sr.Name, Done: true, Message: "couldn't take it from " + o.Key + ": " + core.FirstLine(err.Error())}
				a.emit("tester-step", step)
				refused = append(refused, step)
				continue
			}
			released[sr.Name] = taken{o, r}
		}
		targets = append(targets, t)
	}
	// A first start saves each repo as it switches, so a crash midway still offers Back to main.
	var early *testrun.Session
	switched := map[string]bool{}
	onRepo := func(r testrun.Repo) {
		if prev != nil {
			return
		}
		if tk, ok := released[r.Name]; ok {
			r = takeOver(r, tk.repo)
		}
		if early == nil {
			early = &testrun.Session{Key: req.Key, Title: req.Title, URL: req.URL, Started: time.Now().UTC()}
			st.Sessions = append(st.Sessions, early)
		}
		early.Repos = append(early.Repos, r)
		switched[r.Name] = true
		a.saveTaking(st, released, switched)
	}
	s, steps := testrun.Begin(ctx, req.Key, req.Title, req.URL, targets, testrun.Options{
		SetAside: req.SetAside, CloneRoot: a.cloneRoot(),
		OnStep: func(s testrun.Step) { a.emit("tester-step", s) },
		OnRepo: onRepo,
	})
	for i, step := range steps {
		tk, ok := released[step.Repo]
		if !ok {
			continue
		}
		j := slices.IndexFunc(s.Repos, func(r testrun.Repo) bool { return r.Name == step.Repo })
		if !step.OK || j < 0 {
			tk.from.Repos = append(tk.from.Repos, tk.repo)
			testrun.LinkGo(ctx, tk.from)
			continue
		}
		steps[i].Message += " · taken from " + tk.from.Key
		left := s.Repos[j].Stash
		s.Repos[j] = takeOver(s.Repos[j], tk.repo)
		if left != "" && tk.repo.Left != "" {
			steps[i].Message += " · older changes left by testing are still in git stash"
		}
		a.emit("tester-step", steps[i])
	}
	if prev != nil {
		// Beginning a repo this test already holds finds it switched: what it goes back to is still what the first start recorded.
		for i := range s.Repos {
			k := slices.IndexFunc(prev.Repos, func(r testrun.Repo) bool { return testrun.SameRepo(r.Name, s.Repos[i].Name) })
			if k < 0 {
				continue
			}
			p := prev.Repos[k]
			s.Repos[i] = takeOver(s.Repos[i], p)
			s.Repos[i].Workspaces, s.Repos[i].GoClean = p.Workspaces, p.GoClean
		}
	}
	if len(s.Repos) > 0 {
		s.Checks = req.Checks
		if prev != nil {
			s.Started, s.Checks, s.Verdict, s.Done = prev.Started, prev.Checks, prev.Verdict, prev.Done
			for _, r := range prev.Repos {
				if !slices.ContainsFunc(s.Repos, func(x testrun.Repo) bool { return testrun.SameRepo(x.Name, r.Name) }) {
					s.Repos = append(s.Repos, r)
				}
			}
		}
		for name, note := range testrun.LinkGo(ctx, s) {
			for i := range steps {
				if steps[i].Repo == name && steps[i].OK {
					steps[i].Message += " · " + note
					a.emit("tester-step", steps[i])
				}
			}
		}
		st.Sessions = append(slices.DeleteFunc(st.Sessions, func(x *testrun.Session) bool { return x.Key == req.Key }), s)
	}
	steps = append(steps, refused...)
	if len(s.Repos) > 0 || len(released) > 0 {
		if err := a.testStore().Save(st); err != nil {
			return steps, err
		}
	}
	return steps, nil
}

// TesterChecks saves the checklist of the change keyed key under test.
func (a *App) TesterChecks(key string, checks []testrun.Check) error {
	a.testMu.Lock()
	defer a.testMu.Unlock()
	st, s, err := a.session(key)
	if err != nil {
		return err
	}
	s.Checks = checks
	return a.testStore().Save(st)
}

// TesterForget drops a repo whose folder is gone from key's test.
func (a *App) TesterForget(key, repo string) error {
	a.testMu.Lock()
	defer a.testMu.Unlock()
	st, s, err := a.session(key)
	if err != nil {
		return err
	}
	if err := testrun.Forget(s, repo); err != nil {
		return err
	}
	return a.testStore().Save(st)
}

// TesterStatus fetches key's repos under test and compares them with origin.
func (a *App) TesterStatus(key string) ([]testrun.RepoStatus, error) {
	st, err := a.testStore().Load()
	s := st.Session(key)
	if err != nil || s == nil {
		return []testrun.RepoStatus{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
	defer cancel()
	return testrun.Status(ctx, s), nil
}

// TesterPull brings key's repos under test up to origin's latest.
func (a *App) TesterPull(key string) ([]testrun.Step, error) {
	a.testMu.Lock()
	defer a.testMu.Unlock()
	_, s, err := a.session(key)
	if err != nil {
		return nil, err
	}
	for _, r := range s.Repos {
		a.stopBuilds(r.Name)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return testrun.Pull(ctx, s), nil
}
