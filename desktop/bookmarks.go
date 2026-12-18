package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/jonezzyboy/tandem/internal/change"
)

// The sandboxed app reaches a folder only while macOS holds a grant for it:
// one from the open dialog lasts until quit, so each chosen folder is kept as
// a security-scoped bookmark in bookmarks.json and reopened at launch.

func bookmarksPath() (string, error) {
	p, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "bookmarks.json"), nil
}

// loadBookmarks maps each folder to its bookmark.
func loadBookmarks() map[string][]byte {
	marks := map[string][]byte{}
	if p, err := bookmarksPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &marks)
		}
	}
	return marks
}

func saveBookmarks(marks map[string][]byte) error {
	p, err := bookmarksPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(marks, "", "  ")
	if err != nil {
		return err
	}
	return change.WriteFile(p, append(data, '\n'))
}

// rememberFolder keeps the app's access to path across launches.
func rememberFolder(path string) error {
	mark, err := bookmarkCreate(path)
	if err != nil {
		return fmt.Errorf("keeping access to %s: %w", path, err)
	}
	marks := loadBookmarks()
	marks[path] = mark
	return saveBookmarks(marks)
}

// openBookmarks regains access to every remembered folder. One that can't be
// resolved, such as on an unplugged drive, is kept for a later launch.
func openBookmarks() {
	marks := loadBookmarks()
	changed := false
	for path, mark := range marks {
		now, stale, err := bookmarkOpen(mark)
		if err != nil {
			log.Printf("folder %s: %v", path, err)
			continue
		}
		if !stale && now == path {
			continue
		}
		if fresh, err := bookmarkCreate(now); err == nil {
			delete(marks, path)
			marks[now] = fresh
			changed = true
		}
	}
	if changed {
		if err := saveBookmarks(marks); err != nil {
			log.Printf("saving folder bookmarks: %v", err)
		}
	}
}
