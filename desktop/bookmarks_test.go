package main

import (
	"path/filepath"
	"testing"
)

func TestRememberFolderReopens(t *testing.T) {
	t.Setenv("TANDEM_CONFIG_DIR", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := rememberFolder(dir); err != nil {
		t.Fatal(err)
	}
	mark, ok := loadBookmarks()[dir]
	if !ok {
		t.Fatalf("no bookmark saved for %s", dir)
	}
	got, _, err := bookmarkOpen(mark)
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("bookmark opened %s, want %s", got, dir)
	}
	openBookmarks()
	if _, ok := loadBookmarks()[dir]; !ok {
		t.Fatal("openBookmarks dropped a resolvable folder")
	}
}
