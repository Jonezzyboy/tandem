package main

import (
	"cmp"
	"errors"
	"sync"
	"time"
)

func (a *App) opLock(id string) *sync.Mutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ops[id] == nil {
		a.ops[id] = &sync.Mutex{}
	}
	return a.ops[id]
}

var errBusy = errors.New("busy")

// busyError names what holds the change. Keep its prefix in sync with
// busyPrefix in frontend/src/lib/busy.ts, which offers a retry on it.
type busyError struct{ what string }

func (e busyError) Error() string { return "Tandem is busy with " + e.what + " on this change" }

func (busyError) Is(target error) bool { return target == errBusy }

// background labels refresh work, which holds a change's lock only briefly.
const background = "a background update"

// Busy is one change's lock holder, "" once it's free.
type Busy struct {
	Change string `json:"change"`
	What   string `json:"what"`
}

// claim takes change id's lock for what. A user action waits out a background
// update, as that ends within a refresh's deadline, but fails fast behind
// another action or a merge train instead of running late. Background work
// never waits.
func (a *App) claim(id, what string) (func(), error) {
	lock := a.opLock(id)
	for start := time.Now(); !lock.TryLock(); time.Sleep(50 * time.Millisecond) {
		a.mu.Lock()
		held := a.holders[id]
		a.mu.Unlock()
		// "" is a holder that has the lock but hasn't labelled it yet.
		if what == background || (held != background && held != "") || time.Since(start) > refreshTimeout {
			return nil, busyError{cmp.Or(held, background)}
		}
	}
	a.mu.Lock()
	a.holders[id] = what
	a.mu.Unlock()
	if what != background {
		a.emit("busy", Busy{id, what})
	}
	return func() {
		a.mu.Lock()
		delete(a.holders, id)
		a.mu.Unlock()
		lock.Unlock()
		if what != background {
			a.emit("busy", Busy{id, ""})
		}
	}, nil
}

// WaitFree returns once change id's lock is free, for an action the user
// asked to run when the holder finishes.
func (a *App) WaitFree(id string) error {
	lock := a.opLock(id)
	free := make(chan struct{})
	go func() {
		lock.Lock()
		lock.Unlock()
		close(free)
	}()
	select {
	case <-free:
		return nil
	case <-a.ctx.Done():
		return a.ctx.Err()
	}
}

// Busy lists the changes held by a user action or merge train.
func (a *App) Busy() []Busy {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []Busy
	for id, what := range a.holders {
		if what != background {
			out = append(out, Busy{id, what})
		}
	}
	return out
}

// stillWorking names the action quitting now would cut off part-way, or "".
func (a *App) stillWorking() string {
	if b := a.Busy(); len(b) > 0 {
		return b[0].What + " on " + b[0].Change
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.installing {
		return "installing the update"
	}
	return ""
}

var errChecking = errors.New("local checks are running in this change: try again once they finish")

// claimFiles is claim for actions that rewrite the repos' files, which
// running checks would read half-changed.
func (a *App) claimFiles(id, what string) (func(), error) {
	unlock, err := a.claim(id, what)
	if err != nil {
		return nil, err
	}
	if a.isChecking(id) {
		unlock()
		return nil, errChecking
	}
	return unlock, nil
}

func (a *App) isChecking(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.checking[id]
}

// startChecks marks id's checks as running. Checks don't hold the change's
// lock, so publishing and editing go on meanwhile; claimFiles refuses instead.
func (a *App) startChecks(id string) (func(), error) {
	unlock, err := a.claimFiles(id, "starting checks")
	if err != nil {
		return nil, err
	}
	defer unlock()
	a.mu.Lock()
	a.checking[id] = true
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		delete(a.checking, id)
		a.mu.Unlock()
	}, nil
}
