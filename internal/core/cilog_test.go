package core

import (
	"slices"
	"testing"
)

func TestTailFailedLog(t *testing.T) {
	raw := "test\tRun go test ./...\t\ufeff2026-11-12T11:26:51.9957020Z ##[group]Run go test ./...\n" +
		"test\tRun go test ./...\t2026-11-12T11:26:51.9957660Z \x1b[36;1mgo test ./...\x1b[0m\n" +
		"test\tRun go test ./...\t2026-11-12T11:26:52.0978920Z ##[endgroup]\n" +
		"test\tRun go test ./...\t2026-11-12T11:27:15.0508850Z --- FAIL: TestX (1.07s)\n" +
		"test\tRun go test ./...\t2026-11-12T11:27:15.0783010Z\n" +
		"test\tRun go test ./...\t2026-11-12T11:27:15.1104590Z FAIL\tgithub.com/x/y\t16.417s\n" +
		"test\tRun go test ./...\t2026-11-12T11:27:15.2537170Z ##[error]Process completed with exit code 1.\n"
	got := TailFailedLog(raw, 3)
	want := []string{"", "FAIL\tgithub.com/x/y\t16.417s", "Process completed with exit code 1."}
	if got.Step != "Run go test ./..." || got.Total != 5 || !slices.Equal(got.Lines, want) {
		t.Errorf("TailFailedLog = %+v, want step, 5 lines, tail %q", got, want)
	}
	if all := TailFailedLog(raw, 10).Lines; all[0] != "go test ./..." {
		t.Errorf("first line = %q, want ANSI stripped", all[0])
	}

	caret := "test\tRun npm test\t2026-11-12T11:27:15.0508850Z ^[[2K^[[1A^[[2K^[[GChromium: ^[[32m1661 passed^[[39m, ^[[31m1 failed^[[39m\n"
	if got := TailFailedLog(caret, 10).Lines; got[0] != "Chromium: 1661 passed, 1 failed" {
		t.Errorf("line = %q, want escapes written as ^[ stripped too", got[0])
	}

	post := "test\tUNKNOWN STEP\t2026-11-12T11:27:15.0508850Z FAIL\n" +
		"test\tUNKNOWN STEP\t2026-11-12T11:27:15.2537170Z ##[error]Process completed with exit code 1.\n" +
		"test\tUNKNOWN STEP\t2026-11-12T11:27:15.3000000Z Post job cleanup.\n" +
		"test\tUNKNOWN STEP\t2026-11-12T11:27:15.4000000Z git version 2.56.1\n"
	if got := TailFailedLog(post, 10); got.Step != "" || got.Total != 2 || got.Lines[1] != "Process completed with exit code 1." {
		t.Errorf("TailFailedLog = %+v, want no step and the cleanup after the error cut", got)
	}
}
