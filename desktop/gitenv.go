package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/gitx"
	"github.com/jonezzyboy/tandem/internal/workspace"
)

// sandboxGitConfig replaces ~/.gitconfig, which the sandbox can't read. SSH
// keys are out of reach too, so GitHub remotes go over HTTPS, authenticated
// with the GitHub sign-in's token, kept in a file beside the config so it isn't
// in the environment of every hook git runs. The identity is a separate file so
// a launch that can't reach GitHub keeps the last one.
const sandboxGitConfig = `[url "https://github.com/"]
	insteadOf = git@github.com:
	insteadOf = ssh://git@github.com/
[credential "https://github.com"]
	helper =
	helper = "!f() { test \"$1\" = get && cat \"${GIT_CONFIG_GLOBAL%/*}/credential\" 2>/dev/null; }; f"
[include]
	path = identity
`

// sandboxed reports whether macOS gave the app a container for its $HOME.
var sandboxed = func() bool {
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

func useBundledGit() {
	if p := bundledGit(); p != "" {
		gitx.Bin = p
		// git runs git-upload-pack and git-receive-pack from PATH for a local
		// remote, and the sandbox can't run /usr/bin's.
		os.Setenv("PATH", filepath.Dir(p)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
}

func gitConfigDir() (string, error) {
	p, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(p), nil
}

// configureGit gives the sandboxed app's git its config, token and, when user
// is known, identity; token "" signs out.
func configureGit(token string, user *gh.User) {
	if !sandboxed() {
		return
	}
	dir, err := gitConfigDir()
	if err == nil {
		err = writeGitConfig(dir, token, user)
	}
	if err != nil {
		log.Printf("git config: %v", err)
		return
	}
	gitx.SetEnv([]string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig"),
	})
}

func writeGitConfig(dir, token string, user *gh.User) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeChanged(filepath.Join(dir, "gitconfig"), sandboxGitConfig); err != nil {
		return err
	}
	identity, credential := filepath.Join(dir, "identity"), filepath.Join(dir, "credential")
	if token == "" {
		for _, f := range []string{identity, credential} {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	}
	if err := writeChanged(credential, "username=x-access-token\npassword="+token+"\n"); err != nil {
		return err
	}
	if user != nil {
		return writeChanged(identity, gitIdentity(*user))
	}
	return nil
}

// writeChanged leaves a file alone when it already holds data, since a git
// running meanwhile would read it half-written.
func writeChanged(path, data string) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == data {
		return nil
	}
	return os.WriteFile(path, []byte(data), 0o600)
}

// gitIdentity uses GitHub's noreply address when the account's email is
// private, so commits still link to the account.
func gitIdentity(u gh.User) string {
	name := u.Name
	if name == "" {
		name = u.Login
	}
	email := u.Email
	if email == "" {
		email = fmt.Sprintf("%d+%s@users.noreply.github.com", u.ID, u.Login)
	}
	q := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return fmt.Sprintf("[user]\n\tname = \"%s\"\n\temail = \"%s\"\n", q.Replace(name), q.Replace(email))
}
