// Package workspace finds repo clones under the code roots and creates the
// per-change git worktrees.
package workspace

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jonezzyboy/tandem/internal/gitx"
)

// Roots are the directories holding <vendor>/<repo> clones: $TANDEM_ROOT
// (path-list separated) or ~/code.
func Roots() []string {
	if v := os.Getenv("TANDEM_ROOT"); v != "" {
		return filepath.SplitList(v)
	}
	return []string{filepath.Join(UserHome(), "code")}
}

// Home is where changes are recorded: $TANDEM_HOME, else HomeIn the roots.
func Home() string {
	return HomeIn(Roots())
}

// HomeIn is where changes are recorded for clones under roots: $TANDEM_HOME,
// else the first root's .tandem that's there, else ~/code/.tandem if that's
// there, else a new .tandem in the first root. The sandboxed app can't write to
// ~/code unless it was granted, so td must find changes beside the clones too.
func HomeIn(roots []string) string {
	if v := os.Getenv("TANDEM_HOME"); v != "" {
		return v
	}
	usual := filepath.Join(UserHome(), "code", ".tandem")
	for _, r := range roots {
		if h := filepath.Join(r, ".tandem"); readable(h) {
			return h
		}
	}
	if len(roots) == 0 || readable(usual) {
		return usual
	}
	return filepath.Join(roots[0], ".tandem")
}

func readable(dir string) bool {
	_, err := os.ReadDir(dir)
	return err == nil
}

// UserHome is the user's own home folder. A sandboxed app's $HOME is its
// container, so the account record comes first.
func UserHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

type Repo struct {
	Name string // vendor/repo
	Path string
}

func isRepo(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil
}

// Resolve accepts "vendor/repo" or a bare repo name.
func Resolve(roots []string, arg string) (Repo, error) {
	if strings.Contains(arg, "/") {
		for _, root := range roots {
			if p := filepath.Join(root, arg); isRepo(p) {
				return Repo{Name: arg, Path: p}, nil
			}
		}
		return Repo{}, fmt.Errorf("no clone of %s under %s", arg, strings.Join(roots, ", "))
	}
	found := slices.DeleteFunc(List(roots), func(r Repo) bool { return filepath.Base(r.Path) != arg })
	switch len(found) {
	case 0:
		return Repo{}, fmt.Errorf("no repo named %s under %s", arg, strings.Join(roots, ", "))
	case 1:
		return found[0], nil
	}
	names := make([]string, len(found))
	for i, r := range found {
		names[i] = r.Name
	}
	return Repo{}, fmt.Errorf("%s is ambiguous: %s", arg, strings.Join(names, ", "))
}

// CreateBranch makes branch in the clone at src, tracking origin's branch of
// that name when one exists, else cut from base. It reports false when the
// branch already existed.
func CreateBranch(ctx context.Context, src, branch string, base gitx.Base) (bool, error) {
	if gitx.RefExists(ctx, src, "refs/heads/"+branch) {
		return false, nil
	}
	args := []string{"branch", "--quiet", "--no-track", branch, base.Ref}
	if gitx.RefExists(ctx, src, "refs/remotes/origin/"+branch) {
		args = []string{"branch", "--quiet", "--track", branch, "origin/" + branch}
	}
	if _, err := gitx.Run(ctx, src, args...); err != nil {
		return false, err
	}
	return true, nil
}

// AddWorktree checks out branch at dst, reusing a local or remote branch of
// that name before cutting a new one from base. It reports whether the branch
// was created. A worktree already at dst is reused only if it is src's and on
// branch, since a leftover checkout of another repo or branch would get the leg's pushes.
func AddWorktree(ctx context.Context, src, dst, branch string, base gitx.Base) (bool, error) {
	if isRepo(dst) {
		if sameRepo(ctx, src, dst) && gitx.CurrentBranch(ctx, dst) == branch {
			return false, nil
		}
		return false, fmt.Errorf("%s already holds another checkout: move it aside first", dst)
	}
	var args []string
	created := true
	switch {
	case gitx.RefExists(ctx, src, "refs/heads/"+branch):
		args, created = []string{"worktree", "add", "--quiet", dst, branch}, false
	case gitx.RefExists(ctx, src, "refs/remotes/origin/"+branch):
		args = []string{"worktree", "add", "--quiet", "--track", "-b", branch, dst, "origin/" + branch}
	default:
		args = []string{"worktree", "add", "--quiet", "--no-track", "-b", branch, dst, base.Ref}
	}
	if _, err := gitx.Run(ctx, src, args...); err != nil {
		return false, err
	}
	return created, nil
}

func sameRepo(ctx context.Context, src, dst string) bool {
	common, err := gitx.Run(ctx, dst, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(src, ".git"))
	got, _ := filepath.EvalSymlinks(common)
	return got != "" && got == want
}

// List returns every <root>/<vendor>/<repo> clone, skipping dot dirs.
func List(roots []string) []Repo {
	var out []Repo
	for _, root := range roots {
		vendors, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, v := range vendors {
			// Dot dirs include the tandem home, whose legacy worktrees would otherwise match.
			if strings.HasPrefix(v.Name(), ".") {
				continue
			}
			repos, err := os.ReadDir(filepath.Join(root, v.Name()))
			if err != nil {
				continue
			}
			for _, r := range repos {
				if p := filepath.Join(root, v.Name(), r.Name()); isRepo(p) {
					out = append(out, Repo{Name: v.Name() + "/" + r.Name(), Path: p})
				}
			}
		}
	}
	return out
}
