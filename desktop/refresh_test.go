package main

import (
	"testing"
	"time"

	"github.com/jonezzyboy/tandem/internal/change"
	"github.com/jonezzyboy/tandem/internal/core"
)

func TestCIRunningRereadsSooner(t *testing.T) {
	a := NewApp(change.Store{Home: t.TempDir()}, nil)
	pending := core.ChangeView{Legs: []core.LegView{{PR: &core.PRView{Pending: 1}}}}
	a.views["x"], a.remoteAt["x"] = pending, time.Now().Add(-ciEvery)
	if !a.ciRunning("x") {
		t.Error("running CI read over ciEvery ago isn't reread")
	}
	a.remoteAt["x"] = time.Now()
	if a.ciRunning("x") {
		t.Error("running CI reread before ciEvery")
	}
	a.views["x"], a.remoteAt["x"] = core.ChangeView{Legs: []core.LegView{{PR: &core.PRView{Pass: 2}}}}, time.Now().Add(-time.Hour)
	if a.ciRunning("x") {
		t.Error("finished CI reread early")
	}
}
