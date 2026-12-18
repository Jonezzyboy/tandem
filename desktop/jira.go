package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/jira"
)

// The Jira API token lives in the login Keychain under this service, keyed by
// the account email kept in settings.
const keychainService = bundleID + ".jira"

// jiraToken falls back to the entry saved under the former bundle ID, so a
// token saved before the rename still works.
func jiraToken(email string) string {
	if email == "" {
		return ""
	}
	for _, service := range []string{keychainService, oldBundleID + ".jira"} {
		out, err := exec.Command("security", "find-generic-password", "-s", service, "-a", email, "-w").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// saveJiraToken sends the command on stdin (security -i) so the token never
// appears in a process's arguments.
func saveJiraToken(email, token string) error {
	q := func(s string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"` }
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s " + q(keychainService) + " -a " + q(email) + " -w " + q(token) + "\n")
	out, err := cmd.CombinedOutput()
	// security -i exits 0 even when a command fails, reporting it on output.
	if msg := strings.TrimSpace(string(out)); err != nil || msg != "" {
		return errors.New("saving the token to the Keychain: " + cmp.Or(msg, fmt.Sprint(err)))
	}
	if jiraToken(email) != token {
		return errors.New("the Keychain didn't keep the token")
	}
	return nil
}

type JiraAccount struct {
	Email    string `json:"email"`
	HasToken bool   `json:"hasToken"`
}

func (a *App) JiraAccount() JiraAccount {
	email := a.Settings().Jira.Email
	return JiraAccount{Email: email, HasToken: jiraToken(email) != ""}
}

// SaveJira stores email in settings and token in the Keychain; an empty token
// keeps the one already saved for email.
func (a *App) SaveJira(email, token string) (JiraAccount, error) {
	email, token = strings.TrimSpace(email), strings.TrimSpace(token)
	if token != "" {
		if email == "" {
			return a.JiraAccount(), errors.New("enter the email of the Atlassian account the token belongs to")
		}
		if err := saveJiraToken(email, token); err != nil {
			return a.JiraAccount(), err
		}
	}
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	s := a.Settings()
	s.Jira.Email = email
	if _, err := a.storeSettings(s); err != nil {
		return a.JiraAccount(), err
	}
	return a.JiraAccount(), nil
}

type JiraTicket struct {
	Key      string `json:"key"`
	URL      string `json:"url"`
	Summary  string `json:"summary"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	Assignee string `json:"assignee"`
	Reporter string `json:"reporter"`
	// Updated is RFC 3339, or empty when Jira didn't say.
	Updated     string `json:"updated"`
	Description string `json:"description"`
	// Error says why the issue couldn't be read; Key and URL are still set.
	Error    string `json:"error"`
	NoAccess bool   `json:"noAccess"`
}

// issueRef finds the issue in a Jira link, or a bare key such as DEV-123 on
// the configured site.
func (a *App) issueRef(text string) (jira.Ref, bool) {
	if r, ok := jira.Parse(text); ok {
		return r, true
	}
	key, site := strings.ToUpper(strings.TrimSpace(text)), a.Settings().Jira.Site
	if site == "" || !jira.IsKey(key) {
		return jira.Ref{}, false
	}
	return jira.Ref{Site: site, Key: key}, true
}

// JiraLookup reads the issue a Jira link or key points at.
func (a *App) JiraLookup(link string) (JiraTicket, error) {
	r, ok := a.issueRef(link)
	if !ok {
		return JiraTicket{}, errors.New("not a Jira issue link or key")
	}
	t := JiraTicket{Key: r.Key, URL: r.URL()}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	is, err := a.jiraClient().Issue(ctx, r)
	if err != nil {
		t.Error, t.NoAccess = err.Error(), errors.Is(err, jira.ErrNoAccess)
		return t, nil
	}
	t.Summary, t.Type, t.Status, t.Priority, t.Assignee, t.Reporter, t.Description =
		is.Summary, is.Type, is.Status, is.Priority, is.Assignee, is.Reporter, is.Description
	if !is.Updated.IsZero() {
		t.Updated = is.Updated.Format(time.RFC3339)
	}
	return t, nil
}

// GuessTicket finds the Jira issue a branch name refers to on the configured
// site, or returns a zero JiraTicket. Signed in, only an issue Jira returns
// counts. Signed out nothing can be checked, so only a key written in capitals
// counts, linked without its details.
func (a *App) GuessTicket(branch string) JiraTicket {
	s := a.Settings().Jira
	key, upper := jira.KeyInBranch(branch)
	if key == "" || s.Site == "" {
		return JiraTicket{}
	}
	link := jira.Ref{Site: s.Site, Key: key}.URL()
	if s.Email == "" || jiraToken(s.Email) == "" {
		if !upper {
			return JiraTicket{}
		}
		return JiraTicket{Key: key, URL: link, Error: jira.ErrNoAccess.Error(), NoAccess: true}
	}
	t, err := a.JiraLookup(link)
	if err != nil || t.Error != "" {
		return JiraTicket{}
	}
	return t
}

// SetTicket links change id to a Jira issue by link or key, or unlinks it
// when link is empty.
func (a *App) SetTicket(id, link string) error {
	unlock, err := a.claim(id, "linking the ticket")
	if err != nil {
		return err
	}
	defer unlock()
	ticket := ""
	if strings.TrimSpace(link) != "" {
		r, ok := a.issueRef(link)
		if !ok {
			if a.Settings().Jira.Site == "" && jira.IsKey(strings.ToUpper(strings.TrimSpace(link))) {
				return errors.New("add your Jira site in Settings to link a ticket by key")
			}
			return errors.New("not a Jira issue link or key")
		}
		ticket = r.URL()
	}
	if err := a.store.Update(id, func(c *change.Change) { c.Ticket = ticket }); err != nil {
		return err
	}
	go a.refresh(id, false)
	return nil
}
