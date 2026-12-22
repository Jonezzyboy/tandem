package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
)

// slowGH puts a gh on PATH that logs each call and takes a moment to answer
// with no PRs, and returns a count of its searches.
func slowGH(t *testing.T) func() int {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$1\" >> '" + log + "'\nsleep 0.5\necho '[]'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int {
		out, _ := os.ReadFile(log)
		return strings.Count(string(out), "search\n")
	}
}

func inboxApp(t *testing.T) *App {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	a.ctx = context.Background()
	return a
}

func TestInboxSharesARunningFetch(t *testing.T) {
	searches := slowGH(t)
	a := inboxApp(t)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if in := a.Inbox(false); in.FetchedAt.IsZero() || in.ReviewError != "" {
				t.Errorf("inbox = %+v", in)
			}
		})
	}
	wg.Wait()
	if n := searches(); n != 2 {
		t.Errorf("%d searches, want 2", n)
	}
	a.Inbox(true)
	if n := searches(); n != 4 {
		t.Errorf("%d searches after a forced read, want 4", n)
	}
}

func TestForgottenInboxFetchIsDropped(t *testing.T) {
	searches := slowGH(t)
	a := inboxApp(t)
	done := make(chan struct{})
	go func() {
		a.Inbox(false)
		close(done)
	}()
	for start := time.Now(); searches() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the fetch never started")
		}
	}
	a.forgetInbox()
	<-done
	if a.inbox != nil {
		t.Error("a fetch started before the inbox was forgotten was kept")
	}
}
