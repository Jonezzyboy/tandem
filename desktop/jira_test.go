package main

import (
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
)

func TestIssueRefTakesKeyOrLink(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	if _, ok := a.issueRef("DEV-3668"); ok {
		t.Error("key accepted with no Jira site")
	}
	a.settings = normalize(Settings{Jira: JiraSettings{Site: "acme.atlassian.net"}})
	for in, want := range map[string]string{
		" dev-3668 ": "https://acme.atlassian.net/browse/DEV-3668",
		"https://other.atlassian.net/browse/DEV-1": "https://other.atlassian.net/browse/DEV-1",
	} {
		if r, ok := a.issueRef(in); !ok || r.URL() != want {
			t.Errorf("issueRef(%q) = %q %v, want %q", in, r.URL(), ok, want)
		}
	}
	if _, ok := a.issueRef("DEV-3668-connectors-ui"); ok {
		t.Error("branch name accepted as a key")
	}
}
