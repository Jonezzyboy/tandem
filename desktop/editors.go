package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jonezzyboy/tandem/internal/graph"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// Editor choices are an app ID from knownEditors, or "cmd:<command>" for a
// command run with the repo path ("cmd:" alone uses $TANDEM_EDITOR, then code).
const cmdPrefix = "cmd:"

var knownEditors = []struct{ id, name, bundle string }{
	{"goland", "GoLand", "com.jetbrains.goland"},
	{"phpstorm", "PhpStorm", "com.jetbrains.PhpStorm"},
	{"webstorm", "WebStorm", "com.jetbrains.WebStorm"},
	{"idea", "IntelliJ IDEA", "com.jetbrains.intellij"},
	{"idea-ce", "IntelliJ IDEA CE", "com.jetbrains.intellij.ce"},
	{"rustrover", "RustRover", "com.jetbrains.rustrover"},
	{"pycharm", "PyCharm", "com.jetbrains.pycharm"},
	{"vscode", "Visual Studio Code", "com.microsoft.VSCode"},
	{"cursor", "Cursor", "com.todesktop.230313mzl4w4u92"},
	{"zed", "Zed", "dev.zed.Zed"},
	{"sublime", "Sublime Text", "com.sublimetext.4"},
}

var defaultEditors = map[string]string{"go": "goland", "php": "phpstorm", "js": "webstorm", "other": cmdPrefix}

// Languages are the keys of Settings.Editors, in the order Settings shows them.
var languages = []string{"go", "php", "js", "other"}

type EditorApp struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Installed bool   `json:"installed"`
}

// findApp locates an app by bundle ID through Spotlight, falling back to the
// usual install folders (JetBrains Toolbox uses ~/Applications).
var findApp = func(bundle, name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "mdfind", "kMDItemCFBundleIdentifier == '"+bundle+"'").Output()
	if err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			if strings.HasSuffix(line, ".app") {
				return line
			}
		}
	}
	home := workspace.UserHome()
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		p := filepath.Join(dir, name+".app")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

var (
	editorsOnce sync.Once
	editorApps  []EditorApp
)

// Editors lists the known editors, found once per launch.
func (a *App) Editors() []EditorApp {
	editorsOnce.Do(func() {
		editorApps = make([]EditorApp, len(knownEditors))
		var wg sync.WaitGroup
		for i, k := range knownEditors {
			wg.Go(func() {
				p := findApp(k.bundle, k.name)
				editorApps[i] = EditorApp{ID: k.id, Name: k.name, Path: p, Installed: p != ""}
			})
		}
		wg.Wait()
	})
	return editorApps
}

func (a *App) editorApp(id string) (EditorApp, bool) {
	for _, e := range a.Editors() {
		if e.ID == id {
			return e, true
		}
	}
	return EditorApp{}, false
}

// editorCommand is how to open dir, or a file: the editor chosen for its
// repo's language, else the "other" choice when that app is missing, else
// $TANDEM_EDITOR or code.
func (a *App) editorCommand(dir string) ([]string, error) {
	editors := a.Settings().Editors
	lang := graph.Language(repoRoot(dir))
	if lang == "" {
		lang = "other"
	}
	var missing string
	for _, key := range []string{lang, "other"} {
		choice := editors[key]
		if after, ok := strings.CutPrefix(choice, cmdPrefix); ok {
			return commandFor(after, dir)
		}
		app, ok := a.editorApp(choice)
		if ok && app.Installed {
			return []string{"open", "-a", app.Path, dir}, nil
		}
		if missing == "" && ok {
			missing = app.Name
		}
	}
	if missing != "" {
		return nil, fmt.Errorf("%s isn't installed: choose another editor in Settings → Editors", missing)
	}
	return commandFor("", dir)
}

func commandFor(cmd, dir string) ([]string, error) {
	cmd = strings.TrimSpace(cmd)
	if sandboxed() {
		return sandboxedCommandFor(cmd, dir)
	}
	if cmd == "" {
		cmd = fallbackEditor()
	}
	// The shell honours quoting, as in open -a "Sublime Text".
	if name := strings.Fields(cmd)[0]; !strings.ContainsAny(name, `"'`) {
		if _, err := exec.LookPath(name); err != nil {
			return nil, fmt.Errorf("editor %q not found: set one in Settings → Editors", name)
		}
	}
	return []string{"/bin/sh", "-c", cmd + ` "$0"`, dir}, nil
}

// sandboxedCommandFor launches through Launch Services: an editor started from
// the sandboxed app as a child process would be sandboxed too.
func sandboxedCommandFor(cmd, dir string) ([]string, error) {
	if cmd != "" {
		return nil, errors.New("the App Store version of Tandem can't run editor commands: choose an app in Settings → Editors")
	}
	if p := findApp("com.microsoft.VSCode", "Visual Studio Code"); p != "" {
		return []string{"open", "-a", p, dir}, nil
	}
	return []string{"open", dir}, nil
}

// repoRoot is the git repo holding path, or path itself when it's a folder
// outside one.
func repoRoot(path string) string {
	start := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		start = filepath.Dir(path)
	}
	for d := start; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return start
		}
	}
}

// FallbackEditor is the command an empty "cmd:" choice runs.
func (a *App) FallbackEditor() string {
	return fallbackEditor()
}

func fallbackEditor() string {
	if cmd := strings.TrimSpace(os.Getenv("TANDEM_EDITOR")); cmd != "" {
		return cmd
	}
	return "code"
}
