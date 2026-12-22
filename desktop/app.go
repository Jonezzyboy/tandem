package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/checks"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/workspace"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	localEvery     = 4 * time.Second
	idleLocalEvery = 30 * time.Second
	remoteEvery    = 60 * time.Second
	allEvery       = 5 * time.Minute
	// ciEvery rereads GitHub for the change on screen while its CI runs.
	ciEvery = 15 * time.Second

	checkTimeout = 30 * time.Minute
	// actionTimeout bounds a user action's git and gh, which hold the change's lock.
	actionTimeout = 10 * time.Minute
	// refreshTimeout bounds a refresh, background work under the lock included.
	refreshTimeout = 45 * time.Second
	// A focused change older than this gets a GitHub refresh straight away.
	remoteStale = 20 * time.Second
	inboxStale  = 60 * time.Second
	viewFile    = ".view.json"
)

// App is the API bound to the frontend. Views are served from memory (seeded
// from disk at startup) so screens render immediately; refreshes run in the
// background and push "change" events only when something differs.
type App struct {
	ctx   context.Context
	store change.Store
	roots []string
	emit  func(event string, data any)

	mu       sync.Mutex
	views    map[string]core.ChangeView
	remoteAt map[string]time.Time
	focus    string
	inflight map[string]bool
	ops      map[string]*sync.Mutex
	holders  map[string]string
	// discards are the plans DiscardPlan showed, so Discard deletes no more than that.
	discards map[string]core.CleanCandidate
	inbox    *Inbox
	inboxAt  time.Time
	// inboxRun is the inbox fetch now running, which later asks wait for.
	inboxRun *inboxRun
	// reviewBase is the last complete review list, which new requests are found against.
	reviewBase *Inbox
	trains     map[string]context.CancelFunc
	// builds are the tester's npm builds running, by repo and package dir.
	builds map[string]*runningBuild
	// goup records each automatic go get by change, leg, dir, module and rev,
	// with its error ("" on success), so one merge commit is tried once.
	goup map[string]string
	// checking holds the ids of changes whose local checks are running.
	checking map[string]bool
	settings Settings
	account  *Account
	// demo is whether store and roots are the sample data's; see demo.go.
	demo bool
	// active is whether the window has focus; send delivers a notification.
	active      bool
	send        func(Note)
	notifyReady bool
	// pendingLink is a tandem:// link the app was opened with, until taken.
	pendingLink string
	// installing guards InstallUpdate; updateReady is the version it
	// installed, waiting for a restart.
	installing  bool
	updateReady string
	// histMu serialises history files, sharesMu the shared-changes file.
	histMu   sync.Mutex
	sharesMu sync.Mutex
	// settingsMu keeps each settings save's file write and in-memory copy together.
	settingsMu sync.Mutex
	// reviewers are suggestions by the change's sorted repos.
	reviewers map[string]reviewerCache

	restoreOnce sync.Once
	// testMu serialises tester-mode switches, so two can't race on the repos.
	testMu sync.Mutex
	// testBusy counts tester starts, finishes and verdicts running, which quitting would cut short.
	testBusy atomic.Int32
	queue    *TesterQueue
	queueAt  time.Time
	queueGen int
	prs      []gh.OpenPR
	prsAt    time.Time
}

func NewApp(store change.Store, roots []string) *App {
	a := &App{
		store:     store,
		roots:     roots,
		emit:      func(string, any) {},
		views:     map[string]core.ChangeView{},
		remoteAt:  map[string]time.Time{},
		inflight:  map[string]bool{},
		ops:       map[string]*sync.Mutex{},
		holders:   map[string]string{},
		discards:  map[string]core.CleanCandidate{},
		trains:    map[string]context.CancelFunc{},
		builds:    map[string]*runningBuild{},
		goup:      map[string]string{},
		checking:  map[string]bool{},
		reviewers: map[string]reviewerCache{},
		settings:  defaultSettings(),
	}
	a.send = a.sendNative
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.emit = func(event string, data any) { runtime.EventsEmit(ctx, event, data) }
	a.loadCached()
	if sandboxed() {
		gh.RequireToken()
		token := keychainGet(githubKeychain, githubAccount)
		gh.UseToken(token)
		configureGit(token, nil)
		if token != "" {
			go a.useGitHubToken(token)
		}
	}
	if dir, on := demoOn(); on {
		if err := a.enterDemo(dir); err != nil {
			log.Printf("demo: %v", err)
		}
	}
	a.initNotifications()
	if a.settings.AppIcon != "" {
		applyAppIcon(a.settings.AppIcon)
	}
	go a.poll(ctx)
}

func (a *App) loadCached() {
	all, _ := a.store.List()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range all {
		data, err := os.ReadFile(filepath.Join(a.store.Dir(c.ID), viewFile))
		if err != nil {
			continue
		}
		var v core.ChangeView
		if json.Unmarshal(data, &v) == nil {
			v.TitlePrefix = core.TitlePrefix(c)
			a.views[c.ID] = v
		}
	}
}

type ChangeSummary struct {
	ID string `json:"id"`
	// CheckedOut means every leg's repo has the change's branch checked out.
	CheckedOut bool   `json:"checkedOut"`
	Worktrees  bool   `json:"worktrees"`
	Title      string `json:"title"`
	StackTitle string `json:"stackTitle"`
	Legs       int    `json:"legs"`
	Blocked    int    `json:"blocked"`
	Failing    int    `json:"failing"`
	Remote     bool   `json:"remote"`
	// Merged means every leg's PR has merged.
	Merged bool `json:"merged"`
	// Parent is the change this one is stacked on, and Part its place in the
	// stack from 1, or 0 for a change on its own.
	Parent   string    `json:"parent"`
	Part     int       `json:"part"`
	Headline string    `json:"headline"`
	Tone     string    `json:"tone"`
	Created  time.Time `json:"created"`
}

// allMerged reports whether every leg's PR has merged.
func allMerged(v core.ChangeView) bool {
	return len(v.Legs) > 0 && !slices.ContainsFunc(v.Legs, func(l core.LegView) bool { return l.PR == nil || l.PR.State != "MERGED" })
}

// Changes lists every change, newest first, summarised from the cached views.
func (a *App) Changes() []ChangeSummary {
	all, _ := a.store.List()
	return a.summaries(all)
}

func (a *App) summaries(all []*change.Change) []ChangeSummary {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ChangeSummary, 0, len(all))
	for _, c := range all {
		s := ChangeSummary{ID: c.ID, Title: c.Title, StackTitle: c.StackTitle, Legs: len(c.Legs), Created: c.Created, Tone: "muted", Worktrees: c.UsesWorktrees(), Parent: c.Parent}
		if line := core.Stack(all, c); len(line) > 1 {
			s.Part = slices.Index(line, c) + 1
		}
		legs := plural(s.Legs, "leg")
		v, ok := a.views[c.ID]
		if ok && len(v.Legs) > 0 {
			s.CheckedOut = true
			for _, l := range v.Legs {
				s.CheckedOut = s.CheckedOut && l.OnBranch
			}
		}
		switch {
		case !ok:
			s.Headline = legs + " · not checked yet"
		case !v.Remote:
			s.Headline = legs + " · local only"
		default:
			s.Remote, s.Blocked = true, v.Blocked
			for _, l := range v.Legs {
				if l.PR != nil && l.PR.Fail > 0 {
					s.Failing++
				}
			}
			switch {
			case allMerged(v):
				s.Headline, s.Tone, s.Merged = legs+" · merged", "ok", true
			case s.Failing > 0:
				s.Headline, s.Tone = fmt.Sprintf("%s · %d failing", legs, s.Failing), "warn"
			case s.Blocked > 0:
				s.Headline = fmt.Sprintf("%s · %d blocked", legs, s.Blocked)
			default:
				s.Headline, s.Tone = legs+" · ready to merge", "ok"
			}
		}
		out = append(out, s)
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Change returns the cached view at once when there is one, and refreshes in
// the background; otherwise it builds a local view first.
func (a *App) Change(id string) (core.ChangeView, error) {
	a.mu.Lock()
	v, ok := a.views[id]
	a.mu.Unlock()
	if ok {
		go a.refresh(id, false)
		return v, nil
	}
	v, err := a.buildView(a.ctx, id, false)
	if err != nil {
		return v, err
	}
	go a.refresh(id, true)
	return v, nil
}

// Focus tells the poller which change is on screen. Called on navigation and
// whenever the window regains focus.
func (a *App) Focus(id string) {
	a.mu.Lock()
	a.focus = id
	stale := time.Since(a.remoteAt[id]) > remoteStale
	a.mu.Unlock()
	if id == "" {
		return
	}
	go a.refresh(id, false)
	if stale {
		go a.refresh(id, true)
	}
}

// Refresh rereads id from GitHub and returns when done; one already running
// is not waited for.
func (a *App) Refresh(id string) {
	a.refresh(id, true)
}

type LegResult struct {
	Leg     string `json:"leg"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

func (a *App) Sync(id string) ([]LegResult, error) {
	unlock, err := a.claimFiles(id, "a sync")
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	out := []LegResult{}
	if ancestors := core.Ancestors(a.store, c); len(ancestors) > 0 {
		moved := core.MoveUp(ctx, c, ancestors, true)
		for _, m := range moved {
			r := LegResult{Leg: m.Leg.Name(), OK: m.Moved && m.Err == nil, Message: m.Message}
			if m.Err != nil {
				r.Message = core.FirstLine(m.Err.Error())
			}
			out = append(out, r)
		}
		if err := a.saveMoves(id, moved); err != nil {
			return nil, err
		}
	}
	g, _ := core.BuildGraph(c)
	results := core.Sync(ctx, c, core.OrderedLegs(c, g.Levels))
	a.saveSyncUndo(id, results)
	for _, r := range results {
		out = append(out, LegResult{Leg: r.Leg.Name(), OK: r.OK, Message: r.Message})
	}
	go a.refresh(id, false)
	return out, nil
}

type CheckEvent struct {
	Change string `json:"change"`
	Leg    string `json:"leg"`
	Name   string `json:"name"`
	State  string `json:"state"`
	Millis int64  `json:"ms"`
	Output string `json:"output"`
}

// Check runs local checks for one leg, or every leg when leg is empty, and
// streams each check's progress as "check" events. With changedOnly, a leg
// still as it was when its checks last all passed is skipped.
func (a *App) Check(id, leg string, changedOnly bool) ([]CheckEvent, error) {
	if err := needToolchain("Checking", "td check"); err != nil {
		return nil, err
	}
	unlock, err := a.startChecks(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return nil, err
	}
	var legs []*change.Leg
	if leg == "" {
		g, _ := core.BuildGraph(c)
		legs = core.OrderedLegs(c, g.Levels)
	} else {
		l, err := c.Leg(leg)
		if err != nil {
			return nil, err
		}
		legs = []*change.Leg{l}
	}
	// A hung check (a test waiting on a service that isn't up) would otherwise run until the app quits.
	ctx, cancel := context.WithTimeout(a.ctx, checkTimeout)
	defer cancel()
	passed := a.passedChecks(id)
	var mu sync.Mutex
	out := []CheckEvent{}
	var errs []error
	var wg sync.WaitGroup
	for _, l := range legs {
		wg.Go(func() {
			state := legState(ctx, l.Dir())
			if changedOnly && passed.same(l.Name(), state) {
				ev := CheckEvent{Change: id, Leg: l.Name(), Name: "unchanged", State: "skip", Output: "nothing changed since its checks last passed"}
				a.emit("check", ev)
				mu.Lock()
				out = append(out, ev)
				mu.Unlock()
				return
			}
			ok, ran := true, false
			_, err := core.RunChecks(ctx, c, l, func(r checks.Result, done bool) {
				ev := checkEvent(id, l.Name(), r, done)
				a.emit("check", ev)
				if done {
					ok = ok && ev.State != "fail"
					ran = ran || ev.State == "pass"
					mu.Lock()
					out = append(out, ev)
					mu.Unlock()
				}
			})
			passed.record(l.Name(), state, ok && ran && err == nil)
			if err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", l.Name(), err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

func checkEvent(id, leg string, r checks.Result, done bool) CheckEvent {
	ev := CheckEvent{Change: id, Leg: leg, Name: r.Check.Name, State: "running"}
	switch {
	case !done:
	case r.Check.Skip != "":
		ev.State, ev.Output = "skip", r.Check.Skip
	case r.Err != nil:
		ev.State, ev.Output = "fail", r.Output
	default:
		ev.State = "pass"
	}
	ev.Millis = r.Duration.Milliseconds()
	return ev
}

type RepoInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (a *App) Repos() []RepoInfo {
	repos := workspace.List(a.codeRoots())
	out := make([]RepoInfo, len(repos))
	for i, r := range repos {
		out[i] = RepoInfo{Name: r.Name, Path: r.Path}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

type BranchInfo struct {
	Name    string `json:"name"`
	Local   bool   `json:"local"`
	Remote  bool   `json:"remote"`
	Ahead   int    `json:"ahead"`
	Current bool   `json:"current"`
}

// BranchRepos lists the repos that already have branch, for adopting work
// begun outside Tandem into a change.
func (a *App) BranchRepos(branch string) []BranchInfo {
	branch = strings.TrimSpace(branch)
	if change.ValidateID(branch) != nil {
		return []BranchInfo{}
	}
	found := core.FindBranch(a.ctx, workspace.List(a.codeRoots()), branch)
	out := make([]BranchInfo, len(found))
	for i, b := range found {
		out[i] = BranchInfo{Name: b.Repo.Name, Local: b.Local, Remote: b.Remote, Ahead: b.Ahead, Current: b.Current}
	}
	return out
}

// KeyBranches lists existing branches named for Jira key id, such as
// DEV-1-login for DEV-1, to start a change on one of them.
func (a *App) KeyBranches(id string) []string {
	id = strings.TrimSpace(id)
	if key, _ := jira.KeyInBranch(id); key == "" || !strings.EqualFold(key, id) {
		return []string{}
	}
	return append([]string{}, core.KeyBranches(a.ctx, workspace.List(a.codeRoots()), strings.ToUpper(id))...)
}

type StartRequest struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Repos []string `json:"repos"`
	// Worktrees makes a new change use a worktree per repo.
	Worktrees bool `json:"worktrees"`
	// Ticket is a Jira issue link to keep on the change.
	Ticket string `json:"ticket"`
	// Parent stacks the new change as a part on that change.
	Parent string `json:"parent"`
	// Branches gives a repo, by full name, its own branch instead of the change's.
	Branches map[string]string `json:"branches"`
}

type StartItem struct {
	Repo     string `json:"repo"`
	OK       bool   `json:"ok"`
	Existing bool   `json:"existing"`
	Message  string `json:"message"`
}

func (a *App) Start(req StartRequest) ([]StartItem, error) {
	id := strings.TrimSpace(req.ID)
	unlock, err := a.claim(id, "adding repos")
	if err != nil {
		return nil, err
	}
	defer unlock()
	if len(req.Repos) == 0 {
		return nil, errors.New("pick at least one repo")
	}
	var ticket, branchTicket string
	if strings.TrimSpace(req.Ticket) != "" {
		r, ok := a.issueRef(req.Ticket)
		if !ok {
			return nil, errors.New("not a Jira issue link or key")
		}
		ticket = r.URL()
	}
	if key, upper := jira.KeyInBranch(id); upper && a.Settings().Jira.Site != "" {
		branchTicket = jira.Ref{Site: a.Settings().Jira.Site, Key: key}.URL()
	}
	var repos []workspace.Repo
	for _, name := range req.Repos {
		r, err := workspace.Resolve(a.codeRoots(), name)
		if err != nil {
			return nil, err
		}
		repos = append(repos, r)
	}
	c, results, err := core.Start(a.ctx, a.store, id, strings.TrimSpace(req.Title), repos, core.StartOptions{Worktrees: req.Worktrees, Ticket: ticket, DefaultTicket: branchTicket, Parent: req.Parent, Branches: req.Branches})
	if err != nil {
		return nil, err
	}
	out := make([]StartItem, len(results))
	for i, r := range results {
		it := StartItem{Repo: r.Repo.Name, OK: r.Err == nil, Existing: r.Existing}
		switch {
		case r.Existing:
			it.Message = "already in " + id
		case r.Err != nil:
			it.Message = core.FirstLine(r.Err.Error())
		default:
			it.Message = "branch " + c.BranchOf(&r.Leg)
			if !r.Created {
				it.Message += " (existing)"
			}
			switch {
			case r.Leg.Worktree != "":
				it.Message += ", worktree " + r.Leg.Worktree
			case r.Switched:
				it.Message += ", checked out"
			}
			if r.Warning != "" {
				it.Message += " · " + r.Warning
			}
		}
		out[i] = it
	}
	a.emit("changes", a.Changes())
	go a.refresh(id, true)
	return out, nil
}

// NextPartName is the default ID for a part stacked on id.
func (a *App) NextPartName(id string) (string, error) {
	parent, err := a.store.Load(id)
	if err != nil {
		return "", err
	}
	return core.NextPartName(a.store, parent)
}

func (a *App) Link(id, upstream, downstream string) error {
	unlock, err := a.claim(id, "linking repos")
	if err != nil {
		return err
	}
	defer unlock()
	err = a.store.Edit(id, func(c *change.Change) error {
		up, err := c.Leg(upstream)
		if err != nil {
			return err
		}
		down, err := c.Leg(downstream)
		if err != nil {
			return err
		}
		c.AddDeclared(change.Edge{From: up.Repo, To: down.Repo})
		_, err = core.BuildGraph(c)
		return err
	})
	if err != nil {
		return err
	}
	go a.refresh(id, false)
	return nil
}

// Reorder saves ids as the changes' order, first to last; it sets their ⌘1–9 shortcuts.
func (a *App) Reorder(ids []string) error {
	if err := a.store.SetOrder(ids); err != nil {
		return err
	}
	a.emit("changes", a.Changes())
	return nil
}

// Rename sets change id's title; a leading title prefix is dropped, as PR
// titles add it back.
func (a *App) Rename(id, title string) error {
	unlock, err := a.claim(id, "a rename")
	if err != nil {
		return err
	}
	defer unlock()
	err = a.store.Update(id, func(c *change.Change) {
		c.Title = strings.TrimSpace(core.TrimTitlePrefix(strings.TrimSpace(title), core.TitlePrefix(c)))
	})
	if err != nil {
		return err
	}
	go a.refresh(id, false)
	return nil
}

// RenameStack names the stack whose first part is change id, apart from
// that part's own title; "" goes back to the part's title.
func (a *App) RenameStack(id, title string) error {
	unlock, err := a.claim(id, "a rename")
	if err != nil {
		return err
	}
	defer unlock()
	if err := a.store.Update(id, func(c *change.Change) { c.StackTitle = strings.TrimSpace(title) }); err != nil {
		return err
	}
	a.emit("changes", a.Changes())
	return nil
}

// SetBranch points change id at branch, renaming the current branch in legs
// that don't have it yet.
func (a *App) SetBranch(id, branch string) error {
	unlock, err := a.claim(id, "a branch change")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	if err := core.SetBranch(a.ctx, c, strings.TrimSpace(branch)); err != nil {
		return err
	}
	if err := a.store.SaveBranch(c); err != nil {
		return err
	}
	go a.refresh(id, true)
	return nil
}

// SetLegBranch points one repo of change id at branch.
func (a *App) SetLegBranch(id, leg, branch string) error {
	unlock, err := a.claim(id, "a branch change")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	l, err := c.Leg(leg)
	if err != nil {
		return err
	}
	if err := core.SetLegBranch(a.ctx, c, l, strings.TrimSpace(branch)); err != nil {
		return err
	}
	if err := a.store.SaveBranch(c); err != nil {
		return err
	}
	go a.refresh(id, true)
	return nil
}

func (a *App) OpenURL(url string) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("refusing to open %q", url)
	}
	runtime.BrowserOpenURL(a.ctx, url)
	return nil
}

// within keeps the frontend's open-folder/editor calls to a leg's repo or
// Tandem's home.
func (a *App) within(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	allowed := append([]string{a.store.Home}, a.codeRoots()...)
	all, _ := a.store.List()
	for _, c := range all {
		for _, l := range c.Legs {
			allowed = append(allowed, l.Dir())
		}
	}
	for _, dir := range allowed {
		rel, err := filepath.Rel(dir, abs)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("%s is not a repo in any change", path)
}

func (a *App) OpenFolder(path string) error {
	p, err := a.within(path)
	if err != nil {
		return err
	}
	return exec.Command("open", p).Run()
}

// OpenEditor opens path with the editor Settings picks for its language.
func (a *App) OpenEditor(path string) error {
	p, err := a.within(path)
	if err != nil {
		return err
	}
	cmd, err := a.editorCommand(p)
	if err != nil {
		return err
	}
	ed := exec.Command(cmd[0], cmd[1:]...)
	if err := ed.Start(); err != nil {
		return err
	}
	// Reaps the editor's process when it exits.
	go ed.Wait()
	return nil
}
