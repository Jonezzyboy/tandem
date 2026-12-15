package testrun

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// BuildTarget is a package in a repo with a build script.
type BuildTarget struct {
	Repo string `json:"repo"`
	// Dir is the package's directory, relative to the repo; "" is its root.
	Dir string `json:"dir"`
	// Name is the package's name; Deps are the packages it depends on.
	Name string   `json:"name"`
	Deps []string `json:"-"`
}

// buildDepth is how many directories deep packages are looked for, enough for
// layouts such as desktop/frontend.
const buildDepth = 3

var skipDirs = map[string]bool{"node_modules": true, ".git": true, "vendor": true, "dist": true, "build": true, ".next": true, ".svelte-kit": true}

// FindBuilds lists the packages under root whose package.json has a build
// script, shallowest first.
func FindBuilds(repo, root string) []BuildTarget {
	var out []BuildTarget
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.Count(rel, string(filepath.Separator)) >= buildDepth) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "package.json" {
			return nil
		}
		if pkg, ok := readPackage(path); ok && pkg.Scripts["build"] != "" {
			dir := filepath.ToSlash(filepath.Dir(rel))
			if dir == "." {
				dir = ""
			}
			out = append(out, BuildTarget{Repo: repo, Dir: dir, Name: pkg.Name, Deps: pkg.deps()})
		}
		return nil
	})
	slices.SortStableFunc(out, func(x, y BuildTarget) int { return depth(x.Dir) - depth(y.Dir) })
	return out
}

func depth(dir string) int {
	if dir == "" {
		return 0
	}
	return strings.Count(dir, "/") + 1
}

type packageJSON struct {
	Name            string            `json:"name"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func (p packageJSON) deps() []string {
	return append(slices.Collect(maps.Keys(p.Dependencies)), slices.Collect(maps.Keys(p.DevDependencies))...)
}

func readPackage(path string) (packageJSON, bool) {
	var pkg packageJSON
	data, err := os.ReadFile(path)
	return pkg, err == nil && json.Unmarshal(data, &pkg) == nil
}

// Package is the name of the package.json in dir and the packages it depends on.
func Package(dir string) (name string, deps []string) {
	pkg, _ := readPackage(filepath.Join(dir, "package.json"))
	return pkg.Name, pkg.deps()
}

// OrderBuilds puts each target after the targets it depends on, keeping the
// given order otherwise; a dependency cycle keeps its given order.
func OrderBuilds(ts []BuildTarget) []BuildTarget {
	out := make([]BuildTarget, 0, len(ts))
	left := slices.Clone(ts)
	for len(left) > 0 {
		i := slices.IndexFunc(left, func(t BuildTarget) bool {
			return !slices.ContainsFunc(left, func(o BuildTarget) bool { return o.Name != "" && slices.Contains(t.Deps, o.Name) })
		})
		i = max(i, 0)
		out = append(out, left[i])
		left = slices.Delete(left, i, i+1)
	}
	return out
}

// Build installs the package in dir's dependencies and runs its build script,
// sending each line of output to onLine as it comes. npm is the command run;
// the zero value picks npm, pnpm or yarn by the lockfile the repo keeps.
func Build(ctx context.Context, dir, npm string, onLine func(string)) error {
	tool := npm
	if tool == "" {
		tool = manager(dir)
	}
	install := []string{"install", "--no-save", "--no-audit", "--no-fund"}
	// Installs never rewrite the lockfile, which would leave the repo dirty and block going back to main.
	switch {
	case tool == "pnpm" || tool == "yarn":
		install = []string{"install", "--frozen-lockfile"}
	// npm ci needs the lockfile beside package.json, not one in a folder above.
	case exists(filepath.Join(dir, "package-lock.json")):
		install = []string{"ci", "--no-audit", "--no-fund"}
	}
	if _, err := exec.LookPath(tool); err != nil {
		return fmt.Errorf("this package uses %s, which isn't installed on this Mac: ask a developer to set it up", filepath.Base(tool))
	}
	for _, args := range [][]string{install, {"run", "build"}} {
		onLine("$ " + filepath.Base(tool) + " " + strings.Join(args, " "))
		if err := Stream(ctx, dir, tool, args, onLine); err != nil {
			return err
		}
	}
	return nil
}

// manager is the package manager whose lockfile sits in dir or the nearest
// folder above it, up to the repo's root: npm when there is none.
func manager(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		for _, m := range []struct{ file, tool string }{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"package-lock.json", "npm"}} {
			if exists(filepath.Join(d, m.file)) {
				return m.tool
			}
		}
		if exists(filepath.Join(d, ".git")) || filepath.Dir(d) == d {
			return "npm"
		}
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Stream runs name in dir, passing each line of its combined output to onLine.
func Stream(ctx context.Context, dir, name string, args []string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// Children (npm's node, brew's curl) hold the output open, so stopping must kill the whole group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			onLine(sc.Text())
		}
		io.Copy(io.Discard, r)
	})
	err := cmd.Wait()
	w.Close()
	wg.Wait()
	return err
}
