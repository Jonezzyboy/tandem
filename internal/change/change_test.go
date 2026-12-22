package change

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRemoveLegDropsItsDeclaredEdges(t *testing.T) {
	c := &Change{ID: "X", Legs: []Leg{{Repo: "acme/proto"}, {Repo: "acme/grpc"}, {Repo: "acme/api"}}}
	c.AddDeclared(Edge{From: "acme/grpc", To: "acme/api"})
	c.AddDeclared(Edge{From: "acme/proto", To: "acme/api"})

	removed, err := c.RemoveLeg("grpc")
	if err != nil || removed.Repo != "acme/grpc" {
		t.Fatalf("RemoveLeg = %+v, %v", removed, err)
	}
	if len(c.Legs) != 2 || !slices.Equal(c.Declared, []Edge{{From: "acme/proto", To: "acme/api"}}) {
		t.Errorf("after remove: legs %v, declared %v", c.Legs, c.Declared)
	}
	if _, err := c.RemoveLeg("grpc"); err == nil {
		t.Error("removing a missing leg succeeded")
	}
	if !c.RemoveDeclared(Edge{From: "acme/proto", To: "acme/api"}) || len(c.Declared) != 0 {
		t.Errorf("RemoveDeclared left %v", c.Declared)
	}
	if c.RemoveDeclared(Edge{From: "acme/proto", To: "acme/api"}) {
		t.Error("removed an edge twice")
	}
}

func TestUsesWorktrees(t *testing.T) {
	cases := []struct {
		c    Change
		want bool
	}{
		{Change{Worktrees: true}, true},
		{Change{Legs: []Leg{{Worktree: "/w/a"}, {Worktree: "/w/b"}}}, true},
		{Change{Legs: []Leg{{Worktree: "/w/a"}, {Source: "/r/b"}}}, false},
		{Change{}, false},
	}
	for i, tc := range cases {
		if got := tc.c.UsesWorktrees(); got != tc.want {
			t.Errorf("case %d: UsesWorktrees = %v, want %v", i, got, tc.want)
		}
	}
}

func TestListFollowsSavedOrder(t *testing.T) {
	s := Store{Home: t.TempDir()}
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"A-1", "B-2", "C-3", "D-4"} {
		if err := s.Save(&Change{ID: id, Branch: id, Created: base.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []string {
		all, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range all {
			out = append(out, c.ID)
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"D-4", "C-3", "B-2", "A-1"}) {
		t.Errorf("unordered = %v, want newest first", got)
	}
	// GONE-9 was cleaned; D-4 is unranked, so it leads.
	if err := s.SetOrder([]string{"B-2", "GONE-9", "A-1", "C-3"}); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []string{"D-4", "B-2", "A-1", "C-3"}) {
		t.Errorf("ordered = %v", got)
	}
}

func TestValidateID(t *testing.T) {
	for _, id := range []string{"DEV-123", "feature/login", "feature/user.identity_mapping", "a/b/c", "DEV-1/2"} {
		if err := ValidateID(id); err != nil {
			t.Errorf("ValidateID(%q) = %v, want nil", id, err)
		}
	}
	for _, id := range []string{"", "/x", "x/", "a//b", "a/../b", "a/.b", "a/b.lock", "a b", "-x", "123"} {
		if ValidateID(id) == nil {
			t.Errorf("ValidateID(%q) = nil, want an error", id)
		}
	}
}

func TestNestedIDs(t *testing.T) {
	s := Store{Home: t.TempDir()}
	for _, id := range []string{"DEV-1", "feature/login", "feature/team/sso"} {
		if err := s.Save(&Change{ID: id, Branch: id}); err != nil {
			t.Fatal(err)
		}
	}
	// A worktree inside a change's directory must not be read as another change.
	if err := os.MkdirAll(filepath.Join(s.Dir("feature/login"), "api"), 0o755); err != nil {
		t.Fatal(err)
	}

	all, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range all {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"DEV-1", "feature/login", "feature/team/sso"}) {
		t.Errorf("List = %v", ids)
	}

	c, err := s.Current(filepath.Join(s.Dir("feature/login"), "api", "src"))
	if err != nil || c.ID != "feature/login" {
		t.Errorf("Current inside a nested change = %v, %v", c, err)
	}

	for id, ok := range map[string]bool{"feature/signup": true, "feature": false, "feature/login/x": false, "DEV-1/x": false} {
		if err := s.CheckNew(id); (err == nil) != ok {
			t.Errorf("CheckNew(%q) = %v, want ok=%v", id, err, ok)
		}
	}
}

func TestListSkipsUnreadableChange(t *testing.T) {
	s := Store{Home: t.TempDir()}
	for _, id := range []string{"A-1", "B-2"} {
		if err := s.Save(&Change{ID: id, Branch: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.Dir("A-1"), file), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, err := s.List()
	if len(all) != 1 || all[0].ID != "B-2" || err == nil || !strings.Contains(err.Error(), "A-1") {
		t.Errorf("List = %v, %v; want B-2 and an error naming A-1", all, err)
	}
}

func TestSavePRsKeepsEditsMadeMeanwhile(t *testing.T) {
	s := Store{Home: t.TempDir()}
	if err := s.Save(&Change{ID: "X-1", Title: "old", Legs: []Leg{{Repo: "acme/api"}}}); err != nil {
		t.Fatal(err)
	}
	stale, _ := s.Load("X-1")
	stale.Legs[0].PR, stale.Legs[0].PRURL = 7, "https://github.com/acme/api/pull/7"

	edited, _ := s.Load("X-1")
	edited.Title = "new"
	edited.Legs = append(edited.Legs, Leg{Repo: "acme/web"})
	if err := s.Save(edited); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePRs(stale); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load("X-1")
	if got.Title != "new" || len(got.Legs) != 2 || got.Legs[0].PR != 7 {
		t.Errorf("after SavePRs: %+v", got)
	}
}

func TestSavePRsSkipsPRsOfARenamedBranch(t *testing.T) {
	s := Store{Home: t.TempDir()}
	if err := s.Save(&Change{ID: "X-1", Branch: "X-1", Legs: []Leg{{Repo: "acme/api"}}}); err != nil {
		t.Fatal(err)
	}
	stale, _ := s.Load("X-1")
	stale.Legs[0].PR = 7
	renamed, _ := s.Load("X-1")
	renamed.Branch = "X-1-retry"
	renamed.Title = "edited"
	if err := s.SaveBranch(renamed); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePRs(stale); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load("X-1"); got.Branch != "X-1-retry" || got.Legs[0].PR != 0 || got.Title != "" {
		t.Errorf("after rename and SavePRs: %+v", got)
	}
}

func TestWriteFileConcurrentWritersNeverMix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "view.json")
	big, small := strings.Repeat("a", 1<<20), "b"
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			if err := WriteFile(path, []byte([]string{big, small}[i%2])); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := os.ReadFile(path)
	if err != nil || (string(got) != big && string(got) != small) {
		t.Fatalf("file is a mix of writes (%d bytes), err %v", len(got), err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("temp files left behind: %d entries", len(entries))
	}
}

func TestConcurrentUpdatesAllLand(t *testing.T) {
	s := Store{Home: t.TempDir()}
	if err := s.Save(&Change{ID: "X-1"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			err := s.Update("X-1", func(c *Change) {
				c.Reviewers = append(c.Reviewers, strconv.Itoa(i))
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, _ := s.Load("X-1"); len(got.Reviewers) != 20 {
		t.Errorf("reviewers = %v, want all 20 updates", got.Reviewers)
	}
}

func TestListSkipsLeftoverWorktree(t *testing.T) {
	s := Store{Home: t.TempDir()}
	if err := s.Save(&Change{ID: "X-1"}); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(s.Home, "Y-2", "api")
	if err := os.MkdirAll(filepath.Join(wt, "node_modules", "Z-3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A change.json inside the worktree would be listed if List walked into it.
	if err := os.WriteFile(filepath.Join(wt, "node_modules", "Z-3", file), []byte(`{"id":"Y-2/api/node_modules/Z-3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	all, err := s.List()
	if err != nil || len(all) != 1 || all[0].ID != "X-1" {
		t.Errorf("List = %v, %v; want only X-1", all, err)
	}
}

func TestCreateRefusesAChangeSavedMeanwhile(t *testing.T) {
	s := Store{Home: t.TempDir()}
	if err := s.Create(&Change{ID: "X-1", Legs: []Leg{{Repo: "acme/api"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(&Change{ID: "X-1", Legs: []Leg{{Repo: "acme/web"}}}); err == nil {
		t.Error("a second create overwrote the first")
	}
	if got, _ := s.Load("X-1"); len(got.Legs) != 1 || got.Legs[0].Repo != "acme/api" {
		t.Errorf("after the refused create: %+v", got)
	}
}

func TestListUnreadableHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".tandem")
	if err := os.Mkdir(home, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home, 0o755) })
	if all, err := (Store{Home: home}).List(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("List = %v, %v", all, err)
	}
}
