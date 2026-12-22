package main

import (
	"errors"
	"io/fs"
	"os"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/workspace"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// codeRoots are the folders searched for clones: the ones chosen in Settings,
// else $TANDEM_ROOT or ~/code.
func (a *App) codeRoots() []string {
	if a.Demo() {
		return a.roots
	}
	if r := a.Settings().Roots; len(r) > 0 {
		return r
	}
	return a.roots
}

type RootInfo struct {
	Path  string `json:"path"`
	Repos int    `json:"repos"`
	// Blocked means macOS won't let the app read the folder until it's chosen again.
	Blocked bool `json:"blocked"`
}

// CodeRoots lists the folders searched for clones, each with how many repos it holds.
func (a *App) CodeRoots() []RootInfo {
	roots := a.codeRoots()
	out := make([]RootInfo, len(roots))
	for i, r := range roots {
		_, err := os.ReadDir(r)
		out[i] = RootInfo{Path: r, Repos: len(workspace.List([]string{r})), Blocked: errors.Is(err, fs.ErrPermission)}
	}
	return out
}

// DefaultRoots are the folders used when Settings chooses none.
func (a *App) DefaultRoots() []string {
	if a.Demo() {
		return workspace.Roots()
	}
	return a.roots
}

// changeHome is where the app records changes for roots, the folders chosen in
// Settings. Outside the sandbox that's wherever td does.
func changeHome(roots []string) string {
	if !sandboxed() || len(roots) == 0 {
		return workspace.Home()
	}
	return workspace.HomeIn(roots)
}

// reopen reads the change records again after the sandboxed app's folders, or
// its access to them, change.
func (a *App) reopen() {
	if !sandboxed() || a.Demo() || a.ctx == nil {
		return
	}
	if home := changeHome(a.Settings().Roots); home != a.store.Home {
		a.switchTo(change.Store{Home: home}, a.roots, false)
	} else {
		a.loadCached()
	}
	a.emit("changes", a.Changes())
	go a.refreshAll()
}

// notGranted reports whether err is only the sandboxed app not having been
// granted a folder yet, which Setup asks for.
func notGranted(err error) bool {
	return sandboxed() && errors.Is(err, fs.ErrPermission)
}

// ChooseFolder asks for a folder and keeps access to it; "" means the dialog
// was cancelled.
func (a *App) ChooseFolder(title string) (string, error) {
	path, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil || path == "" {
		return path, err
	}
	if err := rememberFolder(path); err != nil {
		return path, err
	}
	a.reopen()
	return path, nil
}
