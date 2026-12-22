package main

import (
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
)

func TestCIRunningRereadsSooner(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	pending := core.ChangeView{Legs: []core.LegView{{PR: &core.PRView{State: "OPEN", Pending: 1}}}}
	a.views["x"], a.remoteAt["x"] = pending, time.Now().Add(-ciEvery)
	if !a.ciRunning("x") {
		t.Error("running CI read over ciEvery ago isn't reread")
	}
	a.begin("x:remote")
	if a.ciRunning("x") {
		t.Error("running CI reread while a refresh is still reading it")
	}
	a.end("x:remote")
	a.views["x"].Legs[0].PR.State = "MERGED"
	if a.ciRunning("x") {
		t.Error("a merged PR's leftover check is reread")
	}
	a.views["x"].Legs[0].PR.State = "OPEN"
	a.remoteAt["x"] = time.Now()
	if a.ciRunning("x") {
		t.Error("running CI reread before ciEvery")
	}
	a.views["x"], a.remoteAt["x"] = core.ChangeView{Legs: []core.LegView{{PR: &core.PRView{Pass: 2}}}}, time.Now().Add(-time.Hour)
	if a.ciRunning("x") {
		t.Error("finished CI reread early")
	}
}
