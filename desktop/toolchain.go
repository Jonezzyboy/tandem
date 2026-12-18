package main

import (
	"fmt"

	"github.com/jonezzyboy/tandem/internal/core"
	"github.com/jonezzyboy/tandem/internal/graph"
)

// Sandboxed reports whether this is the App Store version, which can't run the
// user's toolchain and updates through the App Store.
func (a *App) Sandboxed() bool {
	return sandboxed()
}

// needToolchain refuses what, a job that runs the user's toolchain, in the
// sandbox, naming the td command that does it from Terminal.
func needToolchain(what, td string) error {
	if !sandboxed() {
		return nil
	}
	return fmt.Errorf("%s runs your toolchain, which the App Store version of Tandem can't reach: run `%s` in Terminal", what, td)
}

func hasGoEdges(g core.Graph) bool {
	for _, e := range g.Edges {
		if e.Kind == graph.Go {
			return true
		}
	}
	return false
}
