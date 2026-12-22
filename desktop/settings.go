package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/jonezzyboy/tandem/internal/triage"
	"github.com/jonezzyboy/tandem/internal/workspace"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// version is set by scripts/build-app.sh with -ldflags "-X main.version=...".
var version = "dev"

type Settings struct {
	Theme string `json:"theme"`
	// AppIcon is an AppIcon ID, chosen apart from the theme.
	AppIcon string `json:"appIcon"`
	// Keys maps an action id to a shortcut like "meta+shift+s". Actions left
	// out use the frontend's defaults, so new actions need no migration.
	Keys map[string]string `json:"keys"`
	// Editors maps "go", "php", "js" and "other" to an editor choice; see
	// cmdPrefix in editors.go.
	Editors     map[string]string `json:"editors"`
	MergeMethod string            `json:"mergeMethod"`
	DraftPRs    bool              `json:"draftPRs"`
	Triage      triage.Config     `json:"triage"`
	Jira        JiraSettings      `json:"jira"`
	// Mode is "developer" or "tester": which sidebar and pages the app shows.
	Mode   string         `json:"mode"`
	Tester TesterSettings `json:"tester"`
	// Roots are the folders holding <vendor>/<repo> clones. Empty means
	// $TANDEM_ROOT, else ~/code, which is also what td uses.
	Roots []string `json:"roots"`
	// Notify switches each notification kind on or off.
	Notify map[string]bool `json:"notify"`
	// SetupSeen is set once the first-run checklist has been closed.
	SetupSeen bool `json:"setupSeen"`
	// AutoUpdate installs new releases as they're found; they take effect
	// on the next restart.
	AutoUpdate bool `json:"autoUpdate"`
}

// JiraSettings holds the Atlassian account; its API token is in the Keychain.
type JiraSettings struct {
	Email string `json:"email"`
	// Site is the Jira Cloud address searched for tickets to test, e.g.
	// https://acme.atlassian.net.
	Site string `json:"site"`
	// OnPRs and OnMerged are the statuses a change's ticket moves to when its
	// PRs open and when its merge train finishes; "" leaves it alone.
	OnPRs    string `json:"onPRs"`
	OnMerged string `json:"onMerged"`
}

// TesterSettings are the Jira statuses whose tickets are ready to test; the
// verdicts are each ticket's own transitions out of them.
type TesterSettings struct {
	Statuses     []string `json:"statuses"`
	CloneMissing bool     `json:"cloneMissing"`
	// AlsoBuild adds builds from other repos whenever a repo is under test.
	AlsoBuild []AlsoBuild `json:"alsoBuild"`
}

// AlsoBuild is a package to build, as "vendor/repo" or "vendor/repo/dir",
// whenever the repo When is under test.
type AlsoBuild struct {
	When  string `json:"when"`
	Build string `json:"build"`
}

// theme is a theme's window background and whether macOS should draw it dark.
type theme struct {
	bg   options.RGBA
	dark bool
}

// Keep in sync with the [data-theme] blocks in frontend/src/themes.css.
var themes = map[string]theme{
	"graphite":  {options.RGBA{R: 17, G: 18, B: 22, A: 255}, true},
	"midnight":  {options.RGBA{R: 14, G: 19, B: 32, A: 255}, true},
	"forest":    {options.RGBA{R: 16, G: 21, B: 18, A: 255}, true},
	"contrast":  {options.RGBA{R: 0, G: 0, B: 0, A: 255}, true},
	"paper":     {options.RGBA{R: 243, G: 241, B: 234, A: 255}, false},
	"cyperbunk": {options.RGBA{R: 13, G: 8, B: 22, A: 255}, true},
	"dalmatian": {options.RGBA{R: 251, G: 251, B: 250, A: 255}, false},
	"blueprint": {options.RGBA{R: 14, G: 39, B: 66, A: 255}, true},
	"riso":      {options.RGBA{R: 244, G: 239, B: 228, A: 255}, false},
	"abyss":     {options.RGBA{R: 4, G: 20, B: 23, A: 255}, true},
	"lacquer":   {options.RGBA{R: 13, G: 11, B: 10, A: 255}, true},
	"brutal":    {options.RGBA{R: 255, G: 244, B: 224, A: 255}, false},
}

func defaultSettings() Settings {
	return normalize(Settings{Theme: "graphite", MergeMethod: "squash", DraftPRs: true, Tester: TesterSettings{CloneMissing: true}})
}

const (
	bundleID    = "com.openbyte.tandem"
	oldBundleID = "com.alanjones.tandem"
)

// settingsPath is ~/Library/Application Support/com.openbyte.tandem/settings.json,
// or $TANDEM_CONFIG_DIR/settings.json when set. The folder is named for the
// bundle ID: "Tandem" is already used by an unrelated app.
func settingsPath() (string, error) {
	if dir := os.Getenv("TANDEM_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, bundleID, "settings.json"), nil
}

// adoptOldConfig moves the folder saved under the app's former bundle ID to
// the current one, once, so settings and window size carry over.
func adoptOldConfig(base string) {
	if os.Getenv("TANDEM_CONFIG_DIR") != "" {
		return
	}
	dst := filepath.Join(base, bundleID)
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		return
	}
	os.Rename(filepath.Join(base, oldBundleID), dst)
}

// loadSettings falls back to defaults for a missing or unreadable file, so a
// bad edit never stops the app from starting.
func loadSettings() Settings {
	s := defaultSettings()
	path, err := settingsPath()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	if json.Unmarshal(data, &s) != nil {
		// Set aside so the next save can't replace the user's settings with defaults.
		os.Rename(path, path+".bad")
		return defaultSettings()
	}
	return normalize(s)
}

func normalize(s Settings) Settings {
	if _, ok := themes[s.Theme]; !ok && s.Theme != "system" {
		s.Theme = "graphite"
	}
	if !knownIcon(s.AppIcon) {
		s.AppIcon = ""
	}
	switch s.MergeMethod {
	case "squash", "merge", "rebase":
	default:
		s.MergeMethod = "squash"
	}
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	editors := map[string]string{}
	for _, lang := range languages {
		choice := strings.TrimSpace(s.Editors[lang])
		if choice == "" {
			choice = defaultEditors[lang]
		}
		editors[lang] = choice
	}
	s.Editors = editors
	s.Triage = s.Triage.Normalize()
	if s.Mode != "tester" {
		s.Mode = "developer"
	}
	// Requests carry the API token, so http:// is upgraded rather than kept.
	s.Jira.Site = strings.TrimRight(strings.TrimSpace(s.Jira.Site), "/")
	if len(s.Jira.Site) >= 7 && strings.EqualFold(s.Jira.Site[:7], "http://") {
		s.Jira.Site = s.Jira.Site[7:]
	}
	if s.Jira.Site != "" && !strings.Contains(s.Jira.Site, "://") {
		s.Jira.Site = "https://" + s.Jira.Site
	}
	t := &s.Tester
	var statuses []string
	for _, st := range t.Statuses {
		if st = strings.TrimSpace(st); st != "" && !slices.Contains(statuses, st) {
			statuses = append(statuses, st)
		}
	}
	if statuses == nil {
		statuses = []string{}
	}
	t.Statuses = statuses
	also := []AlsoBuild{}
	for _, b := range t.AlsoBuild {
		b = AlsoBuild{strings.Trim(strings.TrimSpace(b.When), "/"), strings.Trim(strings.TrimSpace(b.Build), "/")}
		if strings.Count(b.When, "/") == 1 && strings.Count(b.Build, "/") >= 1 && !slices.Contains(also, b) {
			also = append(also, b)
		}
	}
	t.AlsoBuild = also
	var roots []string
	for _, r := range s.Roots {
		if r = expandHome(strings.TrimSpace(r)); r != "" && !slices.Contains(roots, r) {
			roots = append(roots, r)
		}
	}
	if roots == nil {
		roots = []string{}
	}
	s.Roots = roots
	notify := map[string]bool{}
	for _, k := range notifyKinds {
		on, set := s.Notify[k]
		notify[k] = on || !set
	}
	s.Notify = notify
	return s
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home := workspace.UserHome()
		path = filepath.Join(home, path[1:])
	}
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

func saveSettings(s Settings) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return change.WriteFile(path, append(data, '\n'))
}

// systemDark reports macOS dark mode. AppleInterfaceStyle is only set in dark
// mode, so a failed read means light.
func systemDark() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleInterfaceStyle").Output()
	return err == nil && strings.TrimSpace(string(out)) == "Dark"
}

func resolveTheme(name string) theme {
	if name == "system" {
		if systemDark() {
			return themes["graphite"]
		}
		return themes["paper"]
	}
	if t, ok := themes[name]; ok {
		return t
	}
	return themes["graphite"]
}

// windowLook is the startup background and appearance, so the first frame is
// already the saved theme rather than a flash of the default.
func windowLook(s Settings) (*options.RGBA, mac.AppearanceType) {
	t := resolveTheme(s.Theme)
	bg := t.bg
	if s.Theme == "system" {
		return &bg, mac.DefaultAppearance
	}
	if t.dark {
		return &bg, mac.NSAppearanceNameDarkAqua
	}
	return &bg, mac.NSAppearanceNameAqua
}

func (a *App) Settings() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

func (a *App) SaveSettings(s Settings) (Settings, error) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.storeSettings(s)
}

func (a *App) storeSettings(s Settings) (Settings, error) {
	s = normalize(s)
	// Only new roots are checked: one already saved may sit on a drive that's unplugged now.
	old := a.Settings().Roots
	for _, r := range s.Roots {
		if slices.Contains(old, r) {
			continue
		}
		if fi, err := os.Stat(r); err != nil || !fi.IsDir() {
			return a.Settings(), fmt.Errorf("%s is not a folder", r)
		}
	}
	if err := saveSettings(s); err != nil {
		return a.Settings(), err
	}
	a.mu.Lock()
	prevIcon := a.settings.AppIcon
	a.settings = s
	a.mu.Unlock()
	if !slices.Equal(old, s.Roots) {
		a.reopen()
	}
	if a.ctx != nil {
		if s.AppIcon != prevIcon {
			applyAppIcon(s.AppIcon)
		}
		bg := resolveTheme(s.Theme).bg
		runtime.WindowSetBackgroundColour(a.ctx, bg.R, bg.G, bg.B, bg.A)
	}
	return s, nil
}

// TestTriage runs cfg's model once, so Settings can show it works before a
// train depends on it.
func (a *App) TestTriage(cfg triage.Config) (string, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	cfg = cfg.Normalize()
	start := time.Now()
	if _, err := triage.New(cfg).Check(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s answered in %.1fs", cfg.Model, time.Since(start).Seconds()), nil
}

func (a *App) SettingsPath() string {
	p, _ := settingsPath()
	return p
}

// SystemDark lets the frontend resolve the "system" theme; the webview's own
// prefers-color-scheme follows the window's forced appearance, not macOS.
func (a *App) SystemDark() bool {
	return systemDark()
}

func (a *App) Version() string {
	return version
}

// TandemHome is where changes are recorded.
func (a *App) TandemHome() string {
	return a.store.Home
}

type Account struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl"`
	Error     string `json:"error"`
}

// Account is the GitHub user gh is signed in as, looked up once per launch.
func (a *App) Account() Account {
	a.mu.Lock()
	cached := a.account
	a.mu.Unlock()
	if cached != nil {
		return *cached
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	u, err := gh.CurrentUser(ctx)
	acc := Account{Login: u.Login, Name: u.Name, AvatarURL: u.AvatarURL}
	if err != nil && sandboxed() {
		acc.Error = "not signed in to GitHub"
		if gh.Signed() {
			acc.Error = "GitHub: " + err.Error()
		}
		return acc
	}
	if err != nil {
		acc.Error = "gh is not signed in: run gh auth login"
		var ee *exec.Error
		if errors.As(err, &ee) || errors.Is(err, fs.ErrNotExist) {
			acc.Error = "gh is not installed"
		}
		return acc
	}
	a.mu.Lock()
	a.account = &acc
	a.mu.Unlock()
	return acc
}
