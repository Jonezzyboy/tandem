package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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
	localEvery  = 4 * time.Second
	remoteEvery = 60 * time.Second
	allEvery    = 5 * time.Minute

	checkTimeout = 30 * time.Minute
	// actionTimeout bounds a user action's git and gh, which hold the change's lock.
	actionTimeout = 10 * time.Minute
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
	inbox    *Inbox
	inboxAt  time.Time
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

func (a *App) poll(ctx context.Context) {
	go a.refreshAll()
	local := time.NewTicker(localEvery)
	remote := time.NewTicker(remoteEvery)
	all := time.NewTicker(allEvery)
	defer local.Stop()
	defer remote.Stop()
	defer all.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-local.C:
			if id := a.focused(); id != "" {
				go a.refresh(id, false)
			}
		case <-remote.C:
			if id := a.focused(); id != "" {
				go a.refresh(id, true)
			}
		case <-all.C:
			go a.refreshAll()
		}
	}
}

func (a *App) refreshAll() {
	all, err := a.store.List()
	if err != nil {
		a.emit("error", err.Error())
	}
	// Each refresh runs gh per leg; all at once trips GitHub's secondary rate limit.
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	a.mu.Lock()
	views := maps.Clone(a.views)
	a.mu.Unlock()
	for _, c := range all {
		// A merged PR can't change; opening the change still refreshes it.
		if v, ok := views[c.ID]; ok && allMerged(v) {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			a.refresh(c.ID, true)
		})
	}
	wg.Go(func() { a.fetchInbox() })
	wg.Wait()
}

func (a *App) focused() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.focus
}

// begin claims key so the same refresh never runs twice at once.
func (a *App) begin(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.inflight[key] {
		return false
	}
	a.inflight[key] = true
	return true
}

func (a *App) end(key string) {
	a.mu.Lock()
	delete(a.inflight, key)
	a.mu.Unlock()
}

func (a *App) opLock(id string) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ops[id] == nil {
		a.ops[id] = &sync.Mutex{}
	}
	return a.ops[id]
}

var errBusy = errors.New("Tandem is busy with this change (a merge train, another action or a background update): try again in a moment")

// claim takes change id's lock for a user action, failing fast instead of
// queueing behind a long holder such as a merge train and running late.
func (a *App) claim(id string) (func(), error) {
	lock := a.opLock(id)
	if !lock.TryLock() {
		return nil, errBusy
	}
	return lock.Unlock, nil
}

var errChecking = errors.New("local checks are running in this change: try again once they finish")

// claimFiles is claim for actions that rewrite the repos' files, which
// running checks would read half-changed.
func (a *App) claimFiles(id string) (func(), error) {
	unlock, err := a.claim(id)
	if err != nil {
		return nil, err
	}
	if a.isChecking(id) {
		unlock()
		return nil, errChecking
	}
	return unlock, nil
}

func (a *App) isChecking(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.checking[id]
}

// startChecks marks id's checks as running. Checks don't hold the change's
// lock, so publishing and editing go on meanwhile; claimFiles refuses instead.
func (a *App) startChecks(id string) (func(), error) {
	unlock, err := a.claimFiles(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	a.mu.Lock()
	a.checking[id] = true
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		delete(a.checking, id)
		a.mu.Unlock()
	}, nil
}

func (a *App) refresh(id string, remote bool) {
	key := id + ":local"
	if remote {
		key = id + ":remote"
	}
	if !a.begin(key) {
		return
	}
	defer a.end(key)
	// A change cleaned while a refresh was queued is simply gone.
	if _, err := a.buildView(id, remote); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.emit("error", err.Error())
	}
}

func (a *App) buildView(id string, remote bool) (core.ChangeView, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
	defer cancel()
	if remote {
		a.moveUp(ctx, id)
	}
	c, err := a.store.Load(id)
	if err != nil {
		return core.ChangeView{}, err
	}
	g, graphErr := core.BuildGraph(c)
	states := core.Snapshot(ctx, c, remote)
	if remote {
		if err := a.savePRs(id, c); err != nil {
			return core.ChangeView{}, err
		}
	}
	v := core.BuildView(c, g, graphErr, states, remote)
	all, _ := a.store.List()
	v.Stack = core.StackEntries(all, c)
	a.mu.Lock()
	prev, had := a.views[id]
	a.mu.Unlock()
	if !remote && had {
		v = core.MergeLocal(prev, v)
	}
	if remote && had {
		keepPRs(prev, &v)
	}
	if graphErr == nil {
		core.MergedPins(ctx, c, g, &v)
		if a.goUp(ctx, id, c, &v) {
			core.MergedPins(ctx, c, g, &v)
		}
		a.pinErrors(id, &v)
	}

	a.mu.Lock()
	// A view built while the change was cleaned up mustn't bring it back.
	if !a.store.Exists(id) {
		a.mu.Unlock()
		return v, nil
	}
	if !remote && a.remoteAt[id].After(start) {
		// A remote refresh wrote meanwhile, so this local view is older than it.
		v = a.views[id]
		a.mu.Unlock()
		return v, nil
	}
	changed := !had || !sameView(prev, v)
	a.views[id] = v
	if remote {
		a.remoteAt[id] = time.Now()
	}
	_, training := a.trains[id]
	a.mu.Unlock()
	if remote && had {
		notes := changeNotes(prev, v)
		for _, n := range notes {
			tone := "muted"
			if strings.Contains(n.Body, "failing") || strings.Contains(n.Body, "changes requested") {
				tone = "warn"
			} else if n.Kind != notifyCI || strings.Contains(n.Body, "passed") {
				tone = "ok"
			}
			a.activity(id, n.Body, tone)
		}
		if training {
			// The train reports its own merges.
			notes = slices.DeleteFunc(notes, func(n Note) bool { return n.Kind == notifyMerged })
		}
		a.notify(notes...)
	}

	if changed {
		a.persist(v)
		a.emit("change", v)
		a.emit("changes", a.Changes())
	}
	return v, nil
}

// keepPRs gives legs whose PR GitHub failed to return the PR the last view had,
// so a change made meanwhile is still noticed against it on the next good read.
func keepPRs(prev core.ChangeView, v *core.ChangeView) {
	for i, l := range v.Legs {
		if l.PR != nil || l.PRError == "" {
			continue
		}
		if j := slices.IndexFunc(prev.Legs, func(p core.LegView) bool { return p.Repo == l.Repo }); j >= 0 {
			v.Legs[i].PR = prev.Legs[j].PR
		}
	}
}

// savePRs copies the PR numbers a refresh found onto the change as saved now,
// so an edit made while GitHub was asked isn't overwritten. While an operation
// or train holds the change it skips, and a later refresh saves them.
func (a *App) savePRs(id string, found *change.Change) error {
	lock := a.opLock(id)
	if !lock.TryLock() {
		return nil
	}
	defer lock.Unlock()
	return a.store.SavePRs(found)
}

// goUp runs go get for pins whose upstream has merged, leaving go.mod and
// go.sum for the user to commit. It skips legs off their branch or with
// go.mod/go.sum edits of their own, and anything while an operation or train
// holds the change or checks run.
func (a *App) goUp(ctx context.Context, id string, c *change.Change, v *core.ChangeView) bool {
	lock := a.opLock(id)
	if !lock.TryLock() {
		return false
	}
	defer lock.Unlock()
	if a.isChecking(id) {
		return false
	}
	ran := false
	for _, lv := range v.Legs {
		l, err := c.Leg(lv.Repo)
		if err != nil || !lv.OnBranch {
			continue
		}
		// Decided before any go get, so the first pin's edit doesn't block a second in the same go.mod.
		clean := map[string]bool{}
		for _, p := range lv.Pins {
			if _, ok := clean[p.Dir]; !ok {
				clean[p.Dir] = core.ManifestsClean(ctx, l, p.Dir)
			}
			clean[p.Dir] = clean[p.Dir] || p.Applied
		}
		for _, p := range lv.Pins {
			key := goupKey(id, lv.Repo, p)
			a.mu.Lock()
			_, tried := a.goup[key]
			a.mu.Unlock()
			if p.Applied || tried || !clean[p.Dir] {
				continue
			}
			_, _, err := core.PinTo(ctx, c, l, p.Dir, p.Module, p.Rev, false, "")
			if ctx.Err() != nil {
				// Cut off by the refresh's deadline, so the next refresh tries it again.
				return ran
			}
			msg := ""
			if err != nil {
				msg = core.FirstLine(err.Error())
				a.activity(id, lv.Name+": "+msg, "warn")
			} else {
				a.activity(id, fmt.Sprintf("%s: %s merged, so %s is now at %s (uncommitted)", lv.Name, p.Upstream, p.Module, core.ShortSHA(p.Rev)), "ok")
				a.notify(Note{Kind: notifyPins, Change: id, Body: fmt.Sprintf("%s merged, so %s now requires it. Commit & push to update the PR.", p.Upstream, lv.Name)})
			}
			a.mu.Lock()
			a.goup[key] = msg
			a.mu.Unlock()
			ran = true
		}
	}
	return ran
}

// moveUp moves a part's legs off its parent once the parent's PRs merge,
// reporting each outcome once. It skips while an operation or train holds the
// change or checks run.
func (a *App) moveUp(ctx context.Context, id string) {
	// The PR lookups run unlocked, so a user action isn't refused as busy meanwhile.
	if c, err := a.store.Load(id); err != nil || c.Parent == "" || !core.CanMoveUp(ctx, c, core.Ancestors(a.store, c)) {
		return
	}
	lock := a.opLock(id)
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	if a.isChecking(id) {
		return
	}
	c, err := a.store.Load(id)
	if err != nil || c.Parent == "" {
		return
	}
	moves := core.MoveUp(ctx, c, core.Ancestors(a.store, c), false)
	if err := a.saveMoves(id, moves); err != nil {
		a.activity(id, err.Error(), "warn")
		return
	}
	for _, m := range moves {
		msg, tone := m.Message, "ok"
		switch {
		case m.Err != nil:
			msg, tone = core.FirstLine(m.Err.Error()), "warn"
		case !m.Moved:
			tone = "warn"
		}
		key := strings.Join([]string{"move", id, m.Leg.Repo, msg}, "|")
		a.mu.Lock()
		_, told := a.goup[key]
		a.goup[key] = msg
		a.mu.Unlock()
		if told {
			continue
		}
		a.activity(id, fmt.Sprintf("%s: %s merged, %s", m.Leg.Name(), c.Parent, msg), tone)
		if m.Moved {
			a.notify(Note{Kind: notifyMerged, Change: id, Body: fmt.Sprintf("%s merged, so %s's %s moved onto %s.", c.Parent, id, m.Leg.Name(), m.To)})
		}
	}
}

// saveMoves writes the new bases of moved legs onto the change as saved now.
func (a *App) saveMoves(id string, moves []core.MoveResult) error {
	if !slices.ContainsFunc(moves, func(m core.MoveResult) bool { return m.Moved }) {
		return nil
	}
	return a.store.Update(id, func(n *change.Change) {
		for _, m := range moves {
			if l, err := n.Leg(m.Leg.Repo); m.Moved && err == nil {
				l.Base, l.BaseRef = m.Leg.Base, m.Leg.BaseRef
			}
		}
	})
}

func goupKey(id, repo string, p core.PinView) string {
	return strings.Join([]string{id, repo, p.Dir, p.Module, p.Rev}, "|")
}

func (a *App) pinErrors(id string, v *core.ChangeView) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range v.Legs {
		for j := range v.Legs[i].Pins {
			p := &v.Legs[i].Pins[j]
			if !p.Applied {
				p.Error = a.goup[goupKey(id, v.Legs[i].Repo, *p)]
			}
		}
	}
}

type ActivityUpdate struct {
	Change string `json:"change"`
	Text   string `json:"text"`
	Tone   string `json:"tone"`
}

func (a *App) activity(id, text, tone string) {
	a.Record(id, text, tone)
	a.emit("activity", ActivityUpdate{Change: id, Text: text, Tone: tone})
}

func sameView(x, y core.ChangeView) bool {
	x.CheckedAt, y.CheckedAt = time.Time{}, time.Time{}
	bx, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(bx) == string(by)
}

func (a *App) persist(v core.ChangeView) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	change.WriteFile(filepath.Join(a.store.Dir(v.ID), viewFile), data)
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
	v, err := a.buildView(id, false)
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
	unlock, err := a.claimFiles(id)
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

type PRRequest struct {
	Title          string   `json:"title"`
	Body           string   `json:"body"`
	Reviewers      []string `json:"reviewers"`
	Draft          bool     `json:"draft"`
	Ready          bool     `json:"ready"`
	ForceWithLease bool     `json:"forceWithLease"`
}

func (r PRRequest) options() core.PROptions {
	return core.PROptions{Draft: r.Draft, Ready: r.Ready, ForceWithLease: r.ForceWithLease}
}

type PlanItem struct {
	Repo   string `json:"repo"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	Action string `json:"action"`
	Ready  bool   `json:"ready"`
	Note   string `json:"note"`
	Error  string `json:"error"`
	Dirty  int    `json:"dirty"`
	URL    string `json:"url"`
}

type PRPreview struct {
	Title string     `json:"title"`
	Items []PlanItem `json:"items"`
}

// apply sets the title, body and reviewers the request gives.
func (r PRRequest) apply(c *change.Change) {
	if t := strings.TrimSpace(core.TrimTitlePrefix(strings.TrimSpace(r.Title), c.ID)); t != "" {
		c.Title = t
	}
	c.Body = r.Body
	c.Reviewers = r.Reviewers
}

func (a *App) prepare(id string, req PRRequest) (*change.Change, string, core.Graph, error) {
	c, err := a.store.Load(id)
	if err != nil {
		return nil, "", core.Graph{}, err
	}
	req.apply(c)
	title, err := core.PRTitle(c, "")
	if err != nil {
		return nil, "", core.Graph{}, err
	}
	g, err := core.BuildGraph(c)
	return c, title, g, err
}

// PlanPRs previews what PublishPRs would do; nothing is pushed or saved.
func (a *App) PlanPRs(id string, req PRRequest) (PRPreview, error) {
	c, title, g, err := a.prepare(id, req)
	if err != nil {
		return PRPreview{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	return preview(title, core.PlanPRs(ctx, c, g, req.options())), nil
}

func (a *App) PublishPRs(id string, req PRRequest) (PRPreview, error) {
	unlock, err := a.claim(id)
	if err != nil {
		return PRPreview{}, err
	}
	defer unlock()
	c, title, g, err := a.prepare(id, req)
	if err != nil {
		return PRPreview{}, err
	}
	opts := req.options()
	if all, err := a.store.List(); err == nil {
		opts.Stack = core.Stack(all, c)
	}
	ctx, cancel := context.WithTimeout(a.ctx, actionTimeout)
	defer cancel()
	plans := core.PlanPRs(ctx, c, g, opts)
	core.PublishPRs(ctx, c, plans, title, opts)
	if !slices.ContainsFunc(plans, func(p *core.PRPlan) bool { return p.Err != nil }) {
		a.dropSyncUndo(id)
	}
	err = a.store.Update(id, func(n *change.Change) {
		req.apply(n)
		for i := range n.Legs {
			if l, err := c.Leg(n.Legs[i].Repo); err == nil && l.PR != 0 {
				n.Legs[i].PR, n.Legs[i].PRURL = l.PR, l.PRURL
			}
		}
	})
	if err != nil {
		return PRPreview{}, err
	}
	if openedForReview(plans) {
		go a.moveTicket(id, a.Settings().Jira.OnPRs)
	}
	go a.refresh(id, true)
	return preview(title, plans), nil
}

func preview(title string, plans []*core.PRPlan) PRPreview {
	p := PRPreview{Title: title, Items: []PlanItem{}}
	for _, pl := range plans {
		it := PlanItem{Repo: pl.Leg.Repo, Name: pl.Leg.Name(), Level: pl.Level, Ready: pl.Ready, Note: pl.Note, Dirty: pl.State.Status.Dirty}
		switch pl.Action {
		case core.PRCreate:
			it.Action = "create"
		case core.PRUpdate:
			it.Action = "update"
		default:
			it.Action = "skip"
		}
		if pl.Err != nil {
			it.Error = core.FirstLine(pl.Err.Error())
		}
		if pl.State.PR != nil {
			it.URL = pl.State.PR.URL
		}
		p.Items = append(p.Items, it)
	}
	return p
}

type InboxItem struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Author    string    `json:"author"`
	Draft     bool      `json:"draft"`
	UpdatedAt time.Time `json:"updatedAt"`
	ChangeID  string    `json:"changeId"`
}

type Inbox struct {
	Review      []InboxItem `json:"review"`
	Mine        []InboxItem `json:"mine"`
	ReviewError string      `json:"reviewError"`
	MineError   string      `json:"mineError"`
	FetchedAt   time.Time   `json:"fetchedAt"`
}

// Inbox returns review requests (longest waiting first) and your open PRs,
// each tagged with the change it belongs to when Tandem tracks it.
func (a *App) Inbox(force bool) Inbox {
	a.mu.Lock()
	cached, at := a.inbox, a.inboxAt
	a.mu.Unlock()
	if cached != nil && !force && time.Since(at) < inboxStale {
		return *cached
	}
	return a.fetchInbox()
}

func (a *App) fetchInbox() Inbox {
	owners := map[string]string{}
	all, _ := a.store.List()
	for _, c := range all {
		for _, l := range c.Legs {
			if l.PRURL != "" {
				owners[l.PRURL] = c.ID
			}
		}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	var in Inbox
	var review, mine []gh.SearchPR
	var reviewErr, mineErr error
	var wg sync.WaitGroup
	// Sorted, so a list cut short at the limit keeps the same PRs from one fetch to the next.
	wg.Go(func() { review, reviewErr = gh.Search(ctx, "--review-requested=@me", "--state=open", "--sort=updated") })
	wg.Go(func() { mine, mineErr = gh.Search(ctx, "--author=@me", "--state=open", "--sort=updated") })
	wg.Wait()
	convert := func(prs []gh.SearchPR) []InboxItem {
		out := make([]InboxItem, 0, len(prs))
		for _, p := range prs {
			out = append(out, InboxItem{
				Repo: p.Repository.NameWithOwner, Number: p.Number, Title: p.Title, URL: p.URL,
				Author: p.Author.Login, Draft: p.IsDraft, UpdatedAt: p.UpdatedAt, ChangeID: owners[p.URL],
			})
		}
		return out
	}
	in.Review, in.Mine = convert(review), convert(mine)
	sort.Slice(in.Review, func(i, j int) bool { return in.Review[i].UpdatedAt.Before(in.Review[j].UpdatedAt) })
	sort.Slice(in.Mine, func(i, j int) bool { return in.Mine[i].UpdatedAt.After(in.Mine[j].UpdatedAt) })
	if reviewErr != nil {
		in.ReviewError = core.FirstLine(reviewErr.Error())
	}
	if mineErr != nil {
		in.MineError = core.FirstLine(mineErr.Error())
	}
	in.FetchedAt = time.Now()
	a.mu.Lock()
	a.inbox, a.inboxAt = &in, in.FetchedAt
	a.mu.Unlock()
	a.notify(a.newReviewRequests(in)...)
	a.emit("inbox", in)
	return in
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
	unlock, err := a.claim(id)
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
	unlock, err := a.claim(id)
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	up, err := c.Leg(upstream)
	if err != nil {
		return err
	}
	down, err := c.Leg(downstream)
	if err != nil {
		return err
	}
	c.AddDeclared(change.Edge{From: up.Repo, To: down.Repo})
	if _, err := core.BuildGraph(c); err != nil {
		return err
	}
	if err := a.store.Save(c); err != nil {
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
	unlock, err := a.claim(id)
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	c.Title = strings.TrimSpace(core.TrimTitlePrefix(strings.TrimSpace(title), core.TitlePrefix(c)))
	if err := a.store.Save(c); err != nil {
		return err
	}
	go a.refresh(id, false)
	return nil
}

// RenameStack names the stack whose first part is change id, apart from
// that part's own title; "" goes back to the part's title.
func (a *App) RenameStack(id, title string) error {
	unlock, err := a.claim(id)
	if err != nil {
		return err
	}
	defer unlock()
	c, err := a.store.Load(id)
	if err != nil {
		return err
	}
	c.StackTitle = strings.TrimSpace(title)
	if err := a.store.Save(c); err != nil {
		return err
	}
	a.emit("changes", a.Changes())
	return nil
}

// SetBranch points change id at branch, renaming the current branch in legs
// that don't have it yet.
func (a *App) SetBranch(id, branch string) error {
	unlock, err := a.claim(id)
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
	unlock, err := a.claim(id)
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
