// Package gitx runs the git CLI. Shelling out keeps behaviour identical to the
// user's own git (config, credentials, hooks) at the cost of a process per call.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Bin is the git every command runs. The sandboxed app points it at its
// bundled git; set it once, before the first command.
var Bin = "git"

// systemGit is the git on PATH. macOS's /usr/bin/git only finds the developer
// tools' git and starts it, which doubles the time of a short command, so that
// git is looked up once and run directly.
var systemGit = sync.OnceValue(func() string {
	if p, err := exec.LookPath("git"); err != nil || p != "/usr/bin/git" {
		return "git"
	}
	out, err := exec.Command("xcrun", "-f", "git").Output()
	p := strings.TrimSpace(string(out))
	if err != nil || !filepath.IsAbs(p) {
		return "git"
	}
	return p
})

var extraEnv atomic.Pointer[[]string]

// SetEnv adds env to every later command's environment, replacing what an
// earlier call added.
func SetEnv(env []string) {
	extraEnv.Store(&env)
}

func addedEnv() []string {
	if e := extraEnv.Load(); e != nil {
		return *e
	}
	return nil
}

func Run(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := Command(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// GoManifests are go.mod and go.sum in dir, relative to the repo.
func GoManifests(dir string) []string {
	return []string{filepath.Join(dir, "go.mod"), filepath.Join(dir, "go.sum")}
}

// PathsClean reports whether paths in repo have no uncommitted changes.
func PathsClean(ctx context.Context, repo string, paths ...string) bool {
	out, err := Run(ctx, repo, append([]string{"status", "--porcelain", "--"}, paths...)...)
	return err == nil && out == ""
}

// ErrRebasing is a rebase refused because one is already in progress.
var ErrRebasing = errors.New("a rebase is already in progress here: finish or abort it first")

// Rebase runs git rebase and aborts it if it stops part-way. A rebase already
// in progress is the user's, so it is left alone.
func Rebase(ctx context.Context, dir string, args ...string) error {
	_, err := Run(ctx, dir, append([]string{"rebase", "--quiet"}, args...)...)
	switch {
	case err == nil:
		return nil
	case strings.Contains(err.Error(), "already a rebase-"):
		return ErrRebasing
	}
	Run(context.WithoutCancel(ctx), dir, "rebase", "--abort")
	return err
}

// Command is git with args, run in dir.
func Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	bin := Bin
	if bin == "git" {
		bin = systemGit()
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"-C", dir}, args...)...)
	// Background refreshes run git status; its optional index.lock would make
	// the user's own git add or commit fail with "index.lock: File exists".
	cmd.Env = append(append(os.Environ(), addedEnv()...), "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

func RefExists(ctx context.Context, dir, ref string) bool {
	_, err := Run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// MayHaveRef reports false only when ref is surely absent from the repo at
// dir, reading the ref files without starting git. Anything it can't read
// that way (a .git file, reftable) counts as maybe.
func MayHaveRef(dir, ref string) bool {
	gitDir, ok := refFiles(dir)
	if !ok {
		return true
	}
	if _, err := os.Stat(filepath.Join(gitDir, filepath.FromSlash(ref))); err == nil {
		return true
	}
	packed, err := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	if err != nil {
		return false
	}
	return bytes.Contains(packed, []byte(" "+ref+"\n"))
}

// MayHaveBranchWith is MayHaveRef for any branch, local or on origin, with
// part in its name in either case.
func MayHaveBranchWith(dir, part string) bool {
	gitDir, ok := refFiles(dir)
	if !ok {
		return true
	}
	part = strings.ToLower(part)
	for _, refs := range []string{"refs/heads", "refs/remotes/origin"} {
		found := false
		err := filepath.WalkDir(filepath.Join(gitDir, refs), func(_ string, d fs.DirEntry, err error) error {
			// git may drop a ref mid-walk.
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(d.Name()), part) {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if found || err != nil {
			return true
		}
	}
	packed, err := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return bytes.Contains(bytes.ToLower(packed), []byte(part))
}

// refFiles is dir's .git folder, and whether its refs are plain files there.
func refFiles(dir string) (gitDir string, ok bool) {
	gitDir = filepath.Join(dir, ".git")
	if fi, err := os.Stat(gitDir); err != nil || !fi.IsDir() {
		return "", false
	}
	_, err := os.Stat(filepath.Join(gitDir, "reftable"))
	return gitDir, err != nil
}

func HasRemote(ctx context.Context, dir, name string) bool {
	_, err := Run(ctx, dir, "remote", "get-url", name)
	return err == nil
}

func Fetch(ctx context.Context, dir string) error {
	_, err := Run(ctx, dir, "fetch", "--quiet", "origin")
	return err
}

// Base is the branch a change's leg is cut from and merges into. Ref is what
// comparisons use: the remote-tracking ref when origin exists.
type Base struct {
	Branch string
	Ref    string
}

func DefaultBase(ctx context.Context, dir string) (Base, error) {
	if HasRemote(ctx, dir, "origin") {
		// origin/HEAD can dangle, e.g. at origin/master once a rename to main pruned it.
		if out, err := Run(ctx, dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && RefExists(ctx, dir, "refs/remotes/"+out) {
			b := strings.TrimPrefix(out, "origin/")
			return Base{Branch: b, Ref: "origin/" + b}, nil
		}
		for _, b := range []string{"main", "master"} {
			if RefExists(ctx, dir, "refs/remotes/origin/"+b) {
				return Base{Branch: b, Ref: "origin/" + b}, nil
			}
		}
	}
	for _, b := range []string{"main", "master"} {
		if RefExists(ctx, dir, "refs/heads/"+b) {
			return Base{Branch: b, Ref: b}, nil
		}
	}
	return Base{}, errors.New("cannot determine default branch: no origin/HEAD, main or master")
}

type Status struct {
	Ahead, Behind int
	// Dirty counts uncommitted files in the checkout, whatever branch it is on.
	Dirty int
	// Current is the checked-out branch, "" when HEAD is detached.
	Current string
}

// StatusOf compares branch (not HEAD) with baseRef, so it stays right while
// the checkout is on another branch; a missing branch is 0 ahead and behind.
// Dirty counts tracked files only: untracked ones (IDE folders, scratch)
// follow any switch untouched.
func StatusOf(ctx context.Context, dir, branch, baseRef string) (Status, error) {
	var s Status
	out, err := Run(ctx, dir, "status", "--porcelain=v2", "--branch", "--untracked-files=no")
	if err != nil {
		return s, err
	}
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if head, ok := strings.CutPrefix(line, "# branch.head "); ok {
			if head != "(detached)" {
				s.Current = head
			}
		} else if line != "" && !strings.HasPrefix(line, "#") {
			s.Dirty++
		}
	}
	ref := "refs/heads/" + branch
	if !MayHaveRef(dir, ref) {
		return s, nil
	}
	counts, err := Run(ctx, dir, "rev-list", "--left-right", "--count", baseRef+"..."+ref)
	if err != nil {
		if !RefExists(ctx, dir, ref) {
			return s, nil
		}
		return s, err
	}
	if _, err := fmt.Sscanf(counts, "%d\t%d", &s.Behind, &s.Ahead); err != nil {
		return s, fmt.Errorf("parse rev-list counts %q: %w", counts, err)
	}
	return s, nil
}

// Dirty counts files with uncommitted changes, tracked files only, leaving
// out paths matching the exclude pathspecs.
func Dirty(ctx context.Context, dir string, exclude ...string) (int, error) {
	args := []string{"status", "--porcelain", "--untracked-files=no"}
	if len(exclude) > 0 {
		args = append(append(args, "--", "."), exclude...)
	}
	out, err := Run(ctx, dir, args...)
	if err != nil || out == "" {
		return 0, err
	}
	return strings.Count(out, "\n") + 1, nil
}

// CountAhead counts commits on ref that base lacks, or 0 when git can't say.
func CountAhead(ctx context.Context, dir, base, ref string) int {
	out, err := Run(ctx, dir, "rev-list", "--count", base+".."+ref)
	if err != nil {
		return 0
	}
	var n int
	fmt.Sscanf(out, "%d", &n)
	return n
}

// Holds reports whether merging ref into base would change nothing, so ref's
// work is in base even when rebased or squashed there.
func Holds(ctx context.Context, dir, base, ref string) bool {
	tree, err := Run(ctx, dir, "merge-tree", "--write-tree", base, ref)
	if err != nil {
		return false
	}
	want, err := Run(ctx, dir, "rev-parse", base+"^{tree}")
	return err == nil && tree == want
}

func CurrentBranch(ctx context.Context, dir string) string {
	out, err := Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// Switch checks out branch, refusing a checkout with uncommitted changes to
// tracked files so work never silently follows a switch to another branch.
func Switch(ctx context.Context, dir, branch string) error {
	if CurrentBranch(ctx, dir) == branch {
		return nil
	}
	if n, err := Dirty(ctx, dir); err != nil {
		return err
	} else if n > 0 {
		return fmt.Errorf("%d uncommitted files: commit or stash them first", n)
	}
	_, err := Run(ctx, dir, "switch", "--quiet", branch)
	return err
}

// Conflicts lists the files a merge of theirs into ours would conflict on,
// leaving the worktree and index alone. Needs git 2.38 for merge-tree --write-tree.
func Conflicts(ctx context.Context, dir, ours, theirs string) ([]string, error) {
	cmd := Command(ctx, dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", ours, theirs)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return nil, nil
	}
	// Exit 1 means conflicts: the tree id, then one line per conflicted file.
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		return nil, fmt.Errorf("git merge-tree: %s", strings.TrimSpace(stderr.String()))
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	return slices.Compact(lines[1:]), nil
}
