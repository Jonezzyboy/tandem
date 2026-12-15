package core

import (
	"testing"

	"github.com/jonezzyboy/tandem/internal/change"
)

func TestPRTitle(t *testing.T) {
	c := &change.Change{ID: "ABC-123", Title: "Add request retries"}
	for _, tc := range []struct{ in, want string }{
		{"", "ABC-123: Add request retries"},
		{"Retry 503s", "ABC-123: Retry 503s"},
		{"ABC-123 Retry 503s", "ABC-123: Retry 503s"},
		{"ABC-123: Retry 503s", "ABC-123: Retry 503s"},
		{"ABC-123:Retry 503s", "ABC-123: Retry 503s"},
	} {
		if got, err := PRTitle(c, tc.in); err != nil || got != tc.want {
			t.Errorf("PRTitle(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	moved := &change.Change{ID: "app-media-type", Branch: "DEV-3587", Title: "DEV-3587: App Media Type"}
	if got, _ := PRTitle(moved, ""); got != "DEV-3587: App Media Type" {
		t.Errorf("after a branch change PRTitle = %q", got)
	}
	plain := &change.Change{ID: "app-media-type", Branch: "app-media-type", Title: "App Media Type"}
	if got, _ := PRTitle(plain, ""); got != "app-media-type: App Media Type" {
		t.Errorf("without a key PRTitle = %q", got)
	}
	fix := &change.Change{ID: "fix", Branch: "fix"}
	for in, want := range map[string]string{"fixes login": "fix: fixes login", "fix: login": "fix: login", "fix login": "fix: login"} {
		if got, _ := PRTitle(fix, in); got != want {
			t.Errorf("PRTitle(%q) on change fix = %q, want %q", in, got, want)
		}
	}
	if _, err := PRTitle(&change.Change{ID: "ABC-1"}, "ABC-1:"); err == nil {
		t.Error("a title of just the ID was accepted")
	}
}

func TestTitlePrefix(t *testing.T) {
	for _, tc := range []struct{ branch, ticket, want string }{
		{"login-2", "", "login-2-id"},
		{"DEV-12-x", "", "DEV-12"},
		{"dev-12", "https://acme.atlassian.net/browse/DEV-12", "DEV-12"},
	} {
		if got := TitlePrefix(&change.Change{ID: "login-2-id", Branch: tc.branch, Ticket: tc.ticket}); got != tc.want {
			t.Errorf("TitlePrefix(%q, %q) = %q, want %q", tc.branch, tc.ticket, got, tc.want)
		}
	}
}
