package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// sandboxGitConfig replaces ~/.gitconfig, which the sandbox can't read. SSH
// keys are out of reach too, so GitHub remotes go over HTTPS.
const sandboxGitConfig = `[url "https://github.com/"]
	insteadOf = git@github.com:
	insteadOf = ssh://git@github.com/
`

// sandboxed reports whether macOS gave the app a container for its $HOME.
func sandboxed() bool {
	home, err := os.UserHomeDir()
	return err == nil && home != workspace.UserHome()
}

// bundledGit is the git shipped in Contents/Helpers, or "" outside a bundle
// that has one.
func bundledGit() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "..", "Helpers", "git", "bin", "git")
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		return ""
	}
	return filepath.Clean(p)
}

// useBundledGit points gitx at the bundled git, and in the sandbox at a config
// of the app's own.
func useBundledGit() {
	if p := bundledGit(); p != "" {
		gitx.Bin = p
	}
	if !sandboxed() {
		return
	}
	// TODO: identity and credentials from the GitHub sign-in (phase 2).
	cfg, err := writeGitConfig(sandboxGitConfig)
	if err != nil {
		log.Printf("git config: %v", err)
		return
	}
	gitx.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + cfg}
}

func writeGitConfig(body string) (string, error) {
	p, err := settingsPath()
	if err != nil {
		return "", err
	}
	p = filepath.Join(filepath.Dir(p), "gitconfig")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(body), 0o600)
}
