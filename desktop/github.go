package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/gh"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// githubClientID is the OAuth app's client ID, set at build time with
// -ldflags "-X main.githubClientID=...". The app must have Device Flow enabled.
var githubClientID = ""

// workflow lets a push touch .github/workflows, which GitHub refuses OAuth
// tokens without.
const githubScopes = "repo read:org workflow"

var githubBase = "https://github.com"

// The GitHub token the sandboxed app signed in with lives in the Keychain
// under this service and account.
const (
	githubKeychain = bundleID + ".github"
	githubAccount  = "token"
)

type DeviceCode struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	DeviceCode      string `json:"deviceCode"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expiresIn"`
}

// errUnreachable is a failure to reach GitHub that may pass, unlike a refusal.
var errUnreachable = errors.New("couldn't reach GitHub")

func githubPost(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, githubBase+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("%w: %s", errUnreachable, resp.Status)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("GitHub sign-in: %s %s", resp.Status, strings.TrimSpace(e.Error+" "+e.Description))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GitHubSignIn starts GitHub's device flow and opens the page where the user
// enters the code it returns.
func (a *App) GitHubSignIn() (DeviceCode, error) {
	if githubClientID == "" {
		return DeviceCode{}, errors.New("this build has no GitHub client ID")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	var r struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		Interval        int    `json:"interval"`
		ExpiresIn       int    `json:"expires_in"`
	}
	if err := githubPost(ctx, "/login/device/code", url.Values{"client_id": {githubClientID}, "scope": {githubScopes}}, &r); err != nil {
		return DeviceCode{}, err
	}
	if r.DeviceCode == "" {
		return DeviceCode{}, errors.New("GitHub sign-in: no device code came back")
	}
	runtime.BrowserOpenURL(a.ctx, r.VerificationURI)
	return DeviceCode{UserCode: r.UserCode, VerificationURI: r.VerificationURI, DeviceCode: r.DeviceCode, Interval: r.Interval, ExpiresIn: r.ExpiresIn}, nil
}

// GitHubSignInWait waits for the user to enter the code, then keeps the token
// and starts using it.
func (a *App) GitHubSignInWait(dc DeviceCode) (Account, error) {
	token, err := pollDeviceToken(a.ctx, dc)
	if err != nil {
		return Account{}, err
	}
	if err := keychainSet(githubKeychain, githubAccount, token); err != nil {
		return Account{}, err
	}
	a.useGitHubToken(token)
	a.forgetInbox()
	return a.Account(), nil
}

func pollDeviceToken(ctx context.Context, dc DeviceCode) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(max(dc.ExpiresIn, 60))*time.Second)
	defer cancel()
	interval := time.Duration(max(dc.Interval, 1)) * time.Second
	form := url.Values{
		"client_id":   {githubClientID},
		"device_code": {dc.DeviceCode},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
	}
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("the sign-in code expired: start again")
		case <-time.After(interval):
		}
		var r struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
			Interval    int    `json:"interval"`
		}
		err := githubPost(ctx, "/login/oauth/access_token", form, &r)
		if errors.Is(err, errUnreachable) {
			continue
		}
		if err != nil {
			return "", err
		}
		switch r.Error {
		case "":
			if r.AccessToken == "" {
				return "", errors.New("GitHub sign-in: no token came back")
			}
			return r.AccessToken, nil
		case "authorization_pending":
		case "slow_down":
			interval = time.Duration(max(r.Interval, int(interval/time.Second)+5)) * time.Second
		case "expired_token":
			return "", errors.New("the sign-in code expired: start again")
		case "access_denied":
			return "", errors.New("GitHub sign-in was cancelled")
		default:
			return "", fmt.Errorf("GitHub sign-in: %s", r.Error)
		}
	}
}

// GitHubAccessURL is the GitHub page where the user asks an organization to
// approve Tandem's OAuth app.
func (a *App) GitHubAccessURL() string {
	if githubClientID == "" {
		return ""
	}
	return "https://github.com/settings/connections/applications/" + githubClientID
}

// GitHubSignOut forgets the token and the PRs read with it.
func (a *App) GitHubSignOut() error {
	if err := keychainDelete(githubKeychain, githubAccount); err != nil {
		return fmt.Errorf("still signed in, as the token couldn't be removed: %w", err)
	}
	a.useGitHubToken("")
	a.mu.Lock()
	a.prs, a.prsAt = nil, time.Time{}
	a.mu.Unlock()
	a.forgetInbox()
	a.fetchInbox()
	return nil
}

// useGitHubToken points gh and git at token; "" signs out.
func (a *App) useGitHubToken(token string) {
	gh.UseToken(token)
	a.mu.Lock()
	a.account = nil
	a.mu.Unlock()
	var user *gh.User
	if token != "" {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		u, err := gh.CurrentUser(ctx)
		cancel()
		if err == nil {
			user = &u
		}
	}
	configureGit(token, user)
}
