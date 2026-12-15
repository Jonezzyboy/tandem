package core

import (
	"bufio"
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/graph"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// APIChange is an exported Go declaration a branch removes or changes the
// type of. Name is "Decl" or "Type.Member"; After is "" when it was removed.
type APIChange struct {
	Module string `json:"module"`
	Pkg    string `json:"pkg"`
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Use is a line in another repo that names a changed declaration, in a file
// that imports its package.
type Use struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type Consumer struct {
	Repo string `json:"repo"`
	Dir  string `json:"dir"`
	Uses []Use  `json:"uses"`
}

const maxUses = 20

// APIChanges compares the exported API of each importable Go package the
// branch touches in the repo at dir, between its fork point and its tip.
func APIChanges(ctx context.Context, dir, baseRef, branch string) ([]APIChange, error) {
	m, _ := graph.ReadManifest(dir)
	var mods []graph.Package
	for _, p := range m.Provides {
		if p.Kind == graph.Go {
			mods = append(mods, p)
		}
	}
	if len(mods) == 0 {
		return nil, nil
	}
	fork, err := gitx.Run(ctx, dir, "merge-base", baseRef, branch)
	if err != nil {
		return nil, err
	}
	names, err := gitx.Run(ctx, dir, "-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", fork, branch, "--", "*.go")
	if err != nil {
		return nil, err
	}
	var dirs []string
	for name := range strings.Lines(names) {
		name = strings.TrimSpace(name)
		if importable(name) && !slices.Contains(dirs, path.Dir(name)) {
			dirs = append(dirs, path.Dir(name))
		}
	}
	slices.Sort(dirs)
	var out []APIChange
	for _, d := range dirs {
		mod, pkg := importPath(mods, d)
		if pkg == "" {
			continue
		}
		before := apiAt(ctx, dir, fork, d)
		after := apiAt(ctx, dir, branch, d)
		for _, k := range slices.Sorted(maps.Keys(before)) {
			owner, _, member := strings.Cut(k, ".")
			if _, ok := after[owner]; member && !ok {
				continue // the whole type went, and is reported once
			}
			if a, ok := after[k]; !ok || a != before[k] {
				out = append(out, APIChange{Module: mod, Pkg: pkg, Name: k, Before: before[k], After: a})
			}
		}
	}
	return out, nil
}

// importable drops what other modules can't import: tests, internal and vendored packages.
func importable(name string) bool {
	if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
		return false
	}
	for seg := range strings.SplitSeq(path.Dir(name), "/") {
		if seg == "internal" || seg == "vendor" || seg == "testdata" {
			return false
		}
	}
	return true
}

// importPath maps a package dir in the repo to the module that holds it and its import path.
func importPath(mods []graph.Package, dir string) (string, string) {
	var best graph.Package
	found := false
	for _, m := range mods {
		if (m.Dir == "" || dir == m.Dir || strings.HasPrefix(dir, m.Dir+"/")) && (!found || len(m.Dir) > len(best.Dir)) {
			best, found = m, true
		}
	}
	if !found {
		return "", ""
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(dir, best.Dir), "/")
	if rel == "." || rel == "" {
		return best.Name, best.Name
	}
	return best.Name, best.Name + "/" + rel
}

// apiAt lists the exported declarations of the package in dir at rev, each
// with its type. A main package or one missing at rev has none.
func apiAt(ctx context.Context, repo, rev, dir string) map[string]string {
	args := []string{"ls-tree", "--name-only", rev}
	if dir != "." {
		args = append(args, dir+"/")
	}
	files, err := gitx.Run(ctx, repo, args...)
	if err != nil {
		return nil
	}
	var names []string
	for name := range strings.Lines(files) {
		if name = strings.TrimSpace(name); importable(name) {
			names = append(names, name)
		}
	}
	srcs := catFiles(ctx, repo, rev, names)
	api := map[string]string{}
	fset := token.NewFileSet()
	var lib, cmd bool
	for _, name := range names {
		src, ok := srcs[name]
		if !ok {
			continue
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		// A library can hold a package main generator behind //go:build ignore.
		if f.Name.Name == "main" {
			cmd = true
			continue
		}
		lib = true
		addDecls(fset, f, api)
	}
	if cmd && !lib {
		return nil
	}
	return api
}

// catFiles reads each path's blob at rev through one git cat-file process.
// A path missing at rev, or not a blob, is left out.
func catFiles(ctx context.Context, repo, rev string, paths []string) map[string]string {
	out := map[string]string{}
	if len(paths) == 0 {
		return out
	}
	var in strings.Builder
	for _, p := range paths {
		in.WriteString(rev + ":" + p + "\n")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "--batch")
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdin = strings.NewReader(in.String())
	data, err := cmd.Output()
	if err != nil {
		return out
	}
	r := bufio.NewReader(bytes.NewReader(data))
	for _, p := range paths {
		header, err := r.ReadString('\n')
		if err != nil {
			break
		}
		f := strings.Fields(header)
		if len(f) != 3 {
			continue
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			break
		}
		body := make([]byte, size+1)
		if _, err := io.ReadFull(r, body); err != nil {
			break
		}
		if f[1] == "blob" {
			out[p] = string(body[:size])
		}
	}
	return out
}

func addDecls(fset *token.FileSet, f *ast.File, api map[string]string) {
	str := func(n ast.Node) string {
		var b strings.Builder
		printer.Fprint(&b, fset, n)
		return b.String()
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if !d.Name.IsExported() {
				continue
			}
			key := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				recv := recvName(d.Recv.List[0].Type)
				if !ast.IsExported(recv) {
					continue
				}
				key = recv + "." + key
			}
			api[key] = funcSig(str, d.Type)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() {
						addType(str, s, api)
					}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if n.IsExported() {
							sig := d.Tok.String()
							if s.Type != nil {
								sig += " " + str(s.Type)
							}
							api[n.Name] = sig
						}
					}
				}
			}
		}
	}
}

// addType records a struct's or interface's members on their own, so one
// removed field is reported as that field rather than the whole type.
func addType(str func(ast.Node) string, s *ast.TypeSpec, api map[string]string) {
	name := s.Name.Name
	switch t := s.Type.(type) {
	case *ast.StructType:
		api[name] = "struct"
		for _, f := range t.Fields.List {
			for _, n := range f.Names {
				if n.IsExported() {
					api[name+"."+n.Name] = str(f.Type)
				}
			}
		}
	case *ast.InterfaceType:
		api[name] = "interface"
		for _, f := range t.Methods.List {
			if ft, ok := f.Type.(*ast.FuncType); ok {
				for _, n := range f.Names {
					if n.IsExported() {
						api[name+"."+n.Name] = funcSig(str, ft)
					}
				}
			}
		}
	default:
		api[name] = "type " + str(s.Type)
	}
}

// funcSig prints a signature without parameter names, which callers don't depend on.
func funcSig(str func(ast.Node) string, t *ast.FuncType) string {
	types := func(fl *ast.FieldList) string {
		var out []string
		if fl != nil {
			for _, f := range fl.List {
				for range max(1, len(f.Names)) {
					out = append(out, str(f.Type))
				}
			}
		}
		return strings.Join(out, ", ")
	}
	sig := "func"
	if t.TypeParams != nil {
		sig += "[" + types(t.TypeParams) + "]"
	}
	sig += "(" + types(t.Params) + ")"
	if res := types(t.Results); res != "" {
		sig += " (" + res + ")"
	}
	return sig
}

func recvName(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

// FindUses searches every repo that requires a changed module for lines
// naming what changed, in files that import its package. It returns the repos
// with uses and how many repos require the modules at all.
func FindUses(ctx context.Context, repos []workspace.Repo, changes []APIChange) ([]Consumer, int) {
	mods := map[string]bool{}
	for _, c := range changes {
		mods[c.Module] = true
	}
	var mu sync.Mutex
	var out []Consumer
	checked := 0
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, r := range repos {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			m, _ := graph.ReadManifest(r.Path)
			required := map[string]bool{}
			for _, p := range m.Requires {
				if mods[p.Name] {
					required[p.Name] = true
				}
			}
			if len(required) == 0 {
				return
			}
			uses := usesIn(ctx, r.Path, changes, required)
			mu.Lock()
			defer mu.Unlock()
			checked++
			if len(uses) > 0 {
				out = append(out, Consumer{Repo: r.Name, Dir: r.Path, Uses: uses})
			}
		})
	}
	wg.Wait()
	slices.SortFunc(out, func(a, b Consumer) int { return strings.Compare(a.Repo, b.Repo) })
	return out, checked
}

func usesIn(ctx context.Context, dir string, changes []APIChange, required map[string]bool) []Use {
	idents := map[string][]string{}
	for _, c := range changes {
		if required[c.Module] {
			id := c.Name[strings.LastIndex(c.Name, ".")+1:]
			if !slices.Contains(idents[c.Pkg], id) {
				idents[c.Pkg] = append(idents[c.Pkg], id)
			}
		}
	}
	var uses []Use
	for _, pkg := range slices.Sorted(maps.Keys(idents)) {
		ids := idents[pkg]
		// git grep exits 1 when nothing matches, so an error here means no files.
		files, _ := gitx.Run(ctx, dir, "grep", "--untracked", "-l", "-F", strconv.Quote(pkg), "--", "*.go", ":!vendor")
		if files == "" {
			continue
		}
		args := []string{"grep", "--untracked", "-n", "-w", "-E", strings.Join(ids, "|"), "--"}
		args = append(args, strings.Split(files, "\n")...)
		lines, _ := gitx.Run(ctx, dir, args...)
		for l := range strings.Lines(lines) {
			file, rest, _ := strings.Cut(strings.TrimRight(l, "\n"), ":")
			num, text, _ := strings.Cut(rest, ":")
			n, err := strconv.Atoi(num)
			if err != nil {
				continue
			}
			uses = append(uses, Use{File: file, Line: n, Text: truncate(strings.TrimSpace(text), 160)})
			if len(uses) == maxUses {
				return uses
			}
		}
	}
	return uses
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
