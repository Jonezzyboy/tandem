package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/triage"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// fakeGH serves <repo>.json from FAKE_GH_DIR, or <repo>.<selector>.json when
// that exists, with __HEAD__ replaced by the
// branch's pushed commit, and "merges" by rewriting that file, refusing as
// GitHub does when --match-head-commit isn't that commit. A rerun swaps in
// <repo>.json.rerun, one view late when <repo>.json.lag exists.
const fakeGH = `#!/bin/sh
repo=$(basename "$PWD")
f="$FAKE_GH_DIR/$repo.json"
[ -f "$FAKE_GH_DIR/$repo.$3.json" ] && f="$FAKE_GH_DIR/$repo.$3.json"
head=$(git for-each-ref --format='%(objectname) %(refname:lstrip=3)' refs/remotes/origin | awk '$2 != "main" && $2 != "HEAD" { print $1; exit }')
case "$1 $2" in
"pr view")
  [ -f "$f" ] || { echo "no pull requests found for branch" >&2; exit 1; }
  sed "s/__HEAD__/$head/" "$f"
  if [ -f "$f.later" ]; then mv "$f.later" "$f"; fi ;;
"pr merge")
  case " $* " in *" --match-head-commit $head "*) ;; *) echo "head branch was modified" >&2; exit 1 ;; esac
  echo "$repo" >> "$FAKE_GH_DIR/merged"
  sha=$(git rev-parse @{u})
  sed -e 's/"state":"OPEN"/"state":"MERGED"/' -e "s/\"mergeCommit\":null/\"mergeCommit\":{\"oid\":\"$sha\"}/" "$f" > "$f.tmp" && mv "$f.tmp" "$f" ;;
"stack link")
  echo "$repo $*" >> "$FAKE_GH_DIR/linked" ;;
"pr edit")
  if [ "$4" = --base ] && [ -f "$FAKE_GH_DIR/edit-base.fail" ]; then echo "Cannot change the base branch because the pull request is part of a stack." >&2; exit 1; fi
  echo "$repo $*" >> "$FAKE_GH_DIR/edited"
  if [ "$4" = --body-file ]; then cat > "$FAKE_GH_DIR/$repo.body"; fi ;;
"pr ready")
  echo "$repo $*" >> "$FAKE_GH_DIR/readied" ;;
"run view")
  echo "--- FAIL: TestThing (30.00s) timeout" ;;
"run rerun")
  echo "$repo $3" >> "$FAKE_GH_DIR/rerun"
  if [ -f "$f.lag" ]; then mv "$f.rerun" "$f.later"; else [ -f "$f.rerun" ] && mv "$f.rerun" "$f"; fi ;;
*) echo "unexpected gh $*" >&2; exit 1 ;;
esac
`

// fakeGo stands in for the module fetch a real pin needs: go get mod@rev
// requires mod at a pseudo-version of rev and records the call as a comment.
const fakeGo = `#!/bin/sh
[ "$1" = get ] || { echo "unexpected go $*" >&2; exit 1; }
mod=${2%@*}
rev=$(echo "${2#*@}" | cut -c1-12)
sed "s#^require $mod .*#require $mod v0.0.0-20260101000000-$rev#" go.mod > go.mod.tmp && mv go.mod.tmp go.mod
grep -q "// pinned $2" go.mod || echo "// pinned $2" >> go.mod
`

type fixture struct {
	t     *testing.T
	root  string
	ghDir string
	store change.Store
}

func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	base := t.TempDir()
	f := &fixture{t: t, root: filepath.Join(base, "code"), ghDir: filepath.Join(base, "gh")}
	f.store = change.Store{Home: filepath.Join(f.root, ".tandem")}
	bin := filepath.Join(base, "bin")
	write(t, filepath.Join(bin, "gh"), fakeGH, 0o755)
	write(t, filepath.Join(bin, "go"), fakeGo, 0o755)
	if err := os.MkdirAll(f.ghDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_DIR", f.ghDir)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "Test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
	return f
}

func (f *fixture) repo(name, gomod string) workspace.Repo {
	dir := filepath.Join(f.root, "acme", name)
	bare := filepath.Join(f.root, "..", "origins", name+".git")
	run(f.t, filepath.Dir(f.root), "git", "init", "--quiet", "--bare", "-b", "main", bare)
	run(f.t, filepath.Dir(f.root), "git", "init", "--quiet", "-b", "main", dir)
	write(f.t, filepath.Join(dir, "go.mod"), gomod, 0o644)
	run(f.t, dir, "git", "add", ".")
	run(f.t, dir, "git", "commit", "--quiet", "-m", "init")
	run(f.t, dir, "git", "remote", "add", "origin", bare)
	run(f.t, dir, "git", "push", "--quiet", "-u", "origin", "main")
	run(f.t, dir, "git", "remote", "set-head", "origin", "main")
	return workspace.Repo{Name: "acme/" + name, Path: dir}
}

// change starts DEV-1 over proto and api (api requires proto) with one pushed
// commit on each leg.
func (f *fixture) change() *change.Change {
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	api := f.repo("api", "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\n")
	c, results, err := Start(context.Background(), f.store, "DEV-1", "Retries", []workspace.Repo{proto, api}, StartOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, r := range results {
		if r.Err != nil {
			f.t.Fatal(r.Err)
		}
	}
	for _, l := range c.Legs {
		f.commit(l, "work.txt", "work")
		run(f.t, l.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1")
	}
	return c
}

func (f *fixture) commit(l change.Leg, file, data string) {
	write(f.t, filepath.Join(l.Dir(), file), data, 0o644)
	run(f.t, l.Dir(), "git", "add", ".")
	run(f.t, l.Dir(), "git", "commit", "--quiet", "-m", "change "+file)
}

func (f *fixture) pr(repo string, number int, state, review string, checks string) {
	json := fmt.Sprintf(`{"number":%d,"url":"https://github.com/acme/%s/pull/%d","state":"%s","body":"","isDraft":false,"reviewDecision":"%s","headRefOid":"__HEAD__","statusCheckRollup":[%s],"mergeCommit":null}`,
		number, repo, number, state, review, checks)
	write(f.t, filepath.Join(f.ghDir, repo+".json"), json, 0o644)
}

// mergedPR records repo's PR as merged at sha.
func (f *fixture) mergedPR(repo string, number int, sha string) {
	json := fmt.Sprintf(`{"number":%d,"url":"https://github.com/acme/%s/pull/%d","state":"MERGED","body":"","isDraft":false,"reviewDecision":"APPROVED","headRefOid":"__HEAD__","statusCheckRollup":[],"mergeCommit":{"oid":"%s"}}`,
		number, repo, number, sha)
	write(f.t, filepath.Join(f.ghDir, repo+".json"), json, 0o644)
}

const (
	green     = `{"name":"test","status":"COMPLETED","conclusion":"SUCCESS"}`
	red       = `{"name":"test","status":"COMPLETED","conclusion":"FAILURE"}`
	redAction = `{"name":"test","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/acme/api/actions/runs/77/job/88"}`
)

// passOnRerun makes gh run rerun swap repo's PR checks to green.
func (f *fixture) passOnRerun(repo string) {
	pr, _ := os.ReadFile(filepath.Join(f.ghDir, repo+".json"))
	write(f.t, filepath.Join(f.ghDir, repo+".json.rerun"), strings.Replace(string(pr), redAction, green, 1), 0o644)
}

type fakeTriage struct {
	verdict triage.Verdict
	seen    []triage.Failure
}

func (ft *fakeTriage) Classify(_ context.Context, f triage.Failure) (triage.Verdict, error) {
	ft.seen = append(ft.seen, f)
	return ft.verdict, nil
}

func fastTrain(events *[]TrainEvent) TrainOptions {
	return TrainOptions{
		Poll: 5 * time.Millisecond, Settle: 20 * time.Millisecond,
		CheckTimeout: 2 * time.Second, MergeTimeout: 2 * time.Second,
		OnEvent: func(e TrainEvent) { *events = append(*events, e) },
	}
}

func TestTrainMergesInOrderAndPinsDownstream(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "", green)
	g, err := BuildGraph(c)
	if err != nil {
		t.Fatal(err)
	}

	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err != nil {
		t.Fatalf("train: %v\nevents: %+v", err, events)
	}
	merged, _ := os.ReadFile(filepath.Join(f.ghDir, "merged"))
	if string(merged) != "proto\napi\n" {
		t.Errorf("merge order = %q", merged)
	}

	api, _ := c.Leg("api")
	protoSHA := run(t, filepath.Join(f.root, "..", "origins", "proto.git"), "git", "rev-parse", "DEV-1")
	gomod, _ := os.ReadFile(filepath.Join(api.Dir(), "go.mod"))
	if !strings.Contains(string(gomod), "// pinned example.com/proto@"+protoSHA) {
		t.Errorf("api go.mod not pinned to proto's merge commit %s:\n%s", protoSHA, gomod)
	}
	if msg := run(t, api.Dir(), "git", "log", "-1", "--format=%s"); !strings.HasPrefix(msg, "Pin example.com/proto to merged ") {
		t.Errorf("pin commit message = %q", msg)
	}
	if run(t, api.Dir(), "git", "rev-parse", "HEAD") != run(t, api.Dir(), "git", "rev-parse", "@{u}") {
		t.Error("pin commit was not pushed")
	}
	if last := events[len(events)-1]; last.Phase != "done" {
		t.Errorf("last event = %+v", last)
	}

	// A second run finds everything merged and changes nothing.
	events = nil
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err != nil {
		t.Fatal(err)
	}
	merged, _ = os.ReadFile(filepath.Join(f.ghDir, "merged"))
	if string(merged) != "proto\napi\n" {
		t.Errorf("rerun merged again: %q", merged)
	}
}

func TestTrainPushesALegPinnedToTwoUpstreamsOnce(t *testing.T) {
	f := newFixture(t)
	repos := []workspace.Repo{
		f.repo("proto", "module example.com/proto\n\ngo 1.26\n"),
		f.repo("lib", "module example.com/lib\n\ngo 1.26\n"),
		f.repo("api", "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\nrequire example.com/lib v1.0.0\n"),
	}
	c, _, err := Start(context.Background(), f.store, "DEV-1", "Retries", repos, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range c.Legs {
		f.commit(l, "work.txt", "work")
		run(t, l.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1")
	}
	pushes := filepath.Join(f.ghDir, "api.pushes")
	write(t, filepath.Join(f.root, "..", "origins", "api.git", "hooks", "post-receive"), "#!/bin/sh\necho push >> "+pushes+"\n", 0o755)
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("lib", 2, "OPEN", "APPROVED", green)
	f.pr("api", 3, "OPEN", "APPROVED", green)
	g, err := BuildGraph(c)
	if err != nil {
		t.Fatal(err)
	}
	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err != nil {
		t.Fatalf("train: %v\nevents: %+v", err, events)
	}
	if got, _ := os.ReadFile(pushes); string(got) != "push\n" {
		t.Errorf("api pushed %d times, want once", strings.Count(string(got), "push"))
	}
	api, _ := c.Leg("api")
	if gomod := run(t, api.Dir(), "git", "show", "origin/DEV-1:go.mod"); strings.Count(gomod, "// pinned") != 2 {
		t.Errorf("pushed go.mod lacks both pins:\n%s", gomod)
	}
}

func TestTrainStopsWhenPinnedLegFailsCI(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", red)
	g, _ := BuildGraph(c)

	checks := TrainPreflight(context.Background(), c, g)
	for _, tc := range checks {
		if len(tc.Problems) > 0 {
			t.Fatalf("api's failing CI should be tolerated before its pin: %+v", tc)
		}
	}
	var events []TrainEvent
	err := RunTrain(context.Background(), c, g, fastTrain(&events))
	if err == nil || !strings.Contains(err.Error(), "api: checks failed on #2") {
		t.Fatalf("err = %v", err)
	}
	merged, _ := os.ReadFile(filepath.Join(f.ghDir, "merged"))
	if string(merged) != "proto\n" {
		t.Errorf("merged = %q, want only proto", merged)
	}
}

func TestTrainRerunsFailureTriagedFlaky(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", redAction)
	f.passOnRerun("api")
	g, _ := BuildGraph(c)

	ft := &fakeTriage{verdict: triage.Verdict{Cause: triage.Flaky, Confidence: 0.93, Retry: true}}
	var events []TrainEvent
	o := fastTrain(&events)
	o.Triage, o.Retries = ft, 1
	if err := RunTrain(context.Background(), c, g, o); err != nil {
		t.Fatalf("train: %v\nevents: %+v", err, events)
	}
	if rerun, _ := os.ReadFile(filepath.Join(f.ghDir, "rerun")); string(rerun) != "api 77\n" {
		t.Errorf("reruns = %q, want api's run 77 once", rerun)
	}
	if len(ft.seen) != 1 || !strings.HasPrefix(ft.seen[0].HeadCommit, "Pin example.com/proto to merged ") || !strings.Contains(ft.seen[0].Log, "FAIL") {
		t.Errorf("triage saw %+v", ft.seen)
	}
	var retrying bool
	for _, e := range events {
		retrying = retrying || (e.Leg == "api" && e.Phase == "retrying")
	}
	if !retrying {
		t.Errorf("no retrying event: %+v", events)
	}
}

func TestTrainWaitsOutTheOldFailureAfterARerun(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	// A passing check makes the old failure look settled.
	f.pr("api", 2, "OPEN", "APPROVED", `{"name":"lint","status":"COMPLETED","conclusion":"SUCCESS"},`+redAction)
	f.passOnRerun("api")
	write(t, filepath.Join(f.ghDir, "api.json.lag"), "", 0o644)
	g, _ := BuildGraph(c)

	var events []TrainEvent
	o := fastTrain(&events)
	o.Settle = time.Second
	o.Triage, o.Retries = &fakeTriage{verdict: triage.Verdict{Cause: triage.Flaky, Confidence: 0.93, Retry: true}}, 1
	if err := RunTrain(context.Background(), c, g, o); err != nil {
		t.Fatalf("train: %v\nevents: %+v", err, events)
	}
	if _, err := os.Stat(filepath.Join(f.ghDir, "api.json.later")); err == nil {
		t.Error("train finished before GitHub showed the rerun")
	}
	if merged, _ := os.ReadFile(filepath.Join(f.ghDir, "merged")); string(merged) != "proto\napi\n" {
		t.Errorf("merged = %q", merged)
	}
}

func TestTrainStopsOnFailureTriagedReal(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", redAction)
	g, _ := BuildGraph(c)

	var events []TrainEvent
	o := fastTrain(&events)
	o.Triage, o.Retries = &fakeTriage{verdict: triage.Verdict{Cause: triage.Regression, Confidence: 0.97}}, 1
	err := RunTrain(context.Background(), c, g, o)
	if err == nil || !strings.Contains(err.Error(), "(triage: test: regression, 97% sure)") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.ghDir, "rerun")); statErr == nil {
		t.Error("a real failure was rerun")
	}
}

func TestTrainPreflightBlocks(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "CHANGES_REQUESTED", red)
	g, _ := BuildGraph(c)
	var got []string
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		got = append(got, tc.Leg.Name()+": "+strings.Join(tc.Problems, ", "))
	}
	want := "proto: changes requested, failing checks: test|api: no PR"
	if strings.Join(got, "|") != want {
		t.Errorf("preflight = %q, want %q", strings.Join(got, "|"), want)
	}
	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err == nil || !strings.Contains(err.Error(), "train cannot start") {
		t.Errorf("err = %v", err)
	}
}

func TestPin(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")

	f.commit(*proto, "more.txt", "unpushed")
	res := Pin(context.Background(), c, g, true, false)
	if len(res) != 1 || !strings.Contains(res[0].Skipped, "not pushed") {
		t.Fatalf("unpushed upstream: %+v", res)
	}

	run(t, proto.Dir(), "git", "push", "--quiet")
	run(t, proto.Dir(), "git", "reset", "--quiet", "--hard", "HEAD~1")
	if res = Pin(context.Background(), c, g, true, false); !strings.Contains(res[0].Skipped, "pull them first") {
		t.Fatalf("origin ahead of the upstream: %+v", res)
	}
	run(t, proto.Dir(), "git", "merge", "--quiet", "--ff-only", "origin/DEV-1")
	head := run(t, proto.Dir(), "git", "rev-parse", "HEAD")
	res = Pin(context.Background(), c, g, true, false)
	if res[0].Err != nil || !res[0].Committed || res[0].Rev != head {
		t.Fatalf("pin: %+v", res[0])
	}
	if out := run(t, api.Dir(), "git", "status", "--porcelain"); out != "" {
		t.Errorf("pin left changes: %q", out)
	}
}

func TestClean(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "MERGED", "APPROVED", green)
	f.pr("api", 2, "OPEN", "", green)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")

	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || cands[0].Ready || !strings.Contains(cands[0].Reason, "api: PR #2 still open") {
		t.Fatalf("open PR should block: %+v %v", cands, err)
	}
	if err := Clean(context.Background(), cands[0]); err == nil {
		t.Fatal("cleaned a change that is not ready")
	}

	f.pr("api", 2, "MERGED", "", green)
	write(t, filepath.Join(api.Dir(), "work.txt"), "wip", 0o644)
	cands, _ = CleanCandidates(context.Background(), f.store)
	if cands[0].Ready || !strings.Contains(cands[0].Reason, "api: 1 uncommitted files on DEV-1") {
		t.Fatalf("uncommitted work should block: %+v", cands[0])
	}
	run(t, api.Dir(), "git", "checkout", "--", "work.txt")

	// A commit made after the merge, once origin has dropped the branch, is
	// still work. By then a refresh has recorded the PR on the leg.
	c.Legs[1].PR = 2
	if err := f.store.Save(c); err != nil {
		t.Fatal(err)
	}
	head := run(t, api.Dir(), "git", "rev-parse", "DEV-1")
	prJSON, _ := os.ReadFile(filepath.Join(f.ghDir, "api.json"))
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", head, 1), 0o644)
	f.commit(*api, "late.txt", "late")
	run(t, api.Dir(), "git", "update-ref", "-d", "refs/remotes/origin/DEV-1")
	cands, _ = CleanCandidates(context.Background(), f.store)
	if cands[0].Ready || !strings.Contains(cands[0].Reason, "api: commits not in its merged PR") {
		t.Fatalf("a commit past the merged PR should block: %+v", cands[0])
	}
	if dc, _ := DiscardCandidate(context.Background(), f.store, "DEV-1"); !slices.Contains(dc.Warnings, "api: 1 commits not in PR #2 are lost") {
		t.Fatalf("discard should warn of the commit past the merged PR: %+v", dc.Warnings)
	}
	// A PR whose last commit this clone can't get can't vouch for anything.
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", strings.Repeat("1", 40), 1), 0o644)
	if dc, _ := DiscardCandidate(context.Background(), f.store, "DEV-1"); !slices.Contains(dc.Warnings, "api: can't tell which commits PR #2 has, so unpushed ones may be lost") {
		t.Fatalf("discard should warn when the PR's head is missing: %+v", dc.Warnings)
	}
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", head, 1), 0o644)
	if cands, _ := CleanCandidates(context.Background(), f.store, "DEV-2"); len(cands) != 0 {
		t.Fatalf("ids should filter candidates: %+v", cands)
	}
	run(t, api.Dir(), "git", "reset", "--quiet", "--hard", head)

	// A PR rebased on GitHub leaves the local branch on the old copies of its commits.
	run(t, api.Dir(), "git", "switch", "--quiet", "--detach", "main")
	write(t, filepath.Join(api.Dir(), "base.txt"), "base", 0o644)
	run(t, api.Dir(), "git", "add", "base.txt")
	run(t, api.Dir(), "git", "commit", "--quiet", "-m", "base moved")
	run(t, api.Dir(), "git", "cherry-pick", "--allow-empty", "main..DEV-1")
	rebased := run(t, api.Dir(), "git", "rev-parse", "HEAD")
	run(t, api.Dir(), "git", "switch", "--quiet", "DEV-1")
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", rebased, 1), 0o644)
	if cands, _ := CleanCandidates(context.Background(), f.store); strings.Contains(cands[0].Reason, "api:") {
		t.Fatalf("a rebased PR should still count as landed: %+v", cands[0])
	}
	// A stacked parent squash-merged under the PR leaves no matching commits, only matching content.
	run(t, api.Dir(), "git", "switch", "--quiet", "--detach", "main")
	run(t, api.Dir(), "git", "merge", "--quiet", "--squash", "DEV-1")
	run(t, api.Dir(), "git", "commit", "--quiet", "--allow-empty", "-m", "squashed")
	squashed := run(t, api.Dir(), "git", "rev-parse", "HEAD")
	run(t, api.Dir(), "git", "switch", "--quiet", "DEV-1")
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", squashed, 1), 0o644)
	if cands, _ := CleanCandidates(context.Background(), f.store); strings.Contains(cands[0].Reason, "api:") {
		t.Fatalf("a squashed PR should still count as landed: %+v", cands[0])
	}
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", head, 1), 0o644)

	// Untracked files, like an IDE's folder, don't count as work.
	write(t, filepath.Join(api.Dir(), ".idea", "vcs.xml"), "<project/>", 0o644)

	// A repo already moved off the change needs no switch back.
	run(t, proto.Dir(), "git", "switch", "--quiet", "main")
	cands, _ = CleanCandidates(context.Background(), f.store)
	cc := cands[0]
	if !cc.Ready || len(cc.Switches) != 1 || cc.Switches[0].Repo != "acme/api" || len(cc.Branches) != 2 || len(cc.Worktrees) != 0 || !slices.Contains(cc.Files, filepath.Join(cc.Dir, "change.json")) {
		t.Fatalf("ready candidate: %+v", cc)
	}
	// Written after the plan, as an activity entry arriving with the dialog open.
	write(t, filepath.Join(cc.Dir, "history.jsonl"), "{}\n", 0o644)
	if err := Clean(context.Background(), cc); err != nil {
		t.Fatal(err)
	}
	for _, l := range []*change.Leg{proto, api} {
		if got := run(t, l.Dir(), "git", "branch", "--show-current"); got != "main" {
			t.Errorf("%s on %q after clean", l.Name(), got)
		}
		if out := run(t, l.Dir(), "git", "branch", "--list", "DEV-1"); out != "" {
			t.Errorf("%s kept DEV-1", l.Name())
		}
	}
	if _, err := os.Stat(cc.Dir); !os.IsNotExist(err) {
		t.Errorf("change dir survived: %v", err)
	}
}

func TestClosedPRGivesWayToNewOne(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	api.PR = 2
	f.pr("api", 2, "CLOSED", "", green)
	if err := os.Rename(filepath.Join(f.ghDir, "api.json"), filepath.Join(f.ghDir, "api.2.json")); err != nil {
		t.Fatal(err)
	}

	Snapshot(context.Background(), c, true)
	if api.PR != 2 {
		t.Fatalf("with no open PR the closed one should stay, got #%d", api.PR)
	}
	f.pr("api", 3, "OPEN", "", green)
	states := Snapshot(context.Background(), c, true)
	if api.PR != 3 || api.PRURL != "https://github.com/acme/api/pull/3" || states[1].PR.State != "OPEN" {
		t.Errorf("leg on #%d %s, PR %+v", api.PR, api.PRURL, states[1].PR)
	}
}

func TestDiscard(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("api", 2, "OPEN", "", green)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	f.commit(*proto, "more.txt", "more")

	cc, err := DiscardCandidate(context.Background(), f.store, "DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"proto: 1 commits not pushed are lost", "api: PR #2 stays open on GitHub"}
	if !cc.Ready || !slices.Equal(cc.Warnings, want) || len(cc.Branches) != 2 || len(cc.Switches) != 2 {
		t.Fatalf("discard candidate: %+v", cc)
	}
	if err := Clean(context.Background(), cc); err != nil {
		t.Fatal(err)
	}
	for _, l := range []*change.Leg{proto, api} {
		if got := run(t, l.Dir(), "git", "branch", "--show-current"); got != "main" {
			t.Errorf("%s on %q after discard", l.Name(), got)
		}
		if out := run(t, l.Dir(), "git", "branch", "--list", "DEV-1"); out != "" {
			t.Errorf("%s kept DEV-1", l.Name())
		}
	}
	if f.store.Exists("DEV-1") {
		t.Error("change survived discard")
	}
}

func TestDiscardStopsBeforeRemovingWorktreesWhenASwitchFails(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	cc, err := DiscardCandidate(context.Background(), f.store, "DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	run(t, api.Dir(), "git", "worktree", "add", "--quiet", "-b", "legacy", wt)
	cc.Worktrees = append(cc.Worktrees, WorktreeRef{Path: wt, Source: api.Dir()})
	write(t, filepath.Join(proto.Dir(), "work.txt"), "unsaved", 0o644)

	if err := Clean(context.Background(), cc); err == nil {
		t.Fatal("discard went ahead past a refused switch")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("worktree removed after the discard stopped: %v", err)
	}
	if !f.store.Exists("DEV-1") {
		t.Error("change removed after the discard stopped")
	}
}

func TestDiscardRemovesNoWorktreeWhileOneHasChanges(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	cc, err := DiscardCandidate(context.Background(), f.store, "DEV-1")
	if err != nil {
		t.Fatal(err)
	}
	clean, dirty := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	run(t, proto.Dir(), "git", "worktree", "add", "--quiet", "-b", "wt-a", clean)
	run(t, api.Dir(), "git", "worktree", "add", "--quiet", "-b", "wt-b", dirty)
	cc.Worktrees = append(cc.Worktrees, WorktreeRef{Path: clean, Source: proto.Dir()}, WorktreeRef{Path: dirty, Source: api.Dir()})
	write(t, filepath.Join(dirty, "scratch.txt"), "unsaved", 0o644)

	if err := Clean(context.Background(), cc); err == nil || !strings.Contains(err.Error(), dirty) {
		t.Fatalf("discard = %v, want it stopped on %s", err, dirty)
	}
	if _, err := os.Stat(clean); err != nil {
		t.Errorf("clean worktree removed though the discard stopped: %v", err)
	}
}

func TestStartTouchesNoRepoWhenItCannotSave(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	store := change.Store{Home: filepath.Join(locked, "code", ".tandem")}
	if _, _, err := Start(context.Background(), store, "DEV-2", "", []workspace.Repo{proto}, StartOptions{}); err == nil || !strings.Contains(err.Error(), "can't save changes in") {
		t.Fatalf("Start err = %v", err)
	}
	if got := run(t, proto.Path, "git", "branch", "--list", "DEV-2"); got != "" {
		t.Errorf("left branch %q behind", got)
	}
}

func TestStartLeavesDirtyRepoOnItsBranch(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	api := f.repo("api", "module example.com/api\n\ngo 1.26\n")
	write(t, filepath.Join(api.Path, "go.mod"), "module example.com/api\n\ngo 1.26\n// wip\n", 0o644)

	c, results, err := Start(context.Background(), f.store, "DEV-2", "", []workspace.Repo{proto, api}, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !results[0].Switched || results[1].Switched || !strings.Contains(results[1].Warning, "stayed on main: 1 uncommitted files") {
		t.Fatalf("results: %+v", results)
	}
	if got := run(t, api.Path, "git", "branch", "--show-current"); got != "main" {
		t.Errorf("dirty api switched to %q", got)
	}
	if run(t, api.Path, "git", "branch", "--list", "DEV-2") == "" {
		t.Error("branch not created in the dirty repo")
	}
	if len(c.Legs) != 2 {
		t.Errorf("legs = %d, want both recorded", len(c.Legs))
	}

	run(t, api.Path, "git", "checkout", "--", "go.mod")
	for _, r := range Switch(context.Background(), c, false) {
		if r.Err != nil {
			t.Errorf("switch %s: %v", r.Leg.Name(), r.Err)
		}
	}
	if got := run(t, api.Path, "git", "branch", "--show-current"); got != "DEV-2" {
		t.Errorf("api on %q after switch", got)
	}
	for _, r := range Switch(context.Background(), c, true) {
		if r.Err != nil || r.To != "main" {
			t.Errorf("switch to base %s: %+v", r.Leg.Name(), r)
		}
	}
}

func TestPinUsesMergeCommitOnceUpstreamMerged(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mergeSHA := run(t, proto.Dir(), "git", "rev-parse", "main")
	f.mergedPR("proto", 1, mergeSHA)
	proto.PR = 1
	f.commit(*proto, "more.txt", "unpushed after merge")

	res := Pin(context.Background(), c, g, true, true)
	if len(res) != 1 || res[0].Err != nil || res[0].Skipped != "" || !res[0].Merged || res[0].Rev != mergeSHA || !res[0].Pushed {
		t.Fatalf("pin: %+v", res)
	}
	gomod, _ := os.ReadFile(filepath.Join(api.Dir(), "go.mod"))
	if !strings.Contains(string(gomod), "// pinned example.com/proto@"+mergeSHA) {
		t.Errorf("api go.mod not pinned to proto's merge commit:\n%s", gomod)
	}
	if msg := run(t, api.Dir(), "git", "log", "-1", "--format=%s"); !strings.HasPrefix(msg, "Pin example.com/proto to merged ") {
		t.Errorf("pin commit message = %q", msg)
	}
	if run(t, api.Dir(), "git", "rev-parse", "HEAD") != run(t, api.Dir(), "git", "rev-parse", "@{u}") {
		t.Error("pin commit was not pushed")
	}
}

func TestPreflightToleratesFailingChecksUntilPinnedToMerge(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mergeSHA := run(t, proto.Dir(), "git", "rev-parse", "main")
	f.mergedPR("proto", 1, mergeSHA)
	f.pr("api", 2, "OPEN", "APPROVED", red)

	problems := func() string {
		var got []string
		for _, tc := range TrainPreflight(context.Background(), c, g) {
			got = append(got, strings.Join(tc.Problems, ", "))
		}
		return strings.Join(got, "|")
	}
	if got := problems(); got != "|" {
		t.Errorf("api's failing CI should be tolerated before it is pinned to the merge: %q", got)
	}

	gomod := "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v0.0.0-20260929000000-" + mergeSHA[:12] + "\n"
	write(t, filepath.Join(api.Dir(), "go.mod"), gomod, 0o644)
	if got := problems(); !strings.Contains(got, "go.mod updated to the merged example.com/proto but not committed") {
		t.Errorf("an uncommitted pin should block: %q", got)
	}
	run(t, api.Dir(), "git", "commit", "--quiet", "-am", "pin")
	if got := problems(); got != "|" {
		t.Errorf("an unpushed pin is pushed by the train, so the old head's CI should be tolerated: %q", got)
	}
	run(t, api.Dir(), "git", "push", "--quiet")
	if got := problems(); got != "|failing checks: test" {
		t.Errorf("once pinned to the merge, api's failing CI should block: %q", got)
	}
}

func TestMergedUpstreamPinIsAppliedThenCommitted(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mergeSHA := run(t, proto.Dir(), "git", "rev-parse", "main")
	f.mergedPR("proto", 1, mergeSHA)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	ctx := context.Background()

	pins := func() []PinView {
		v := BuildView(c, g, nil, Snapshot(ctx, c, true), true)
		MergedPins(ctx, c, g, &v)
		for _, l := range v.Legs {
			if l.Repo == "acme/api" {
				return l.Pins
			}
			if len(l.Pins) > 0 {
				t.Errorf("%s: unexpected pins %+v", l.Repo, l.Pins)
			}
		}
		return nil
	}
	p := pins()
	if len(p) != 1 || p[0].Applied || p[0].Rev != mergeSHA || p[0].Module != "example.com/proto" || p[0].Upstream != "proto" {
		t.Fatalf("before go get: %+v", p)
	}

	if changed, committed, err := PinTo(ctx, c, api, p[0].Dir, p[0].Module, p[0].Rev, false, ""); err != nil || !changed || committed {
		t.Fatalf("go get: changed=%v committed=%v err=%v", changed, committed, err)
	}
	if p = pins(); len(p) != 1 || !p[0].Applied {
		t.Fatalf("after go get: %+v", p)
	}

	if err := CommitPins(ctx, c, api, p); err != nil {
		t.Fatal(err)
	}
	if msg := run(t, api.Dir(), "git", "log", "-1", "--format=%s"); msg != "Pin example.com/proto to merged "+mergeSHA[:12] {
		t.Errorf("commit message = %q", msg)
	}
	if run(t, api.Dir(), "git", "rev-parse", "HEAD") != run(t, api.Dir(), "git", "rev-parse", "@{u}") {
		t.Error("pin commit was not pushed")
	}
	if out := run(t, api.Dir(), "git", "status", "--porcelain"); out != "" {
		t.Errorf("left changes: %q", out)
	}
	if p = pins(); len(p) != 0 {
		t.Errorf("after commit: %+v", p)
	}
	run(t, api.Dir(), "git", "switch", "--quiet", "main")
	if p = pins(); len(p) != 0 {
		t.Errorf("with the clone on main: %+v", p)
	}
	run(t, api.Dir(), "git", "switch", "--quiet", c.Branch)
	for _, tc := range TrainPreflight(ctx, c, g) {
		if len(tc.Problems) > 0 {
			t.Errorf("preflight: %s: %v", tc.Leg.Name(), tc.Problems)
		}
	}
}

func TestCommitPinsRefusesOtherGoModEdits(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mergeSHA := run(t, proto.Dir(), "git", "rev-parse", "main")
	write(t, filepath.Join(api.Dir(), "go.mod"), "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\n// mine\n", 0o644)

	err := CommitPins(context.Background(), c, api, []PinView{{Module: "example.com/proto", Dir: ".", Rev: mergeSHA}})
	if err == nil || !strings.Contains(err.Error(), "other uncommitted go.mod/go.sum changes") {
		t.Errorf("err = %v", err)
	}
}

func TestCommitPinsAppliesTwoPinsInOneGoMod(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	write(t, filepath.Join(api.Dir(), "go.mod"), "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\nrequire example.com/other v1.0.0\n", 0o644)
	run(t, api.Dir(), "git", "commit", "--quiet", "-am", "require other")
	sha := run(t, proto.Dir(), "git", "rev-parse", "main")

	if err := CommitPins(context.Background(), c, api, []PinView{{Module: "example.com/proto", Dir: ".", Rev: sha}, {Module: "example.com/other", Dir: ".", Rev: sha}}); err != nil {
		t.Fatal(err)
	}
	if gomod := run(t, api.Dir(), "git", "show", "origin/DEV-1:go.mod"); strings.Count(gomod, "-"+sha[:12]) != 2 {
		t.Errorf("pushed go.mod:\n%s", gomod)
	}
}

func TestCommitPinsPushesAPinAnEarlierTryCommitted(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	sha := run(t, proto.Dir(), "git", "rev-parse", "main")
	origin := filepath.Join(f.root, "..", "origins", "api.git")
	if err := os.Rename(origin, origin+".away"); err != nil {
		t.Fatal(err)
	}
	if err := CommitPins(context.Background(), c, api, []PinView{{Module: "example.com/proto", Dir: ".", Rev: sha}}); err == nil || !strings.Contains(err.Error(), "committed the pin but") {
		t.Fatalf("first try = %v, want the push to fail", err)
	}
	if err := os.Rename(origin+".away", origin); err != nil {
		t.Fatal(err)
	}
	if err := CommitPins(context.Background(), c, api, []PinView{{Module: "example.com/proto", Dir: ".", Rev: sha, Applied: true}}); err != nil {
		t.Fatalf("retry = %v", err)
	}
	if gomod := run(t, api.Dir(), "git", "show", "origin/DEV-1:go.mod"); !strings.Contains(gomod, sha[:12]) {
		t.Errorf("pushed go.mod:\n%s", gomod)
	}
}

func TestCommitPinsSwitchesOffBranchCloneAndBack(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	api, _ := c.Leg("api")
	mergeSHA := run(t, proto.Dir(), "git", "rev-parse", "main")
	run(t, api.Dir(), "git", "switch", "--quiet", "main")

	if err := CommitPins(context.Background(), c, api, []PinView{{Module: "example.com/proto", Dir: ".", Rev: mergeSHA}}); err != nil {
		t.Fatal(err)
	}
	if cur := run(t, api.Dir(), "git", "branch", "--show-current"); cur != "main" {
		t.Errorf("api left on %q, want main", cur)
	}
	if msg := run(t, api.Dir(), "git", "log", "-1", "--format=%s", "origin/DEV-1"); msg != "Pin example.com/proto to merged "+mergeSHA[:12] {
		t.Errorf("pushed DEV-1 tip = %q", msg)
	}
}

func TestGoErrorDropsProgressLines(t *testing.T) {
	out := "go: downloading github.com/acme/pkg v0.0.0-20260929150721-1bdce5128ac8\ngo: github.com/acme/pkg@v0.0.0-20260929150721-1bdce5128ac8: verifying module: checksum mismatch\n\tdownloaded: h1:abc\n"
	want := "go: github.com/acme/pkg@v0.0.0-20260929150721-1bdce5128ac8: verifying module: checksum mismatch; downloaded: h1:abc"
	if got := goError(out); got != want {
		t.Errorf("goError = %q, want %q", got, want)
	}
}

func TestOffBranchLegsAreRefused(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	api, _ := c.Leg("api")
	run(t, api.Dir(), "git", "switch", "--quiet", "main")

	if _, err := RunChecks(context.Background(), c, api, nil); err == nil || !strings.Contains(err.Error(), "api is on main, not DEV-1") {
		t.Errorf("checks off-branch: %v", err)
	}
	res := Pin(context.Background(), c, g, true, false)
	if len(res) != 1 || res[0].Err == nil || !strings.Contains(res[0].Err.Error(), "api is on main") {
		t.Errorf("pin off-branch: %+v", res)
	}
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	var found bool
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		for _, p := range tc.Problems {
			found = found || strings.Contains(p, "on main, not DEV-1: switch so it can be re-pinned")
		}
	}
	if !found {
		t.Error("train should refuse to start when a leg it must re-pin is off its branch")
	}
}

func TestWorktreeChange(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	api := f.repo("api", "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\n")
	write(t, filepath.Join(api.Path, "wip.txt"), "wip", 0o644)

	c, results, err := Start(context.Background(), f.store, "DEV-3", "", []workspace.Repo{proto}, StartOptions{Worktrees: true})
	if err != nil || results[0].Err != nil {
		t.Fatalf("start: %v %+v", err, results)
	}
	if !c.Worktrees {
		t.Fatal("change not marked as using worktrees")
	}
	// Adding to a worktree change follows its mode, dirty clone or not.
	c, results, err = Start(context.Background(), f.store, "DEV-3", "", []workspace.Repo{api}, StartOptions{})
	if err != nil || results[0].Err != nil {
		t.Fatalf("add: %v %+v", err, results)
	}
	for _, l := range c.Legs {
		want := filepath.Join(f.store.Dir("DEV-3"), l.Name())
		if l.Worktree != want || l.Dir() != want {
			t.Errorf("%s worktree = %q, want %q", l.Name(), l.Worktree, want)
		}
		if got := run(t, l.Dir(), "git", "branch", "--show-current"); got != "DEV-3" {
			t.Errorf("%s worktree on %q", l.Name(), got)
		}
		if got := run(t, l.Source, "git", "branch", "--show-current"); got != "main" {
			t.Errorf("%s clone switched to %q", l.Name(), got)
		}
	}
	if _, err := os.Stat(filepath.Join(api.Path, "wip.txt")); err != nil {
		t.Error("the clone's uncommitted work was touched")
	}
	for _, r := range Switch(context.Background(), c, true) {
		if !r.Skipped || r.Err != nil {
			t.Errorf("switch should skip worktree leg %s: %+v", r.Leg.Name(), r)
		}
	}
	g, _ := BuildGraph(c)
	if g.Levels["acme/proto"] != 1 || g.Levels["acme/api"] != 2 {
		t.Errorf("levels = %v", g.Levels)
	}

	// Branch mode stays the default for new changes.
	c2, _, err := Start(context.Background(), f.store, "DEV-4", "", []workspace.Repo{proto}, StartOptions{})
	if err != nil || c2.Worktrees || c2.Legs[0].Worktree != "" {
		t.Errorf("default mode: %+v %v", c2, err)
	}
}

func TestNestedIDStartsAndCleansUp(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")

	c, results, err := Start(context.Background(), f.store, "feature/login", "", []workspace.Repo{proto}, StartOptions{Worktrees: true})
	if err != nil || results[0].Err != nil {
		t.Fatalf("start: %+v %v", results, err)
	}
	leg, _ := c.Leg("proto")
	if want := filepath.Join(f.store.Home, "feature", "login", "proto"); leg.Worktree != want {
		t.Errorf("worktree at %q, want %q", leg.Worktree, want)
	}
	if got := run(t, leg.Dir(), "git", "branch", "--show-current"); got != "feature/login" {
		t.Errorf("worktree on %q", got)
	}
	if _, _, err := Start(context.Background(), f.store, "feature", "", []workspace.Repo{proto}, StartOptions{}); err == nil {
		t.Error("started a change over another change's parent directory")
	}

	cc, err := DiscardCandidate(context.Background(), f.store, "feature/login")
	if err != nil {
		t.Fatal(err)
	}
	if err := Clean(context.Background(), cc); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.store.Home, "feature")); !os.IsNotExist(err) {
		t.Errorf("empty parent directory survived: %v", err)
	}
}

func TestTrainPushesAPinCommittedButNotPushed(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	protoSHA := run(t, filepath.Join(f.root, "..", "origins", "proto.git"), "git", "rev-parse", "DEV-1")
	f.mergedPR("proto", 1, protoSHA)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	g, _ := BuildGraph(c)
	for _, r := range Pin(context.Background(), c, g, true, false) {
		if r.Err != nil || !r.Committed || r.Pushed {
			t.Fatalf("pin: %+v", r)
		}
	}
	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err != nil {
		t.Fatalf("train: %v %+v", err, events)
	}
	gomod := run(t, filepath.Join(f.root, "..", "origins", "api.git"), "git", "show", "DEV-1:go.mod")
	if !strings.Contains(gomod, protoSHA) {
		t.Errorf("api merged without its pin on origin:\n%s", gomod)
	}
}

func TestTrainStopsBeforePushingWorkCommittedDuringIt(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	g, _ := BuildGraph(c)
	api, _ := c.Leg("api")
	var events []TrainEvent
	o := fastTrain(&events)
	o.OnEvent = func(e TrainEvent) {
		events = append(events, e)
		if e.Phase == "merged" && e.Leg == "proto" {
			f.commit(*api, "wip.txt", "wip")
		}
	}
	err := RunTrain(context.Background(), c, g, o)
	if err == nil || !strings.Contains(err.Error(), "wip.txt") {
		t.Fatalf("train = %v, want it stopped on the unpushed wip.txt", err)
	}
	if out := run(t, filepath.Join(f.root, "..", "origins", "api.git"), "git", "ls-tree", "--name-only", "DEV-1"); strings.Contains(out, "wip.txt") {
		t.Error("pushed work committed while the train ran")
	}
}

func TestViewPRIgnoresAnOlderChangesPROnAReusedBranch(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	f.mergedPR("api", 9, "abc")
	old := run(t, api.Dir(), "git", "rev-parse", "main")
	prJSON, _ := os.ReadFile(filepath.Join(f.ghDir, "api.json"))
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", old, 1), 0o644)
	if pr, err := ViewPR(context.Background(), c, api); err != nil || pr != nil {
		t.Errorf("a merged PR the branch has moved past was taken as this change's: %+v, %v", pr, err)
	}
	head := run(t, api.Dir(), "git", "rev-parse", "DEV-1")
	write(t, filepath.Join(f.ghDir, "api.json"), strings.Replace(string(prJSON), "__HEAD__", head, 1), 0o644)
	if pr, err := ViewPR(context.Background(), c, api); err != nil || pr == nil || pr.Number != 9 {
		t.Errorf("this change's own merged PR wasn't found: %+v, %v", pr, err)
	}
}

func TestCleanKeepsABranchThatMovedAfterTheCheck(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	for i, l := range c.Legs {
		f.mergedPR(filepath.Base(l.Repo), i+1, "abc")
		prJSON, _ := os.ReadFile(filepath.Join(f.ghDir, filepath.Base(l.Repo)+".json"))
		write(t, filepath.Join(f.ghDir, filepath.Base(l.Repo)+".json"), strings.Replace(string(prJSON), "__HEAD__", run(t, l.Dir(), "git", "rev-parse", "DEV-1"), 1), 0o644)
	}
	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || !cands[0].Ready {
		t.Fatalf("candidates: %+v, %v", cands, err)
	}
	api, _ := c.Leg("api")
	f.commit(*api, "late.txt", "late")
	if err := Clean(context.Background(), cands[0]); err == nil || !strings.Contains(err.Error(), "new commits since it was checked") {
		t.Errorf("clean = %v", err)
	}
	if !gitx.RefExists(context.Background(), api.Source, "refs/heads/DEV-1") {
		t.Error("deleted a branch with a commit made after the check")
	}
	if _, err := f.store.Load("DEV-1"); err != nil {
		t.Errorf("the change was dropped while one of its branches was kept: %v", err)
	}
}

func TestTrainSkipsALegPinnedAndPushedEarlier(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	protoSHA := run(t, filepath.Join(f.root, "..", "origins", "proto.git"), "git", "rev-parse", "DEV-1")
	f.mergedPR("proto", 1, protoSHA)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	g, _ := BuildGraph(c)
	for _, r := range Pin(context.Background(), c, g, true, true) {
		if r.Err != nil || !r.Pushed {
			t.Fatalf("pin: %+v", r)
		}
	}
	api, _ := c.Leg("api")
	run(t, api.Dir(), "git", "switch", "--quiet", "main")
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		if len(tc.Problems) > 0 {
			t.Fatalf("preflight: %+v", tc)
		}
	}
	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err != nil {
		t.Fatalf("train stopped re-pinning a leg already pinned: %v", err)
	}
}

func TestTrainRefusesALegWhoseBranchAddsAHiddenDependency(t *testing.T) {
	for _, mod := range []string{"go.mod", "backend/go.mod"} {
		t.Run(mod, func(t *testing.T) {
			f := newFixture(t)
			proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
			api := f.repo("api", "module example.com/api\n\ngo 1.26\n")
			c, _, err := Start(context.Background(), f.store, "DEV-1", "Retries", []workspace.Repo{proto, api}, StartOptions{})
			if err != nil {
				t.Fatal(err)
			}
			al, _ := c.Leg("api")
			f.commit(*al, mod, "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\n")
			run(t, al.Dir(), "git", "switch", "--quiet", "main")
			g, _ := BuildGraph(c)
			if len(g.Edges) != 0 {
				t.Fatalf("edges read from main: %+v", g.Edges)
			}
			f.pr("proto", 1, "OPEN", "APPROVED", green)
			f.pr("api", 2, "OPEN", "APPROVED", green)
			var found bool
			for _, tc := range TrainPreflight(context.Background(), c, g) {
				for _, p := range tc.Problems {
					found = found || strings.Contains(p, "go.mod requires proto")
				}
			}
			if !found {
				t.Error("train would merge api without seeing its branch requires proto")
			}
		})
	}
}

func TestPinChainUsesEachUpstreamsNewHead(t *testing.T) {
	f := newFixture(t)
	repos := []workspace.Repo{
		f.repo("proto", "module example.com/proto\n\ngo 1.26\n"),
		f.repo("api", "module example.com/api\n\ngo 1.26\n\nrequire example.com/proto v1.0.0\n"),
		f.repo("web", "module example.com/web\n\ngo 1.26\n\nrequire example.com/api v1.0.0\n"),
	}
	c, _, err := Start(context.Background(), f.store, "DEV-1", "Chain", repos, StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range c.Legs {
		f.commit(l, "work.txt", "work")
		run(t, l.Dir(), "git", "push", "--quiet", "-u", "origin", "DEV-1")
	}
	g, _ := BuildGraph(c)
	res := Pin(context.Background(), c, g, true, true)
	api, _ := c.Leg("api")
	apiHead := run(t, api.Dir(), "git", "rev-parse", "DEV-1")
	for _, r := range res {
		if r.Err != nil || !r.Pushed {
			t.Fatalf("pin: %+v", r)
		}
		if r.Module == "example.com/api" && r.Rev != apiHead {
			t.Errorf("web pinned to api %s, not its head after api's own pin %s", ShortSHA(r.Rev), ShortSHA(apiHead))
		}
	}
}

func TestCleanLeavesACloneMovedToOtherWorkSincePlanning(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	if _, _, err := Start(context.Background(), f.store, "DEV-3", "", []workspace.Repo{proto}, StartOptions{}); err != nil {
		t.Fatal(err)
	}
	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || !cands[0].Ready || len(cands[0].Switches) != 1 {
		t.Fatalf("candidates: %+v %v", cands, err)
	}
	run(t, proto.Path, "git", "switch", "--quiet", "-c", "other")
	if err := Clean(context.Background(), cands[0]); err != nil {
		t.Fatal(err)
	}
	if got := run(t, proto.Path, "git", "branch", "--show-current"); got != "other" {
		t.Errorf("clean moved the clone from other to %q", got)
	}
}

func TestCleanAfterAWorktreeWasDeletedByHand(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	c, _, err := Start(context.Background(), f.store, "DEV-3", "", []workspace.Repo{proto}, StartOptions{Worktrees: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(c.Legs[0].Worktree); err != nil {
		t.Fatal(err)
	}
	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || !cands[0].Ready {
		t.Fatalf("candidates: %+v %v", cands, err)
	}
	if err := Clean(context.Background(), cands[0]); err != nil {
		t.Fatal(err)
	}
	if gitx.RefExists(context.Background(), proto.Path, "refs/heads/DEV-3") {
		t.Error("the branch of a deleted worktree was kept")
	}
}

func TestCleanKeepsAWorktreeOfARemovedLeg(t *testing.T) {
	f := newFixture(t)
	proto := f.repo("proto", "module example.com/proto\n\ngo 1.26\n")
	api := f.repo("api", "module example.com/api\n\ngo 1.26\n")
	c, _, err := Start(context.Background(), f.store, "DEV-3", "", []workspace.Repo{proto, api}, StartOptions{Worktrees: true})
	if err != nil {
		t.Fatal(err)
	}
	left, err := c.RemoveLeg("api")
	if err != nil || f.store.Save(c) != nil {
		t.Fatal(err)
	}
	cands, err := CleanCandidates(context.Background(), f.store)
	if err != nil || len(cands) != 1 || !cands[0].Ready {
		t.Fatalf("candidates: %+v %v", cands, err)
	}
	if !slices.ContainsFunc(cands[0].Warnings, func(w string) bool { return strings.Contains(w, "holds api") }) {
		t.Errorf("warnings %q don't name the leftover worktree", cands[0].Warnings)
	}
	if err := Clean(context.Background(), cands[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(left.Worktree, "go.mod")); err != nil {
		t.Errorf("removed leg's worktree was touched: %v", err)
	}
	if f.store.Exists("DEV-3") {
		t.Error("change file kept")
	}
}

func TestTrainRefusesUnpushedWorkOnALegItRepins(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	api, _ := c.Leg("api")
	f.commit(*api, "wip.txt", "debug")
	g, _ := BuildGraph(c)
	var events []TrainEvent
	if err := RunTrain(context.Background(), c, g, fastTrain(&events)); err == nil || !strings.Contains(err.Error(), "unpushed commits change wip.txt") {
		t.Fatalf("train = %v", err)
	}
	if log := run(t, api.Dir(), "git", "log", "--format=%s", "origin/DEV-1"); strings.Contains(log, "wip.txt") {
		t.Errorf("pushed unreviewed work:\n%s", log)
	}
}

func TestTrainRefusesToRepinALegWhosePRMovedOn(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	api, _ := c.Leg("api")
	f.commit(*api, "theirs.txt", "pushed from elsewhere")
	run(t, api.Dir(), "git", "push", "--quiet")
	run(t, api.Dir(), "git", "reset", "--quiet", "--hard", "HEAD~1")
	var got []string
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		got = append(got, tc.Problems...)
	}
	if !slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "PR #2 has commits the local branch lacks") }) {
		t.Errorf("problems = %q", got)
	}
}

func TestPlanPRsOpensANewPRForWorkAfterAMerge(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	api, _ := c.Leg("api")
	f.mergedPR("api", 2, "abc")
	plan := func() *PRPlan {
		for _, p := range PlanPRs(context.Background(), c, g, PROptions{}) {
			if p.Leg.Repo == api.Repo {
				return p
			}
		}
		return nil
	}
	if p := plan(); p.Action != PRSkip || p.Note != "already merged" {
		t.Fatalf("merged: %+v", p)
	}
	f.commit(*api, "followup.txt", "more")
	if p := plan(); p.Action != PRCreate {
		t.Errorf("follow-up work after the merge: %v %q", p.Action, p.Note)
	}
}

func TestPublishPRsListsALegWhosePRCouldNotBeRead(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	g, _ := BuildGraph(c)
	api, _ := c.Leg("api")
	api.PR, api.PRURL = 8, "https://github.com/acme/api/pull/8"
	f.pr("proto", 7, "OPEN", "", green)
	plans := PlanPRs(context.Background(), c, g, PROptions{})
	PublishPRs(context.Background(), c, plans, "Retries", PROptions{})
	body, _ := os.ReadFile(filepath.Join(f.ghDir, "proto.body"))
	if !strings.Contains(string(body), "[#8](https://github.com/acme/api/pull/8)") {
		t.Errorf("proto's Related PRs left out api #8:\n%s", body)
	}
}

func TestPublishPRsKeepsADescriptionEditedDuringThePush(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	g, _ := BuildGraph(c)
	f.pr("proto", 7, "OPEN", "", green)
	plans := PlanPRs(ctx, c, g, PROptions{})
	prJSON, _ := os.ReadFile(filepath.Join(f.ghDir, "proto.json"))
	write(t, filepath.Join(f.ghDir, "proto.json"), strings.Replace(string(prJSON), `"body":""`, `"body":"Reviewer's note"`, 1), 0o644)
	PublishPRs(ctx, c, plans, "Retries", PROptions{})
	if body, _ := os.ReadFile(filepath.Join(f.ghDir, "proto.body")); !strings.Contains(string(body), "Reviewer's note") {
		t.Errorf("edit made during the publish was overwritten:\n%s", body)
	}
}

func TestPublishPRsMarksReadyWhenRetargetFails(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	c := f.change()
	g, _ := BuildGraph(c)
	write(t, filepath.Join(f.ghDir, "proto.json"), `{"number":7,"url":"https://github.com/acme/proto/pull/7","state":"OPEN","body":"","isDraft":true,"headRefOid":"__HEAD__","baseRefName":"DEV-0","statusCheckRollup":[],"mergeCommit":null}`, 0o644)
	write(t, filepath.Join(f.ghDir, "edit-base.fail"), "", 0o644)
	plans := PlanPRs(ctx, c, g, PROptions{Ready: true})
	PublishPRs(ctx, c, plans, "Retries", PROptions{Ready: true})
	p := plans[slices.IndexFunc(plans, func(p *PRPlan) bool { return p.Leg.Repo == "acme/proto" })]
	readied, _ := os.ReadFile(filepath.Join(f.ghDir, "readied"))
	if string(readied) != "proto pr ready 7\n" || p.State.PR.IsDraft {
		t.Errorf("draft left in draft after a failed retarget: %q", readied)
	}
	if p.Err == nil || !strings.Contains(p.Err.Error(), "part of a stack") {
		t.Errorf("retarget failure not reported: %v", p.Err)
	}
}

func TestWaitReadyCountsSettleFromThePushedHead(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	prJSON := func(head string) string {
		return fmt.Sprintf(`{"number":2,"url":"u","state":"OPEN","body":"","isDraft":false,"reviewDecision":"APPROVED","headRefOid":"%s","statusCheckRollup":[],"mergeCommit":null}`, head)
	}
	write(t, filepath.Join(f.ghDir, "api.json"), prJSON("old"), 0o644)
	pushed := make(chan time.Time, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		pushed <- time.Now()
		_ = os.WriteFile(filepath.Join(f.ghDir, "api.json"), []byte(prJSON("new")), 0o644)
	}()
	var events []TrainEvent
	o := fastTrain(&events)
	o.Settle = 200 * time.Millisecond
	if _, err := waitReady(context.Background(), c, api, 1, "new", o); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(<-pushed); waited < o.Settle {
		t.Errorf("took the new head as having no CI after %s, under Settle", waited)
	}
}

func TestWaitReadyAcceptsAPushOnTopOfThePin(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	pin := run(t, api.Dir(), "git", "rev-parse", "HEAD")
	other := filepath.Join(t.TempDir(), "api")
	run(t, f.root, "git", "clone", "--quiet", "-b", "DEV-1", filepath.Join(f.root, "..", "origins", "api.git"), other)
	write(t, filepath.Join(other, "bot.txt"), "bot", 0o644)
	run(t, other, "git", "add", ".")
	run(t, other, "git", "commit", "--quiet", "-m", "update branch")
	run(t, other, "git", "push", "--quiet", "origin", "DEV-1")
	head := run(t, other, "git", "rev-parse", "HEAD")
	write(t, filepath.Join(f.ghDir, "api.json"), fmt.Sprintf(`{"number":2,"url":"u","state":"OPEN","body":"","isDraft":false,"reviewDecision":"APPROVED","headRefOid":"%s","statusCheckRollup":[%s],"mergeCommit":null}`, head, green), 0o644)
	var events []TrainEvent
	pr, err := waitReady(context.Background(), c, api, 1, pin, fastTrain(&events))
	if err != nil || pr.HeadRefOid != head {
		t.Fatalf("waitReady = %v, %v; want the PR on %s", pr, err, head)
	}
}

func TestViewPRMovesPastAMergedPROnToFollowUpWork(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	api.PR = 2
	f.mergedPR("api", 2, "abc")
	os.Rename(filepath.Join(f.ghDir, "api.json"), filepath.Join(f.ghDir, "api.2.json"))
	if pr, err := ViewPR(context.Background(), c, api); err != nil || pr == nil || pr.Number != 2 {
		t.Fatalf("merged PR the branch is part of: %+v, %v", pr, err)
	}
	f.commit(*api, "followup.txt", "more")
	f.pr("api", 5, "OPEN", "", green)
	os.Rename(filepath.Join(f.ghDir, "api.json"), filepath.Join(f.ghDir, "api.DEV-1.json"))
	if pr, err := ViewPR(context.Background(), c, api); err != nil || pr == nil || pr.Number != 5 {
		t.Errorf("follow-up PR wasn't found: %+v, %v", pr, err)
	}
}

func TestTrainNamesALocalRebaseRatherThanItsFiles(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	f.pr("api", 2, "OPEN", "APPROVED", green)
	api, _ := c.Leg("api")
	run(t, api.Dir(), "git", "commit", "--quiet", "--amend", "-m", "reworded")
	g, _ := BuildGraph(c)
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		if tc.Leg.Repo == api.Repo && !slices.ContainsFunc(tc.Problems, func(p string) bool { return strings.Contains(p, "rebased locally") }) {
			t.Errorf("api problems: %v", tc.Problems)
		}
	}
}

func TestSyncLeavesAConflictedLegAsItWas(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	api, _ := c.Leg("api")
	other := filepath.Join(t.TempDir(), "api")
	run(t, f.root, "git", "clone", "--quiet", "-b", "main", filepath.Join(f.root, "..", "origins", "api.git"), other)
	write(t, filepath.Join(other, "work.txt"), "theirs", 0o644)
	run(t, other, "git", "add", ".")
	run(t, other, "git", "commit", "--quiet", "-m", "conflicting work")
	run(t, other, "git", "push", "--quiet", "origin", "main")
	before := run(t, api.Dir(), "git", "rev-parse", "HEAD")

	res := Sync(context.Background(), c, []*change.Leg{api})
	if res[0].OK || !strings.Contains(res[0].Message, "conflict") {
		t.Errorf("sync = %+v, want a conflict", res[0])
	}
	if after := run(t, api.Dir(), "git", "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(api.Dir(), run(t, api.Dir(), "git", "rev-parse", "--git-path", d))); !os.IsNotExist(err) {
			t.Errorf("%s left behind: %v", d, err)
		}
	}
}

func TestTrainPreflightBlocksAForecastConflict(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	f.pr("proto", 1, "OPEN", "APPROVED", green)
	dir := proto.Dir()
	run(t, dir, "git", "switch", "--quiet", "-c", "elsewhere", proto.BaseRef)
	f.commit(*proto, "work.txt", "main's own")
	run(t, dir, "git", "push", "--quiet", "origin", "elsewhere:"+proto.Base)
	run(t, dir, "git", "switch", "--quiet", "DEV-1")
	run(t, dir, "git", "fetch", "--quiet", "origin")
	g, _ := BuildGraph(c)
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		if tc.Leg.Repo != proto.Repo {
			continue
		}
		want := "will conflict with " + proto.BaseRef + " on work.txt: rebase it by hand first"
		if !slices.Contains(tc.Problems, want) {
			t.Errorf("proto problems = %q, want %q", tc.Problems, want)
		}
	}
}

func TestTrainPreflightBlocksCommitsAfterAMergedPR(t *testing.T) {
	f := newFixture(t)
	c := f.change()
	proto, _ := c.Leg("proto")
	proto.PR = 1
	head := run(t, proto.Dir(), "git", "rev-parse", "DEV-1")
	f.mergedPR("proto", 1, head)
	prJSON, _ := os.ReadFile(filepath.Join(f.ghDir, "proto.json"))
	write(t, filepath.Join(f.ghDir, "proto.json"), strings.Replace(string(prJSON), "__HEAD__", head, 1), 0o644)
	f.commit(*proto, "late.txt", "late")
	g, _ := BuildGraph(c)
	for _, tc := range TrainPreflight(context.Background(), c, g) {
		if tc.Leg.Repo != proto.Repo {
			continue
		}
		if tc.Merged || !slices.Contains(tc.Problems, "has commits after merged PR #1: publish them first") {
			t.Errorf("proto = merged %v, problems %q", tc.Merged, tc.Problems)
		}
	}
}
