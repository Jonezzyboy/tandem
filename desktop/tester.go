package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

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

const queueTTL = time.Minute

type TestPR struct {
	Repo    string `json:"repo"`
	Branch  string `json:"branch"`
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Draft   bool   `json:"draft"`
	Author  string `json:"author"`
	Updated string `json:"updated"`
	Pass    int    `json:"pass"`
	Fail    int    `json:"fail"`
	Pending int    `json:"pending"`
	// Merged means the branch's work is now on Branch, the PR's base.
	Merged bool `json:"merged"`
}

type QueueItem struct {
	Key      string `json:"key"`
	URL      string `json:"url"`
	Summary  string `json:"summary"`
	Status   string `json:"status"`
	Type     string `json:"type"`
	Priority string `json:"priority"`
	Assignee string `json:"assignee"`
	Updated  string `json:"updated"`
	// StatusSince is when the ticket moved into Status, or empty when Jira
	// didn't say.
	StatusSince string   `json:"statusSince"`
	PRs         []TestPR `json:"prs"`
	// PRsLoaded is false until GitHub has been searched for the ticket's PRs.
	PRsLoaded bool `json:"prsLoaded"`
}

type TesterQueue struct {
	Items    []QueueItem `json:"items"`
	Statuses []string    `json:"statuses"`
	// Setup names what's missing before the queue can be read; Error is any
	// other failure.
	Setup string `json:"setup"`
	Error string `json:"error"`
	// At is when Jira was read; Loading is true while PRs are still being found.
	At      string `json:"at"`
	Loading bool   `json:"loading"`
	PRError string `json:"prError"`
}

func (a *App) jiraClient() jira.Client {
	s := a.Settings().Jira
	return jira.Client{Site: s.Site, Email: s.Email, Token: jiraToken(s.Email)}
}

// owners are the GitHub owners cloned under the roots: PRs are looked for in
// them only, so same-named branches elsewhere on GitHub don't show up.
func (a *App) owners() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range workspace.List(a.codeRoots()) {
		owner, _, _ := strings.Cut(r.Name, "/")
		if o := strings.ToLower(owner); !seen[o] {
			seen[o] = true
			out = append(out, owner)
		}
	}
	return out
}

const openPRsTTL = time.Minute

// openPRs lists the open PRs in every owner, one query per owner (a query
// naming an owner GitHub doesn't know finds nothing at all), cached for a
// minute. When some owners fail it returns what it found with their error,
// uncached, so a flaky read isn't served as complete for the next minute.
func (a *App) openPRs(ctx context.Context) ([]gh.OpenPR, error) {
	a.mu.Lock()
	if a.prs != nil && time.Since(a.prsAt) < openPRsTTL {
		prs := a.prs
		a.mu.Unlock()
		return prs, nil
	}
	a.mu.Unlock()
	owners := a.owners()
	found := make([][]gh.OpenPR, len(owners))
	errs := make([]error, len(owners))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, o := range owners {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			found[i], errs[i] = gh.OpenPRs(ctx, o)
		})
	}
	wg.Wait()
	var all []gh.OpenPR
	for i := range owners {
		all = append(all, found[i]...)
	}
	if err := errors.Join(errs...); err != nil {
		return all, err
	}
	a.mu.Lock()
	a.prs, a.prsAt = all, time.Now()
	a.mu.Unlock()
	return all, nil
}

// mentions reports whether s names key on its own: DEV-12 in "DEV-12",
// "DEV-12-fix-prices" or "feature/DEV-12", not in "DEV-120".
func mentions(s, key string) bool {
	s, key = strings.ToUpper(s), strings.ToUpper(key)
	for i := 0; ; {
		j := strings.Index(s[i:], key)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(key)
		before := start == 0 || !isWordByte(s[start-1])
		after := end == len(s) || !(s[end] >= '0' && s[end] <= '9')
		if before && after {
			return true
		}
		i = start + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
}

// prsFor picks key's PRs out of all: those whose branch or title names it,
// each repo's best match first.
func prsFor(all []gh.OpenPR, key string) []TestPR {
	out := []TestPR{}
	for _, p := range all {
		if !mentions(p.Branch, key) && !mentions(p.Title, key) {
			continue
		}
		t := TestPR{Repo: p.Repo, Branch: p.Branch, Number: p.Number, URL: p.URL, Draft: p.Draft, Author: p.Author, Updated: p.Updated.Format(time.RFC3339)}
		switch p.CI {
		case "SUCCESS":
			t.Pass = 1
		case "FAILURE", "ERROR":
			t.Fail = 1
		case "PENDING", "EXPECTED":
			t.Pending = 1
		}
		out = append(out, t)
	}
	rank := func(p TestPR) int {
		switch {
		case strings.EqualFold(p.Branch, key):
			return 0
		case mentions(p.Branch, key):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(x, y TestPR) int {
		return cmp.Or(strings.Compare(x.Repo, y.Repo), cmp.Compare(rank(x), rank(y)))
	})
	return out
}

// TesterQueue lists tickets in the statuses to test. Jira answers quickly, so
// it returns those at once and finds their PRs in the background, emitting
// "tester-queue" as each ticket's arrive. It is cached for a minute unless
// force is set.
func (a *App) TesterQueue(force bool) TesterQueue {
	a.mu.Lock()
	if !force && a.queue != nil && (a.queue.Loading || time.Since(a.queueAt) < queueTTL) {
		q := cloneQueue(*a.queue)
		a.mu.Unlock()
		return q
	}
	a.queueGen++
	gen := a.queueGen
	a.mu.Unlock()
	q := a.readTickets()
	q.Loading = len(q.Items) > 0
	a.mu.Lock()
	if gen == a.queueGen {
		a.queue, a.queueAt = &q, time.Now()
	}
	a.mu.Unlock()
	if q.Loading {
		go a.fillPRs(gen)
	}
	return cloneQueue(q)
}

func cloneQueue(q TesterQueue) TesterQueue {
	q.Items = slices.Clone(q.Items)
	return q
}

func (a *App) readTickets() TesterQueue {
	s := a.Settings()
	q := TesterQueue{Items: []QueueItem{}, Statuses: s.Tester.Statuses, At: time.Now().Format(time.RFC3339)}
	switch {
	case s.Jira.Site == "":
		q.Setup = "Add your Jira site in Settings to see tickets ready to test."
		return q
	case s.Jira.Email == "" || jiraToken(s.Jira.Email) == "":
		q.Setup = "Connect Jira in Settings to see tickets ready to test."
		return q
	case len(s.Tester.Statuses) == 0:
		q.Setup = "Choose which Jira statuses mean a ticket is ready to test, in Settings."
		return q
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	issues, err := a.jiraClient().Search(ctx, s.Jira.Site, jira.StatusJQL(s.Tester.Statuses))
	if err != nil {
		q.Error = err.Error()
		return q
	}
	for _, is := range issues {
		it := QueueItem{Key: is.Key, URL: jira.Ref{Site: s.Jira.Site, Key: is.Key}.URL(), Summary: is.Summary, Status: is.Status,
			Type: is.Type, Priority: is.Priority, Assignee: is.Assignee, PRs: []TestPR{}}
		if !is.Updated.IsZero() {
			it.Updated = is.Updated.Format(time.RFC3339)
		}
		if !is.StatusSince.IsZero() {
			it.StatusSince = is.StatusSince.Format(time.RFC3339)
		}
		q.Items = append(q.Items, it)
	}
	return q
}

// fillPRs matches each ticket to its PRs and folds them into the cached
// queue gen, unless a newer read has replaced it.
func (a *App) fillPRs(gen int) {
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	all, err := a.openPRs(ctx)
	a.updateQueue(gen, func(q *TesterQueue) {
		q.Loading = false
		if err != nil {
			q.PRError = "Couldn't read all PRs from GitHub: " + core.FirstLine(err.Error())
		}
		for i := range q.Items {
			q.Items[i].PRs, q.Items[i].PRsLoaded = prsFor(all, q.Items[i].Key), true
		}
	})
}

func (a *App) updateQueue(gen int, fn func(*TesterQueue)) {
	a.mu.Lock()
	if gen != a.queueGen || a.queue == nil {
		a.mu.Unlock()
		return
	}
	q := cloneQueue(*a.queue)
	fn(&q)
	a.queue = &q
	out := cloneQueue(q)
	a.mu.Unlock()
	a.emit("tester-queue", out)
}

// JiraStatuses lists the statuses on the Jira site, for choosing which to test.
func (a *App) JiraStatuses() ([]string, error) {
	site := a.Settings().Jira.Site
	if site == "" {
		return []string{}, errors.New("add your Jira site first")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	return a.jiraClient().Statuses(ctx, site)
}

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
	type taken struct {
		from *testrun.Session
		repo testrun.Repo
	}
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
		a.testStore().Save(st)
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

// VerdictOption is one of the ticket's transitions offered as a test result.
type VerdictOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	To      string `json:"to"`
	Outcome string `json:"outcome"`
}

// failWords mark a transition that sends a ticket back, whatever its target's
// category says.
var failWords = []string{"fail", "reject", "require change", "reopen", "back to"}

func outcomeOf(t jira.Transition) string {
	text := strings.ToLower(t.Name + " " + t.To)
	for _, w := range failWords {
		if strings.Contains(text, w) {
			return "failed"
		}
	}
	if t.ToCategory == "done" {
		return "passed"
	}
	return "moved"
}

func (a *App) ticketRef(key, url string) (jira.Ref, error) {
	if r, ok := jira.Parse(url); ok {
		return r, nil
	}
	if site := a.Settings().Jira.Site; site != "" {
		return jira.Ref{Site: site, Key: key}, nil
	}
	return jira.Ref{}, errors.New("add your Jira site in Settings to record results")
}

// TesterVerdicts lists the moves key's workflow allows from its status now,
// passes first, as the results a tester can record.
func (a *App) TesterVerdicts(key string) ([]VerdictOption, error) {
	ref, err := a.ticketRef(key, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	ts, err := a.jiraClient().Transitions(ctx, ref)
	if err != nil {
		return nil, err
	}
	out := make([]VerdictOption, len(ts))
	for i, t := range ts {
		out[i] = VerdictOption{ID: t.ID, Name: t.Name, To: t.To, Outcome: outcomeOf(t)}
	}
	rank := map[string]int{"passed": 0, "failed": 1, "moved": 2}
	slices.SortStableFunc(out, func(x, y VerdictOption) int { return rank[x.Outcome] - rank[y.Outcome] })
	return out, nil
}

// Attachment is a file to add to the ticket, its content base64-encoded.
type Attachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// VerdictRequest is a test result: the transition to make, a note, whether to
// add the checklist to the comment, and files such as screenshots.
type VerdictRequest struct {
	Key        string       `json:"key"`
	ID         string       `json:"id"`
	Note       string       `json:"note"`
	WithChecks bool         `json:"withChecks"`
	Files      []Attachment `json:"files"`
}

// verdictComment is the comment a verdict adds: the note and the checklist,
// or "" when there's neither.
func verdictComment(note string, checks []testrun.Check) string {
	var parts []string
	if n := strings.TrimSpace(note); n != "" {
		parts = append(parts, n)
	}
	if len(checks) > 0 {
		lines := []string{"Checked:"}
		group := ""
		for _, c := range checks {
			if c.Group != group {
				group = c.Group
				lines = append(lines, "", group+":")
			}
			mark := "[ ]"
			if c.Done {
				mark = "[x]"
			}
			lines = append(lines, mark+" "+c.Text)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// VerdictResult is what recording a verdict did. Problems are the parts that
// failed after the ticket moved, such as an attachment Jira refused.
type VerdictResult struct {
	Message  string   `json:"message"`
	Problems []string `json:"problems"`
}

// TesterVerdict moves the ticket under test along the chosen transition,
// comments, attaches the files, and records the verdict for the history.
func (a *App) TesterVerdict(req VerdictRequest) (VerdictResult, error) {
	a.testBusy.Add(1)
	defer a.testBusy.Add(-1)
	id, note := req.ID, req.Note
	a.testMu.Lock()
	locked := true
	defer func() {
		if locked {
			a.testMu.Unlock()
		}
	}()
	st, s, err := a.session(req.Key)
	if err != nil {
		return VerdictResult{}, err
	}
	ref, err := a.ticketRef(s.Key, s.URL)
	if err != nil {
		return VerdictResult{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	c := a.jiraClient()
	ts, err := c.Transitions(ctx, ref)
	if err != nil {
		return VerdictResult{}, err
	}
	i := slices.IndexFunc(ts, func(t jira.Transition) bool { return t.ID == id })
	if i < 0 {
		return VerdictResult{}, fmt.Errorf("%s can't make that move any more: its status may have changed", s.Key)
	}
	t := ts[i]
	files := make([][]byte, len(req.Files))
	for i, f := range req.Files {
		if files[i], err = base64.StdEncoding.DecodeString(f.Data); err != nil {
			return VerdictResult{}, fmt.Errorf("reading %s: %w", f.Name, err)
		}
	}
	if err := c.Transition(ctx, ref, id); err != nil {
		return VerdictResult{}, err
	}
	s.Verdict = &testrun.Verdict{Name: t.Name, To: t.To, Outcome: outcomeOf(t), Note: strings.TrimSpace(note)}
	problems := []string{}
	if err := a.testStore().Save(st); err != nil {
		problems = append(problems, "the verdict wasn't saved: "+err.Error())
	}
	a.mu.Lock()
	a.queue = nil
	a.queueGen++
	a.mu.Unlock()
	// The verdict is recorded; uploads can take minutes and mustn't hold up builds or a finish.
	a.testMu.Unlock()
	locked = false
	out := VerdictResult{Message: s.Key + " moved to " + t.To}
	out.Problems = problems
	var checks []testrun.Check
	if req.WithChecks {
		checks = s.Checks
	}
	// The comment goes first: it carries the tester's reason, which mustn't wait on, or be lost to, a slow upload.
	if text := verdictComment(note, checks); text != "" {
		cctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		err := c.Comment(cctx, ref, text)
		cancel()
		if err != nil {
			out.Problems = append(out.Problems, "the comment wasn't added: "+err.Error())
		} else {
			out.Message += ", with a comment"
		}
	}
	for i, f := range req.Files {
		actx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
		err := c.Attach(actx, ref, f.Name, files[i])
		cancel()
		if err != nil {
			out.Problems = append(out.Problems, f.Name+" wasn't attached: "+err.Error())
		}
	}
	return out, nil
}

type TestFinish struct {
	Steps []testrun.Step `json:"steps"`
	Done  bool           `json:"done"`
}

// TesterFinish puts key's repos under test back on their base. Repos that
// can't go back stay in the session for another try.
func (a *App) TesterFinish(key string) (TestFinish, error) {
	a.testBusy.Add(1)
	defer a.testBusy.Add(-1)
	a.testMu.Lock()
	defer a.testMu.Unlock()
	st, s, err := a.session(key)
	if err != nil {
		return TestFinish{}, err
	}
	for _, r := range s.Repos {
		a.stopBuilds(r.Name)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	steps, left := testrun.End(ctx, s)
	out := TestFinish{Steps: steps, Done: len(left) == 0}
	if out.Done {
		st.History = append([]testrun.Record{s.Record()}, st.History...)
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x *testrun.Session) bool { return x == s })
	} else {
		s.Repos = left
	}
	// Saved first: the session's stashes are already restored, so it must not outlive a failed share drop.
	if err := a.testStore().Save(st); err != nil {
		return out, err
	}
	a.mu.Lock()
	a.queue = nil
	a.queueGen++
	a.mu.Unlock()
	if out.Done {
		if err := a.dropShare(key); err != nil {
			return out, err
		}
	}
	return out, nil
}

var (
	acceptanceHeading = regexp.MustCompile(`(?i)^(acceptance criteria|acceptance|to test|test plan|testing|how to test|steps to test)\b`)
	listItem          = regexp.MustCompile(`^(?:• |[0-9]+\. |- \[[ xX]\] |[-*] )(.+)`)
	// leadIn is a sentence introducing a list, such as "For the order page we
	// will need to consider…": the part that names the section is kept.
	leadIn = regexp.MustCompile(`(?i)^(?:for|on|in)\s+(?:the\s+)?(.+?)(?:,?\s+(?:we|you|it)\s+(?:will\s+|should\s+|must\s+)?(?:need|have|want)\s+to\b.*)?$`)
)

const sectionMax = 60

// section names the list a lead-in line introduces.
func section(line string) string {
	line = strings.TrimRight(strings.TrimSpace(line), ".…:- ")
	if m := leadIn.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	if r := []rune(line); len(r) > sectionMax {
		line = strings.TrimSpace(string(r[:sectionMax-1])) + "…"
	}
	if line != "" {
		r, n := utf8.DecodeRuneInString(line)
		line = string(unicode.ToUpper(r)) + line[n:]
	}
	return line
}

// checklist picks what to try out of a ticket's description: the list under an
// acceptance-criteria or testing heading, or failing that every top-level list
// item, each grouped under the line that introduces its list. Nested items
// belong to their parent.
func checklist(desc string) []testrun.Check {
	var all, under []testrun.Check
	in, found, inList := false, false, false
	group, lead := "", ""
	for line := range strings.SplitSeq(desc, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		m := listItem.FindStringSubmatch(line)
		switch {
		case m != nil:
			if !inList {
				group, inList = section(lead), true
			}
			c := testrun.Check{Group: group, Text: strings.TrimSpace(m[1])}
			all = append(all, c)
			if in {
				c.Group = ""
				under = append(under, c)
			}
		case strings.HasPrefix(line, " "):
		case acceptanceHeading.MatchString(strings.TrimSpace(line)):
			in, found, inList, lead = true, true, false, ""
		default:
			in, inList, lead = false, false, line
		}
	}
	out := all
	if found {
		out = under
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return append([]testrun.Check{}, out...)
}

// TesterBuilds lists the packages with a build script in key's repos under test.
func (a *App) TesterBuilds(key string) ([]testrun.BuildTarget, error) {
	st, err := a.testStore().Load()
	out := []testrun.BuildTarget{}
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
