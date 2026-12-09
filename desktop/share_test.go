package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/jira"
)

// sharingApp is an app with a Jira site set and a clone from owner acme.
func sharingApp(t *testing.T) *App {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "acme", "api", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.settings = normalize(Settings{Roots: []string{root}, Jira: JiraSettings{Site: "acme.atlassian.net"}})
	return a
}

func TestShareLinkRoundTrip(t *testing.T) {
	a := sharingApp(t)
	a.account = &Account{Login: "sam"}
	c := &change.Change{ID: "DEV-12", Branch: "dev-12-retries", Title: "Retries", Ticket: "https://acme.atlassian.net/browse/DEV-12",
		Legs: []change.Leg{{Repo: "acme/api", Base: "main", PR: 4, PRURL: "https://github.com/acme/api/pull/4"}, {Repo: "acme/web", Base: "develop"}}}
	if err := a.store.Save(c); err != nil {
		t.Fatal(err)
	}
	links, err := a.ShareLink("DEV-12", " check the retry banner ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(links.Web, shareWeb+"#") || !strings.HasPrefix(links.App, "tandem://test#") {
		t.Fatalf("links = %+v", links)
	}
	for _, link := range []string{links.Web, links.App, links.Web[strings.IndexByte(links.Web, '#')+1:]} {
		sc, err := a.OpenShare(link)
		if err != nil {
			t.Fatalf("OpenShare(%q): %v", link, err)
		}
		s := sc.Share
		if sc.Key != "DEV-12" || s.From != "sam" || s.Note != "check the retry banner" || len(s.Repos) != 2 ||
			s.Repos[0].Branch != "dev-12-retries" || s.Repos[0].PR != 4 {
			t.Errorf("share = %+v", s)
		}
	}
	if _, ok := a.shares()["DEV-12"]; !ok {
		t.Error("opened share wasn't kept")
	}
}

func TestParseShareRejectsUnsafeNames(t *testing.T) {
	enc := func(s Share) string {
		data, _ := json.Marshal(s)
		return "tandem://test#" + base64.RawURLEncoding.EncodeToString(data)
	}
	ok := Share{V: 1, ID: "X-1", Repos: []ShareRepo{{Name: "acme/api", Branch: "x-1"}}}
	if _, err := ParseShare(enc(ok)); err != nil {
		t.Fatalf("good share rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Share){
		"path traversal": func(s *Share) { s.Repos[0].Name = "../etc" },
		"dot-dot repo":   func(s *Share) { s.Repos[0].Name = "acme/.." },
		"option branch":  func(s *Share) { s.Repos[0].Branch = "--upload-pack=x" },
		"spaced branch":  func(s *Share) { s.Repos[0].Branch = "a b" },
		"no branch":      func(s *Share) { s.Repos[0].Branch = "" },
		"non-github PR":  func(s *Share) { s.Repos[0].URL = "https://evil.example/pull/1" },
		"http ticket":    func(s *Share) { s.Ticket = "javascript:alert(1)" },
		"no repos":       func(s *Share) { s.Repos = nil },
		"other version":  func(s *Share) { s.V = 2 },
		"multiline id":   func(s *Share) { s.ID = "X-1\n// x" },
	} {
		s := ok
		s.Repos = []ShareRepo{ok.Repos[0]}
		mutate(&s)
		if _, err := ParseShare(enc(s)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseShare("https://example.com/not-a-link"); err == nil {
		t.Error("garbage accepted")
	}
}

func TestOpenShareDropsTicketFromAnotherJiraSite(t *testing.T) {
	for _, site := range []string{"acme.atlassian.net", ""} {
		a := sharingApp(t)
		a.settings.Jira.Site = site
		data, _ := json.Marshal(Share{V: 1, ID: "DEV-12", Ticket: "https://other.atlassian.net/browse/DEV-123", Repos: []ShareRepo{{Name: "acme/api", Branch: "dev-12"}}})
		sc, err := a.OpenShare(base64.RawURLEncoding.EncodeToString(data))
		if err != nil {
			t.Fatal(err)
		}
		if sc.Key == "DEV-12" || jira.IsKey(sc.Key) || sc.Share.Ticket != "" {
			t.Errorf("site %q: share filed under %q with ticket %q", site, sc.Key, sc.Share.Ticket)
		}
		if _, taken := a.shares()["DEV-123"]; taken {
			t.Errorf("site %q: the tester's own DEV-123 was taken over", site)
		}
	}
}

func TestOpenShareRefusesUnknownOwners(t *testing.T) {
	a := sharingApp(t)
	data, _ := json.Marshal(Share{V: 1, ID: "DEV-12", Repos: []ShareRepo{{Name: "acme/api", Branch: "dev-12"}, {Name: "attacker/proto", Branch: "x"}}})
	if _, err := a.OpenShare(base64.RawURLEncoding.EncodeToString(data)); err == nil || !strings.Contains(err.Error(), "attacker") {
		t.Errorf("share naming an unknown owner: err = %v", err)
	}
	if len(a.shares()) != 0 {
		t.Error("refused share was kept")
	}
}

func TestNormalizeUpgradesHTTPJiraSite(t *testing.T) {
	for _, site := range []string{" http://acme.atlassian.net/ ", "HTTP://acme.atlassian.net"} {
		if got := normalize(Settings{Jira: JiraSettings{Site: site}}).Jira.Site; got != "https://acme.atlassian.net" {
			t.Errorf("%q: site = %q", site, got)
		}
	}
}
