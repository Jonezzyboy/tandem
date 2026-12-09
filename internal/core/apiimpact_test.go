package core

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jonezzyboy/tandem/internal/workspace"
)

func TestAPIChangesAndUses(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	lib := filepath.Join(root, "acme", "lib")
	app := filepath.Join(root, "acme", "app")
	git := func(dir string, args ...string) {
		run(t, dir, "git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
	}

	write(t, filepath.Join(lib, "go.mod"), "module example.com/lib\n\ngo 1.22\n", 0o644)
	write(t, filepath.Join(lib, "p", "p.go"), `package p

type Policy struct {
	MaxBackoff int
	Name       string
}

func (x *Policy) GetMaxBackoff() int { return x.MaxBackoff }

func New(a int) *Policy { return nil }

type Gone struct{ A int }
`, 0o644)
	write(t, filepath.Join(lib, "internal", "x", "x.go"), "package x\n\nfunc Hidden() {}\n", 0o644)
	write(t, filepath.Join(lib, "p", "gen.go"), "//go:build ignore\n\npackage main\n\nfunc main() {}\n", 0o644)
	git(lib, "init", "-q", "-b", "main")
	git(lib, "add", ".")
	git(lib, "commit", "-qm", "base")
	git(lib, "switch", "-qc", "X-1")
	write(t, filepath.Join(lib, "p", "p.go"), `package p

type Policy struct {
	MaxDelay int
	Name     string
}

func (x *Policy) GetMaxDelay() int { return x.MaxDelay }

func New(b int) *Policy { return nil }
`, 0o644)
	write(t, filepath.Join(lib, "internal", "x", "x.go"), "package x\n", 0o644)
	git(lib, "commit", "-qam", "rename")

	changes, err := APIChanges(ctx, lib, "main", "X-1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range changes {
		got = append(got, fmt.Sprintf("%s %s %q→%q", c.Pkg, c.Name, c.Before, c.After))
	}
	want := []string{
		`example.com/lib/p Gone "struct"→""`,
		`example.com/lib/p Policy.GetMaxBackoff "func() (int)"→""`,
		`example.com/lib/p Policy.MaxBackoff "int"→""`,
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("changes:\n got %q\nwant %q", got, want)
	}

	write(t, filepath.Join(app, "go.mod"), "module example.com/app\n\ngo 1.22\n\nrequire example.com/lib v0.1.0\n", 0o644)
	write(t, filepath.Join(app, "main.go"), "package main\n\nimport \"example.com/lib/p\"\n\nfunc main() {\n\tx := p.New(1)\n\t_ = x.GetMaxBackoff()\n}\n", 0o644)
	write(t, filepath.Join(app, "other.go"), "package main\n\n// MaxBackoff here doesn't import p\n", 0o644)
	git(app, "init", "-q", "-b", "main")

	users, checked := FindUses(ctx, workspace.List([]string{root}), changes)
	if checked != 1 || len(users) != 1 || users[0].Repo != "acme/app" {
		t.Fatalf("users = %+v, checked %d", users, checked)
	}
	if u := users[0].Uses; len(u) != 1 || u[0].File != "main.go" || u[0].Line != 7 || u[0].Text != "_ = x.GetMaxBackoff()" {
		t.Errorf("uses = %+v", u)
	}
}
