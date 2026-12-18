package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/jira"
	"github.com/jonezzyboy/tandem/internal/testrun"
)

func TestOutcomeOf(t *testing.T) {
	cases := map[jira.Transition]string{
		{Name: "Confirmed", To: "Done", ToCategory: "done"}:                      "passed",
		{Name: "All Good", To: "Resolved", ToCategory: "done"}:                   "passed",
		{Name: "Fix Failed", To: "Failed Test", ToCategory: "indeterminate"}:     "failed",
		{Name: "Require Change", To: "Failed Test", ToCategory: "indeterminate"}: "failed",
		{Name: "Cancel", To: "Rejected", ToCategory: "done"}:                     "failed",
		{Name: "Deliver", To: "Ready for delivery", ToCategory: "indeterminate"}: "moved",
	}
	for tr, want := range cases {
		if got := outcomeOf(tr); got != want {
			t.Errorf("outcomeOf(%s → %s) = %s, want %s", tr.Name, tr.To, got, want)
		}
	}
}

func TestTesterStatusesDedupe(t *testing.T) {
	s := normalize(Settings{Tester: TesterSettings{Statuses: []string{" Signoff ", "Confirm Fix", "Signoff", ""}}})
	if !slices.Equal(s.Tester.Statuses, []string{"Signoff", "Confirm Fix"}) {
		t.Errorf("statuses = %q", s.Tester.Statuses)
	}
	if s := normalize(Settings{}); s.Tester.Statuses == nil {
		t.Error("statuses nil, want empty")
	}
}

func TestPRsForMatchesBranchOrTitle(t *testing.T) {
	all := []gh.OpenPR{
		{Repo: "a/x", Number: 1, Branch: "DEV-12", CI: "SUCCESS"},
		{Repo: "a/y", Number: 2, Branch: "DEV-12-price-fix", CI: "FAILURE"},
		{Repo: "a/z", Number: 3, Branch: "feature/dev-12", CI: "PENDING"},
		{Repo: "a/w", Number: 4, Branch: "prices", Title: "DEV-12 Fix prices"},
		{Repo: "a/v", Number: 5, Branch: "DEV-120", Title: "DEV-120 other"},
		{Repo: "a/u", Number: 6, Branch: "XDEV-12"},
	}
	got := prsFor(all, "DEV-12")
	var nums []int
	for _, p := range got {
		nums = append(nums, p.Number)
	}
	if !slices.Equal(nums, []int{4, 1, 2, 3}) {
		t.Fatalf("matched %v", nums)
	}
	if got[1].Pass != 1 || got[2].Fail != 1 || got[3].Pending != 1 || got[2].Branch != "DEV-12-price-fix" {
		t.Errorf("prs = %+v", got)
	}
}

func TestPRsForPrefersExactBranchPerRepo(t *testing.T) {
	all := []gh.OpenPR{
		{Repo: "a/x", Number: 1, Branch: "prices", Title: "DEV-12 Fix prices"},
		{Repo: "a/x", Number: 2, Branch: "feature/DEV-12"},
		{Repo: "a/x", Number: 3, Branch: "dev-12"},
		{Repo: "a/y", Number: 4, Branch: "other", Title: "DEV-12 other"},
		{Repo: "a/y", Number: 5, Branch: "DEV-12-fix"},
	}
	var nums []int
	for _, p := range prsFor(all, "DEV-12") {
		nums = append(nums, p.Number)
	}
	if !slices.Equal(nums, []int{3, 2, 1, 5, 4}) {
		t.Errorf("order %v", nums)
	}
}

func TestChecklist(t *testing.T) {
	texts := func(cs []testrun.Check) (out []string) {
		for _, c := range cs {
			out = append(out, c.Group+"|"+c.Text)
		}
		return out
	}
	desc := "Show token expiry.\n\n• Context only\n\nAcceptance criteria\n\n• Shows MM/YY\n   • nested detail\n• Expired badge\n\nNotes\n\n• not a check\n"
	if got := texts(checklist(desc)); !slices.Equal(got, []string{"|Shows MM/YY", "|Expired badge"}) {
		t.Errorf("under heading = %q", got)
	}
	// Lists introduced by a sentence each keep it, shortened, as their section.
	desc = "We need an in-app flow.\nFor the main order form page we will need to consider...\n\n• Features\n• Purchase button\n\n" +
		"For the Term Upgrade, Addon, Upsell Pages we will need to concider…\n\n• Features\n\nFor development\n\n• Separate tab\n"
	want := []string{"Main order form page|Features", "Main order form page|Purchase button", "Term Upgrade, Addon, Upsell Pages|Features", "Development|Separate tab"}
	if got := texts(checklist(desc)); !slices.Equal(got, want) {
		t.Errorf("sections = %q", got)
	}
	if got := texts(checklist("1. First\n2. Second\n- [ ] Third\n")); !slices.Equal(got, []string{"|First", "|Second", "|Third"}) {
		t.Errorf("no lead-in = %q", got)
	}
	if got := texts(checklist("For éclair page\n\n• Item\n")); !slices.Equal(got, []string{"Éclair page|Item"}) {
		t.Errorf("multi-byte section = %q", got)
	}
	if got := checklist("Just prose."); got == nil || len(got) != 0 {
		t.Errorf("prose = %#v", got)
	}
}

func TestVerdictComment(t *testing.T) {
	checks := []testrun.Check{{Text: "MM/YY", Done: true}, {Group: "Confirmation", Text: "badge"}}
	want := "Badge wrong.\n\nChecked:\n[x] MM/YY\n\nConfirmation:\n[ ] badge"
	if got := verdictComment(" Badge wrong. ", checks); got != want {
		t.Errorf("comment = %q", got)
	}
	if got := verdictComment("  ", nil); got != "" {
		t.Errorf("empty comment = %q", got)
	}
}

func TestWaitBuildsWaitsAndFailsWithDependency(t *testing.T) {
	lib := &runningBuild{name: "@acme/ui", done: make(chan struct{})}
	go func() {
		time.Sleep(20 * time.Millisecond)
		close(lib.done)
	}()
	var lines []string
	err := waitBuilds(context.Background(), []*runningBuild{lib}, func(l string) { lines = append(lines, l) })
	if err == nil || !strings.Contains(err.Error(), "@acme/ui failed") || lines[0] != "waiting for @acme/ui to build" {
		t.Errorf("err %v, lines %q", err, lines)
	}
	lib.ok = true
	if err := waitBuilds(context.Background(), []*runningBuild{lib}, func(string) {}); err != nil {
		t.Error(err)
	}
}

func TestRepoBuildsAreTheOtherBuildsInThatRepo(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	root, lib, web := &runningBuild{}, &runningBuild{name: "@acme/ui"}, &runningBuild{}
	a.builds["acme/api\x00."], a.builds["acme/api\x00ui"], a.builds["acme/web\x00."] = root, lib, web
	got := a.repoBuilds("Acme/API", []*runningBuild{lib})
	if len(got) != 1 || got[0] != root {
		t.Errorf("repoBuilds = %v, want only the root build", got)
	}
}

func TestAlsoBuildAddsOtherReposWhenUnderTest(t *testing.T) {
	s := normalize(Settings{Tester: TesterSettings{AlsoBuild: []AlsoBuild{
		{When: " acme/ui ", Build: "acme/console/static/"},
		{When: "acme/ui", Build: "acme/console/static"},
		{When: "ui", Build: "acme/console"},
		{When: "acme/api", Build: "acme/console"},
	}}})
	if len(s.Tester.AlsoBuild) != 2 || s.Tester.AlsoBuild[0] != (AlsoBuild{"acme/ui", "acme/console/static"}) {
		t.Fatalf("normalized = %+v", s.Tester.AlsoBuild)
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "acme/console/.git"), 0o755)
	s.Roots = []string{root}
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.settings = s

	repos := []testrun.Repo{{Name: "acme/ui", Dir: "/x/ui"}}
	if got := a.alsoBuilds(repos); len(got) != 1 || got[0].Repo != "acme/console" || got[0].Dir != "static" {
		t.Errorf("alsoBuilds = %+v", got)
	}
	if dir, err := a.buildRoot(repos, "acme/console"); err != nil || dir != filepath.Join(root, "acme/console") {
		t.Errorf("console root = %q, %v", dir, err)
	}
	if _, err := a.buildRoot([]testrun.Repo{{Name: "acme/web"}}, "acme/console"); err == nil {
		t.Error("console builds without acme/ui under test")
	}
}

// testerFixture is an app with root holding a tester's clone of acme/api,
// whose origin has DEV-1 and DEV-2 branches.
func testerFixture(t *testing.T) (*App, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
	origin, dev, root := filepath.Join(base, "api.git"), filepath.Join(base, "dev"), filepath.Join(base, "code")
	api := filepath.Join(root, "acme", "api")
	sh(t, base, "git", "init", "--quiet", "--bare", "-b", "main", origin)
	sh(t, base, "git", "clone", "--quiet", origin, dev)
	put(t, filepath.Join(dev, "app.txt"), "v1\n", 0o644)
	sh(t, dev, "git", "add", ".")
	sh(t, dev, "git", "commit", "--quiet", "-m", "init")
	sh(t, dev, "git", "push", "--quiet", "origin", "main")
	for _, b := range []string{"DEV-1", "DEV-2"} {
		sh(t, dev, "git", "switch", "--quiet", "-c", b, "main")
		put(t, filepath.Join(dev, b+".txt"), b, 0o644)
		sh(t, dev, "git", "add", ".")
		sh(t, dev, "git", "commit", "--quiet", "-m", b)
		sh(t, dev, "git", "push", "--quiet", "-u", "origin", b)
	}
	sh(t, base, "git", "clone", "--quiet", origin, api)

	a := NewApp(change.Store{Home: filepath.Join(base, "home")}, []string{root})
	a.ctx = context.Background()
	a.emit = func(string, any) {}
	return a, api
}

func startTesting(t *testing.T, a *App, key string) []testrun.Step {
	t.Helper()
	steps, err := a.TesterStart(TestStartRequest{Key: key, Repos: []StartRepo{{Name: "acme/api", Branch: key}}, SetAside: true})
	if err != nil || len(steps) != 1 || !steps[0].OK {
		t.Fatalf("start %s: %+v %v", key, steps, err)
	}
	return steps
}

func TestTesterTakeoverReturnsTheRepoToTheTestersBranchWithTheirWork(t *testing.T) {
	a, api := testerFixture(t)
	sh(t, api, "git", "switch", "--quiet", "-c", "mine")
	put(t, filepath.Join(api, "app.txt"), "mine\n", 0o644)
	startTesting(t, a, "DEV-1")
	put(t, filepath.Join(api, "DEV-1.txt"), "left by testing\n", 0o644)
	startTesting(t, a, "DEV-2")
	for _, key := range []string{"DEV-2", "DEV-1"} {
		if fin, err := a.TesterFinish(key); err != nil || !fin.Done {
			t.Fatalf("finish %s: %+v %v", key, fin, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(api, "app.txt")); string(got) != "mine\n" || sh(t, api, "git", "branch", "--show-current") != "mine" {
		t.Errorf("app.txt %q on %s", got, sh(t, api, "git", "branch", "--show-current"))
	}
	// What testing DEV-1 left stays in the stash, off the tester's branch.
	if status := sh(t, api, "git", "status", "--porcelain"); strings.Contains(status, "DEV-1.txt") || strings.Contains(status, "U ") {
		t.Errorf("status after both:\n%s", status)
	}
	if list := sh(t, api, "git", "stash", "list"); list == "" {
		t.Error("DEV-1's leftovers aren't in git stash")
	}
}

func TestTesterStartTakesARepoFromAnotherChange(t *testing.T) {
	a, api := testerFixture(t)
	start := func(key string) []testrun.Step {
		t.Helper()
		steps, err := a.TesterStart(TestStartRequest{Key: key, Repos: []StartRepo{{Name: "acme/api", Branch: key}}, SetAside: true})
		if err != nil || len(steps) != 1 || !steps[0].OK {
			t.Fatalf("start %s: %+v %v", key, steps, err)
		}
		return steps
	}
	put(t, filepath.Join(api, "app.txt"), "mine\n", 0o644)
	start("DEV-1")
	if steps := start("DEV-2"); !strings.Contains(steps[0].Message, "taken from DEV-1") {
		t.Errorf("step %q", steps[0].Message)
	}
	st, _ := a.TesterState()
	one, two := st.Session("DEV-1"), st.Session("DEV-2")
	if one == nil || two == nil || len(one.Repos) != 0 || len(one.Done) != 1 || two.Repos[0].Stash == "" {
		t.Fatalf("sessions %+v %+v", one, two)
	}
	if h := holder(st, "DEV-1", "acme/api"); h == nil || h.Key != "DEV-2" {
		t.Errorf("holder = %+v", h)
	}

	if fin, err := a.TesterFinish("DEV-2"); err != nil || !fin.Done {
		t.Fatalf("finish DEV-2: %+v %v", fin, err)
	}
	if got, _ := os.ReadFile(filepath.Join(api, "app.txt")); string(got) != "mine\n" || sh(t, api, "git", "branch", "--show-current") != "main" {
		t.Errorf("after DEV-2: app.txt %q", got)
	}
	// A shares file that can't be written mustn't keep the finished session, whose stash is already restored.
	os.Remove(filepath.Join(a.store.Home, sharesFile))
	put(t, filepath.Join(a.store.Home, sharesFile, "block"), "", 0o644)
	if fin, err := a.TesterFinish("DEV-1"); err == nil || !fin.Done {
		t.Fatalf("finish DEV-1 with an unwritable shares file: %+v %v", fin, err)
	}
	if st, _ := a.TesterState(); len(st.Sessions) != 0 || len(st.History) != 2 || len(st.Last("DEV-1").Repos) != 1 {
		t.Errorf("state after both: %+v", st)
	}
}

func TestTesterTakeoverSavesTheTakenRepoAsItSwitches(t *testing.T) {
	a, api := testerFixture(t)
	sh(t, api, "git", "switch", "--quiet", "-c", "mine")
	put(t, filepath.Join(api, "app.txt"), "mine\n", 0o644)
	startTesting(t, a, "DEV-1")
	st, _ := a.TesterState()
	want := st.Session("DEV-1").Repos[0]
	var saved *testrun.Session
	a.emit = func(event string, v any) {
		if step, ok := v.(testrun.Step); ok && event == "tester-step" && step.Done && saved == nil {
			st, _ := a.testStore().Load()
			saved = st.Session("DEV-2")
		}
	}
	startTesting(t, a, "DEV-2")
	if saved == nil || len(saved.Repos) != 1 {
		t.Fatalf("saved mid-start: %+v", saved)
	}
	if r := saved.Repos[0]; r.From != "mine" || r.Stash != want.Stash || r.Stash == "" {
		t.Errorf("saved repo %+v, want From mine and stash %s", r, want.Stash)
	}
}

func TestMergedPRsSearchesNothingWithoutOwners(t *testing.T) {
	bin := t.TempDir()
	called := filepath.Join(bin, "called")
	put(t, filepath.Join(bin, "gh"), "#!/bin/sh\ntouch "+called+"\necho '[]'\n", 0o755)
	t.Setenv("PATH", bin)
	a := NewApp(change.Store{Home: t.TempDir()}, []string{t.TempDir()})
	if got := a.mergedPRs(context.Background(), "DEV-1"); got != nil {
		t.Errorf("mergedPRs = %+v", got)
	}
	if _, err := os.Stat(called); err == nil {
		t.Error("gh search ran with no owners")
	}
}

func TestTesterStartTakesARepoSpelledDifferently(t *testing.T) {
	a, _ := testerFixture(t)
	startTesting(t, a, "DEV-1")
	steps, err := a.TesterStart(TestStartRequest{Key: "DEV-2", Repos: []StartRepo{{Name: "Acme/Api", Branch: "DEV-2"}}, SetAside: true})
	if err != nil || len(steps) != 1 || !strings.Contains(steps[0].Message, "taken from DEV-1") {
		t.Fatalf("start DEV-2: %+v %v", steps, err)
	}
	if st, _ := a.TesterState(); len(st.Session("DEV-1").Repos) != 0 {
		t.Errorf("DEV-1 still holds %+v", st.Session("DEV-1").Repos)
	}
}

func TestTesterRestartKeepsWhatTheRepoGoesBackTo(t *testing.T) {
	a, api := testerFixture(t)
	sh(t, api, "git", "switch", "--quiet", "-c", "mine")
	put(t, filepath.Join(api, "app.txt"), "mine\n", 0o644)
	startTesting(t, a, "DEV-1")
	startTesting(t, a, "DEV-1")
	if fin, err := a.TesterFinish("DEV-1"); err != nil || !fin.Done {
		t.Fatalf("finish: %+v %v", fin, err)
	}
	if got, _ := os.ReadFile(filepath.Join(api, "app.txt")); string(got) != "mine\n" || sh(t, api, "git", "branch", "--show-current") != "mine" {
		t.Errorf("app.txt %q on %s", got, sh(t, api, "git", "branch", "--show-current"))
	}
}

func TestStopBuildsWaitsForOnlyThatRepo(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	fake := func() *runningBuild {
		b := &runningBuild{done: make(chan struct{})}
		b.cancel = sync.OnceFunc(func() { close(b.done) })
		return b
	}
	api, web := fake(), fake()
	a.builds["acme/api\x00ui"], a.builds["acme/web\x00ui"] = api, web
	a.stopBuilds("acme/api")
	select {
	case <-api.done:
	default:
		t.Error("acme/api's build still running")
	}
	select {
	case <-web.done:
		t.Error("acme/web's build was stopped too")
	default:
	}
}

func TestAlsoBuildMatchesReposWhateverTheirCase(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.settings.Tester.AlsoBuild = []AlsoBuild{{When: "acme/ui", Build: "acme/console/static"}}
	repos := []testrun.Repo{{Name: "Acme/UI", Dir: "/x/ui"}}
	if got := a.alsoBuilds(repos); len(got) != 1 || got[0].Repo != "acme/console" {
		t.Errorf("alsoBuilds = %+v", got)
	}
	if dir, err := a.buildRoot(repos, "acme/ui"); err != nil || dir != "/x/ui" {
		t.Errorf("ui root = %q, %v", dir, err)
	}
	b := &runningBuild{done: make(chan struct{})}
	b.cancel = sync.OnceFunc(func() { close(b.done) })
	a.builds["Acme/UI\x00static"] = b
	a.stopBuilds("acme/ui")
	select {
	case <-b.done:
	default:
		t.Error("Acme/UI's build still running")
	}
}

func TestTesterPullStopsBuildsFirst(t *testing.T) {
	a, _ := testerFixture(t)
	startTesting(t, a, "DEV-1")
	b := &runningBuild{done: make(chan struct{})}
	b.cancel = sync.OnceFunc(func() { close(b.done) })
	a.builds["acme/api\x00ui"] = b
	if _, err := a.TesterPull("DEV-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.done:
	default:
		t.Error("build still running after pull")
	}
}

func TestSaveTakingKeepsUnswitchedReposWithTheirOldSession(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	old := &testrun.Session{Key: "DEV-1"}
	st := testrun.State{Sessions: []*testrun.Session{old, {Key: "DEV-2", Repos: []testrun.Repo{{Name: "acme/web"}}}}}
	released := map[string]taken{
		"acme/api": {old, testrun.Repo{Name: "acme/api", Stash: "abc"}},
		"acme/web": {old, testrun.Repo{Name: "acme/web"}},
	}
	if err := a.saveTaking(st, released, map[string]bool{"acme/web": true}); err != nil {
		t.Fatal(err)
	}
	saved, _ := a.testStore().Load()
	if s := saved.Session("DEV-1"); s == nil || len(s.Repos) != 1 || s.Repos[0].Stash != "abc" {
		t.Errorf("DEV-1 on disk = %+v, want acme/api back with its stash", s)
	}
	if len(old.Repos) != 0 {
		t.Errorf("in memory DEV-1 kept %+v", old.Repos)
	}
}
