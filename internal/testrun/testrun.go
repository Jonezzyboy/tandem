// Package testrun puts every repo of a change on its branch for testing, and
// back on its base afterwards, setting aside and restoring uncommitted work.
package testrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
)

// Session is a change being tested: the repos switched to its branch, and
// what to put back when testing ends.
type Session struct {
	Key     string    `json:"key"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	Started time.Time `json:"started"`
	Repos   []Repo    `json:"repos"`
	// Verdict is the result recorded on the ticket, before the repos go back.
	Verdict *Verdict `json:"verdict,omitempty"`
	Checks  []Check  `json:"checks,omitempty"`
	// Done is what repos that already went back were tested at, kept while
	// others stay under test for a retry.
	Done []Tested `json:"done,omitempty"`
}

// Check is one thing to try while testing, ticked once tried.
type Check struct {
	// Group is the section of the ticket the check came from, if any.
	Group string `json:"group,omitempty"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
}

// Verdict is the move a tester made on the ticket. Outcome is "passed",
// "failed" or "moved" (neither, such as on to another stage).
type Verdict struct {
	Name    string `json:"name"`
	To      string `json:"to"`
	Outcome string `json:"outcome"`
	Note    string `json:"note,omitempty"`
}

type Repo struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
	// Branch is the change's branch in this repo: the ticket key, or a name
	// starting with it such as DEV-12-fix-prices.
	Branch string `json:"branch,omitempty"`
	// Stash is the commit of the stash holding work set aside to switch.
	Stash string `json:"stash,omitempty"`
	// Earlier is a stash set aside by a change this repo was taken from, put
	// back after Stash.
	Earlier string `json:"earlier,omitempty"`
	// Left is the stash of changes another test left in the repo when this one
	// took it. It is never put back automatically: it isn't the tester's work.
	Left string `json:"left,omitempty"`
	// From is the branch checked out before testing, which End returns to;
	// empty means the repo's default branch.
	From string `json:"from,omitempty"`
	// Tested is the commit that was checked out when testing ended.
	Tested string `json:"tested,omitempty"`
	// Workspaces are the module directories, relative to Dir, where LinkGo
	// wrote a go.work; End removes them.
	Workspaces []string `json:"workspaces,omitempty"`
	// GoClean are module directories linked by a go.work whose go.mod and
	// go.sum matched HEAD then; End puts them back to HEAD.
	GoClean []string `json:"goClean,omitempty"`
}

// Record is a finished test, newest first in State.History. Result is the
// verdict's outcome, or "stopped" when there was none.
type Record struct {
	Key     string    `json:"key"`
	Title   string    `json:"title"`
	URL     string    `json:"url"`
	Result  string    `json:"result"`
	Verdict string    `json:"verdict,omitempty"`
	To      string    `json:"to,omitempty"`
	Note    string    `json:"note,omitempty"`
	Started time.Time `json:"started,omitzero"`
	At      time.Time `json:"at"`
	Checks  int       `json:"checks,omitempty"`
	Checked int       `json:"checked,omitempty"`
	Repos   []Tested  `json:"repos,omitempty"`
}

// Tested is the commit a repo was tested at.
type Tested struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	SHA    string `json:"sha"`
}

// tested records that repo t.Name was tested at t.SHA, replacing an older record.
func (s *Session) tested(t Tested) {
	s.Done = append(slices.DeleteFunc(s.Done, func(d Tested) bool { return d.Name == t.Name }), t)
}

// SameRepo reports whether two names are the same repo: GitHub and a clone's
// folder can spell one differently, as in Acme/Api and acme/api.
func SameRepo(a, b string) bool { return strings.EqualFold(a, b) }

// Release takes the repo named name out of s so another change can switch
// it: the commit tested is kept if s's branch was checked out, and s's go.work
// is undone. The repo comes back holding any work s set aside, for the taker
// to restore.
func Release(ctx context.Context, s *Session, name string) (Repo, error) {
	i := slices.IndexFunc(s.Repos, func(r Repo) bool { return SameRepo(r.Name, name) })
	if i < 0 {
		return Repo{}, fmt.Errorf("%s isn't under test for %s", name, s.Key)
	}
	r := s.Repos[i]
	if _, err := unlinkGo(ctx, r); err != nil {
		return r, err
	}
	if gitx.CurrentBranch(ctx, r.Dir) == r.branch(s.Key) {
		if sha, err := gitx.Run(ctx, r.Dir, "rev-parse", "HEAD"); err == nil {
			s.tested(Tested{Name: r.Name, Branch: r.branch(s.Key), SHA: sha})
		}
	}
	s.Repos = slices.Delete(s.Repos, i, i+1)
	r.Workspaces, r.GoClean = nil, nil
	return r, nil
}

// Record is the history entry for s, finished now.
func (s *Session) Record() Record {
	r := Record{Key: s.Key, Title: s.Title, URL: s.URL, Result: "stopped", Started: s.Started, At: time.Now().UTC(), Checks: len(s.Checks)}
	if s.Verdict != nil {
		r.Result, r.Verdict, r.To, r.Note = s.Verdict.Outcome, s.Verdict.Name, s.Verdict.To, s.Verdict.Note
	}
	for _, c := range s.Checks {
		if c.Done {
			r.Checked++
		}
	}
	r.Repos = slices.Clone(s.Done)
	for _, repo := range s.Repos {
		done := slices.ContainsFunc(r.Repos, func(t Tested) bool { return t.Name == repo.Name })
		if repo.Tested != "" && !done {
			r.Repos = append(r.Repos, Tested{Name: repo.Name, Branch: repo.branch(s.Key), SHA: repo.Tested})
		}
	}
	return r
}

// Last is the newest record for key, if any.
func (st State) Last(key string) *Record {
	for i := range st.History {
		if st.History[i].Key == key {
			return &st.History[i]
		}
	}
	return nil
}

type State struct {
	Sessions []*Session `json:"sessions"`
	// Current is the one session state files held before several changes
	// could be under test; Load moves it into Sessions.
	Current *Session `json:"current,omitempty"`
	History []Record `json:"history"`
}

// Session is the change keyed key under test, or nil.
func (st State) Session(key string) *Session {
	for _, s := range st.Sessions {
		if s.Key == key {
			return s
		}
	}
	return nil
}

const historyLimit = 50

// Store keeps State in one JSON file.
type Store struct {
	Path string
}

func (s Store) Load() (State, error) {
	var st State
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, fmt.Errorf("read %s: %w", s.Path, err)
	}
	if st.Current != nil {
		st.Sessions = append([]*Session{st.Current}, st.Sessions...)
		st.Current = nil
	}
	return st, nil
}

func (s Store) Save(st State) error {
	if len(st.History) > historyLimit {
		st.History = st.History[:historyLimit]
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return change.WriteFile(s.Path, append(data, '\n'))
}

// Target is a repo with the change's branch; Dir is empty when it isn't cloned,
// and Branch empty means the branch is named after the key.
type Target struct {
	Name   string
	Dir    string
	Branch string
}

// branch is r's branch for the change keyed key, for sessions saved before
// repos recorded their own.
func (r Repo) branch(key string) string {
	if r.Branch != "" {
		return r.Branch
	}
	return key
}

// Step is one repo's progress or outcome; Done is false while it's under way.
type Step struct {
	Repo    string `json:"repo"`
	Done    bool   `json:"done"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	SHA     string `json:"sha"`
	// Reason says why a repo couldn't go back, when it has a fix: "missing"
	// for a folder that's gone.
	Reason string `json:"reason,omitempty"`
}

type Options struct {
	// SetAside stashes uncommitted work instead of refusing to switch.
	SetAside bool
	// CloneRoot holds <owner>/<repo> clones made for repos not yet cloned; empty
	// refuses those repos.
	CloneRoot string
	Clone     func(ctx context.Context, repo, dir string) error
	OnStep    func(Step)
	// OnRepo is called, one call at a time, as each repo switches.
	OnRepo func(Repo)
}

// Begin switches every target to branch key, concurrently. The session holds
// the repos that switched; Steps say what happened to each.
func Begin(ctx context.Context, key, title, url string, targets []Target, o Options) (*Session, []Step) {
	if o.Clone == nil {
		o.Clone = gh.Clone
	}
	report := reporter(o.OnStep)
	switched := reporter(o.OnRepo)
	steps := make([]Step, len(targets))
	repos := make([]*Repo, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Go(func() {
			repos[i], steps[i] = begin(ctx, key, t, o, report)
			if repos[i] != nil {
				switched(*repos[i])
			}
			report(steps[i])
		})
	}
	wg.Wait()
	s := &Session{Key: key, Title: title, URL: url, Started: time.Now().UTC()}
	for _, r := range repos {
		if r != nil {
			s.Repos = append(s.Repos, *r)
		}
	}
	return s, steps
}

func begin(ctx context.Context, key string, t Target, o Options, report func(Step)) (*Repo, Step) {
	step := Step{Repo: t.Name, Done: true}
	fail := func(msg string) (*Repo, Step) {
		step.Message = msg
		return nil, step
	}
	r := Repo{Name: t.Name, Dir: t.Dir, Branch: t.Branch}
	branch := r.branch(key)
	var notes []string
	if r.Dir == "" {
		if o.CloneRoot == "" {
			return fail("not cloned on this machine")
		}
		r.Dir = filepath.Join(o.CloneRoot, filepath.FromSlash(t.Name))
		report(Step{Repo: t.Name, Message: "cloning into " + r.Dir + "…"})
		if err := o.Clone(ctx, t.Name, r.Dir); err != nil {
			return fail("cloning: " + core.FirstLine(err.Error()))
		}
		notes = append(notes, "cloned")
	} else {
		report(Step{Repo: t.Name, Message: "fetching…"})
		if err := gitx.Fetch(ctx, r.Dir); err != nil {
			return fail("fetching: " + core.FirstLine(err.Error()))
		}
		notes = append(notes, "fetched")
	}
	cur := gitx.CurrentBranch(ctx, r.Dir)
	// Switching away from a detached HEAD leaves its commits on no branch.
	if cur == "" {
		return fail("HEAD is detached: check out a branch, then try again")
	}
	if cur != branch {
		r.From = cur
	}
	// Already on branch, work is set aside only when asked, so it neither mixes into the test nor ends stashed as the test's.
	if dirty := uncommitted(ctx, r.Dir); dirty > 0 && (cur != branch || o.SetAside) {
		if !o.SetAside {
			return fail(fmt.Sprintf("%d uncommitted files: commit or set them aside first", dirty))
		}
		sha, err := stash(ctx, r.Dir, "tandem: set aside to test "+key)
		if err != nil {
			return fail("setting aside uncommitted work: " + core.FirstLine(err.Error()))
		}
		if r.Stash = sha; sha != "" {
			r.From = cur
			notes = append(notes, fmt.Sprintf("set aside %d uncommitted files", dirty))
		}
	}
	warning, err := switchTo(ctx, r.Dir, branch)
	if err != nil {
		msg := core.FirstLine(err.Error())
		// Its own context: the switch may have failed because ctx ran out.
		if r.Stash != "" {
			if rerr := restore(context.WithoutCancel(ctx), r.Dir, r.Stash); rerr != nil {
				msg += " · your uncommitted work is still in git stash: " + core.FirstLine(rerr.Error())
			}
		}
		return fail(msg)
	}
	notes = append(notes, "switched to "+branch)
	if warning != "" {
		notes = append(notes, warning)
	}
	step.OK, step.Message, step.SHA = true, strings.Join(notes, " · "), short(ctx, r.Dir, "HEAD")
	return &r, step
}

// switchTo checks out branch at origin's latest. A local branch with commits
// origin lacks is left as it is, with a warning.
func switchTo(ctx context.Context, dir, branch string) (string, error) {
	remote := gitx.RefExists(ctx, dir, "refs/remotes/origin/"+branch)
	if !gitx.RefExists(ctx, dir, "refs/heads/"+branch) {
		if !remote {
			return "", fmt.Errorf("no %s branch here or on origin", branch)
		}
		_, err := gitx.Run(ctx, dir, "switch", "--quiet", "-c", branch, "--track", "origin/"+branch)
		return "", err
	}
	if _, err := gitx.Run(ctx, dir, "switch", "--quiet", branch); err != nil {
		return "", err
	}
	if !remote {
		return "", nil
	}
	reset, err := catchUp(ctx, dir, branch)
	if err != nil {
		return "local " + branch + " has commits origin doesn't, so it was left as it is", nil
	}
	if reset {
		return "origin's " + branch + " was rewritten, so it was reset to it", nil
	}
	return "", nil
}

// catchUp brings the checked-out branch to origin's. When it can't
// fast-forward, it resets only if every commit origin lacks was once on origin
// itself: the branch was rebased or force-pushed there, not committed to here.
func catchUp(ctx context.Context, dir, branch string) (reset bool, err error) {
	remote := "origin/" + branch
	if _, err := gitx.Run(ctx, dir, "merge", "--ff-only", "--quiet", remote); err == nil {
		return false, nil
	}
	if !onlyOriginsCommits(ctx, dir, branch) {
		return false, fmt.Errorf("local %s has commits origin doesn't", branch)
	}
	if _, err := gitx.Run(ctx, dir, "reset", "--keep", "--quiet", remote); err != nil {
		return false, err
	}
	return true, nil
}

// onlyOriginsCommits reports whether HEAD holds no commit beyond what origin's
// branch has pointed at, by its remote-tracking reflog.
func onlyOriginsCommits(ctx context.Context, dir, branch string) bool {
	tips, err := gitx.Run(ctx, dir, "rev-list", "--walk-reflogs", "refs/remotes/origin/"+branch)
	if err != nil || tips == "" {
		return false
	}
	args := []string{"rev-list", "--count", "HEAD"}
	for t := range strings.SplitSeq(tips, "\n") {
		args = append(args, "^"+t)
	}
	n, err := gitx.Run(ctx, dir, args...)
	return err == nil && n == "0"
}

// RepoStatus is where a session's repo stands against origin.
type RepoStatus struct {
	Name     string `json:"name"`
	Branch   string `json:"branch"`
	OnBranch bool   `json:"onBranch"`
	Current  string `json:"current"`
	// Behind counts commits pushed to the branch since the checkout; New holds
	// the newest of their subjects.
	Behind int      `json:"behind"`
	New    []string `json:"new"`
	Dirty  int      `json:"dirty"`
	Error  string   `json:"error"`
}

// Status fetches every repo of s and compares it with origin's branch.
func Status(ctx context.Context, s *Session) []RepoStatus {
	out := make([]RepoStatus, len(s.Repos))
	var wg sync.WaitGroup
	for i, r := range s.Repos {
		wg.Go(func() {
			st := RepoStatus{Name: r.Name, New: []string{}}
			if err := gitx.Fetch(ctx, r.Dir); err != nil {
				st.Error = "fetching: " + core.FirstLine(err.Error())
			}
			branch := r.branch(s.Key)
			st.Branch = branch
			st.Current = gitx.CurrentBranch(ctx, r.Dir)
			st.OnBranch = st.Current == branch
			st.Dirty = uncommitted(ctx, r.Dir)
			if st.OnBranch && gitx.RefExists(ctx, r.Dir, "refs/remotes/origin/"+branch) {
				rng := "HEAD..origin/" + branch
				if n, err := gitx.Run(ctx, r.Dir, "rev-list", "--count", rng); err == nil {
					st.Behind, _ = strconv.Atoi(n)
				}
				if st.Behind > 0 {
					if log, err := gitx.Run(ctx, r.Dir, "log", "--format=%s", "-n", "5", rng); err == nil && log != "" {
						st.New = strings.Split(log, "\n")
					}
				}
			}
			out[i] = st
		})
	}
	wg.Wait()
	return out
}

// Pull brings every repo of s that is on the branch to origin's latest.
func Pull(ctx context.Context, s *Session) []Step {
	out := make([]Step, len(s.Repos))
	var wg sync.WaitGroup
	for i, r := range s.Repos {
		wg.Go(func() {
			st := Step{Repo: r.Name, Done: true}
			branch := r.branch(s.Key)
			switch {
			case gitx.CurrentBranch(ctx, r.Dir) != branch:
				st.Message = "not on " + branch + ", left alone"
			case gitx.Fetch(ctx, r.Dir) != nil:
				st.Message = "couldn't fetch"
			default:
				before := short(ctx, r.Dir, "HEAD")
				if reset, err := catchUp(ctx, r.Dir, branch); err != nil {
					st.Message = core.FirstLine(err.Error())
				} else {
					st.OK, st.SHA = true, short(ctx, r.Dir, "HEAD")
					switch {
					case reset:
						st.Message = "origin was rewritten, reset to " + st.SHA
					case st.SHA != before:
						st.Message = "pulled to " + st.SHA
					default:
						st.Message = "up to date"
					}
				}
			}
			out[i] = st
		})
	}
	wg.Wait()
	return out
}

// End puts every repo of s back on its base at origin's latest and restores
// work set aside. It returns the repos that couldn't go back, so a retry can
// pick them up.
func End(ctx context.Context, s *Session) ([]Step, []Repo) {
	steps := make([]Step, len(s.Repos))
	var wg sync.WaitGroup
	for i, r := range s.Repos {
		wg.Go(func() {
			if gitx.CurrentBranch(ctx, r.Dir) == r.branch(s.Key) {
				s.Repos[i].Tested, _ = gitx.Run(ctx, r.Dir, "rev-parse", "HEAD")
			}
			steps[i] = end(ctx, r, r.branch(s.Key))
		})
	}
	wg.Wait()
	var left []Repo
	for i, st := range steps {
		switch r := s.Repos[i]; {
		case !st.OK:
			left = append(left, r)
		case r.Tested != "":
			s.tested(Tested{Name: r.Name, Branch: r.branch(s.Key), SHA: r.Tested})
		}
	}
	return steps, left
}

func end(ctx context.Context, r Repo, branch string) (st Step) {
	st = Step{Repo: r.Name, Done: true}
	if _, err := os.Stat(r.Dir); errors.Is(err, fs.ErrNotExist) {
		st.Message, st.Reason = r.Dir+" no longer exists: forget it to finish", "missing"
		return st
	}
	// An earlier end that restored the work but stopped before the session was
	// saved (the app quit) left the repo back and its stash gone.
	if r.Stash != "" && gitx.CurrentBranch(ctx, r.Dir) != branch && !stashed(ctx, r.Dir, r.Stash) {
		st.OK, st.Message, st.SHA = true, "already back, with your uncommitted work", short(ctx, r.Dir, "HEAD")
		return st
	}
	// go.mod and go.sum that unlinkGo stashes don't count, but it waits for
	// this check so a repo that stays under test keeps its go.work.
	var putBack []string
	for _, d := range r.GoClean {
		for _, p := range gitx.GoManifests(d) {
			putBack = append(putBack, ":(exclude)"+p)
		}
	}
	// Changes made while testing may be the tester's own, so they're stashed, never thrown away.
	var leftover string
	if dirty := uncommitted(ctx, r.Dir, putBack...); dirty > 0 {
		sha, err := stash(ctx, r.Dir, "tandem: changes left after testing "+branch, append([]string{"."}, putBack...)...)
		if err != nil {
			st.Message = fmt.Sprintf("saving the %d changed files testing left: %s", dirty, core.FirstLine(err.Error()))
			return st
		}
		leftover = sha
	}
	if leftover != "" {
		defer func() {
			if !st.OK {
				st.Message += " · changes made while testing are saved in git stash at " + short(ctx, r.Dir, leftover)
			}
		}()
	}
	restored, err := unlinkGo(ctx, r)
	if err != nil {
		st.Message = "undoing the go.work Tandem wrote: " + core.FirstLine(err.Error())
		return st
	}
	var notes []string
	if len(restored) > 0 {
		notes = append(notes, "stashed go.mod/go.sum changes in "+strings.Join(restored, ", "))
	}
	gitx.Fetch(ctx, r.Dir)
	base, err := gitx.DefaultBase(ctx, r.Dir)
	if err != nil {
		st.Message = core.FirstLine(err.Error())
		return st
	}
	target := base.Branch
	// Work set aside on the tested branch itself goes back there.
	if r.From != "" && (r.From != branch || r.Stash != "") && gitx.RefExists(ctx, r.Dir, "refs/heads/"+r.From) {
		target = r.From
	}
	if err := gitx.Switch(ctx, r.Dir, target); err != nil {
		st.Message = core.FirstLine(err.Error())
		return st
	}
	notes = append([]string{"on " + target}, notes...)
	// Work goes back before the branch moves on: the stash was made against
	// what's checked out now, so it applies cleanly, and a catch-up that would
	// touch it is refused rather than conflicting.
	back := true
	for _, sha := range []string{r.Earlier, r.Stash} {
		if sha == "" {
			continue
		}
		if !back {
			notes = append(notes, "more set-aside work is still in git stash")
			break
		}
		if err := restore(ctx, r.Dir, sha); err != nil {
			back = false
			notes = append(notes, "your set-aside work is still in git stash: "+core.FirstLine(err.Error()))
		} else {
			notes = append(notes, "your uncommitted work is back")
		}
	}
	if r.Left != "" {
		notes = append(notes, "changes another test left are in git stash at "+short(ctx, r.Dir, r.Left))
	}
	if leftover != "" {
		notes = append(notes, "changes made while testing are saved in git stash at "+short(ctx, r.Dir, leftover))
	}
	if target == base.Branch && base.Ref != base.Branch {
		before := short(ctx, r.Dir, "HEAD")
		if _, err := gitx.Run(ctx, r.Dir, "merge", "--ff-only", "--quiet", base.Ref); err != nil {
			notes = append(notes, "local "+base.Branch+" wasn't updated, as it has its own commits or your work is in the way")
		} else if n, err := gitx.Run(ctx, r.Dir, "rev-list", "--count", before+"..HEAD"); err == nil && n != "0" {
			notes = append(notes, "pulled "+n+" new commits")
		}
	}
	st.OK, st.Message, st.SHA = true, strings.Join(notes, " · "), short(ctx, r.Dir, "HEAD")
	return st
}

// Forget drops repo name from s when its folder no longer exists, so testing
// can end without it.
func Forget(s *Session, name string) error {
	i := slices.IndexFunc(s.Repos, func(r Repo) bool { return SameRepo(r.Name, name) })
	if i < 0 {
		return fmt.Errorf("%s isn't under test for %s", name, s.Key)
	}
	if _, err := os.Stat(s.Repos[i].Dir); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is still at %s: go back to main instead", name, s.Repos[i].Dir)
	}
	s.Repos = slices.Delete(s.Repos, i, i+1)
	return nil
}

// Commit is one commit on a change's branch.
type Commit struct {
	SHA     string    `json:"sha"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

// Since lists the commits on origin's branch after sha, newest first, up to
// 20. It fetches first.
func Since(ctx context.Context, dir, branch, sha string) ([]Commit, error) {
	if err := gitx.Fetch(ctx, dir); err != nil {
		return nil, err
	}
	if _, err := gitx.Run(ctx, dir, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return nil, errors.New("the branch was rewritten since your last test")
	}
	log, err := gitx.Run(ctx, dir, "log", "--format=%h%x09%ct%x09%s", "-n", "20", sha+"..origin/"+branch)
	if err != nil {
		return nil, err
	}
	out := []Commit{}
	for line := range strings.SplitSeq(log, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		unix, _ := strconv.ParseInt(parts[1], 10, 64)
		out = append(out, Commit{SHA: parts[0], At: time.Unix(unix, 0).UTC(), Subject: parts[2]})
	}
	return out, nil
}

// uncommitted counts changed tracked files, leaving out exclude pathspecs.
func uncommitted(ctx context.Context, dir string, exclude ...string) int {
	args := []string{"status", "--porcelain", "--untracked-files=no"}
	if len(exclude) > 0 {
		args = append(append(args, "--", "."), exclude...)
	}
	out, err := gitx.Run(ctx, dir, args...)
	if err != nil || out == "" {
		return 0
	}
	return strings.Count(out, "\n") + 1
}

// stash sets aside uncommitted work, returning the stash's commit, or "" when
// git saved nothing (as with only a dirty submodule) and exited 0 anyway.
func stash(ctx context.Context, dir, message string, paths ...string) (string, error) {
	before, _ := gitx.Run(ctx, dir, "rev-parse", "--verify", "-q", "refs/stash")
	args := []string{"stash", "push", "--quiet", "-m", message}
	if len(paths) > 0 {
		args = append(append(args, "--"), paths...)
	}
	if _, err := gitx.Run(ctx, dir, args...); err != nil {
		return "", err
	}
	if after, _ := gitx.Run(ctx, dir, "rev-parse", "--verify", "-q", "refs/stash"); after != before {
		return after, nil
	}
	return "", nil
}

// stashed reports whether the stash whose commit is sha is still in the list.
func stashed(ctx context.Context, dir, sha string) bool {
	list, err := gitx.Run(ctx, dir, "stash", "list", "--format=%H")
	return err != nil || slices.Contains(strings.Split(list, "\n"), sha)
}

// restore pops the stash whose commit is sha, wherever later stashes have
// pushed it in the list.
func restore(ctx context.Context, dir, sha string) error {
	list, err := gitx.Run(ctx, dir, "stash", "list", "--format=%H")
	if err != nil {
		return err
	}
	for i, h := range strings.Split(list, "\n") {
		if h == sha {
			_, err := gitx.Run(ctx, dir, "stash", "pop", "--quiet", "stash@{"+strconv.Itoa(i)+"}")
			return err
		}
	}
	return errors.New("the stash is gone")
}

func short(ctx context.Context, dir, ref string) string {
	out, _ := gitx.Run(ctx, dir, "rev-parse", "--short", ref)
	return out
}

// reporter serialises a possibly nil callback for concurrent callers.
func reporter[T any](fn func(T)) func(T) {
	var mu sync.Mutex
	return func(s T) {
		if fn == nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		fn(s)
	}
}
