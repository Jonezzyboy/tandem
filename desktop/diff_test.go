package main

import "testing"

func TestChangeDiffShowsOnlyTheBranch(t *testing.T) {
	a, _ := syncFixture(t)
	legs, err := a.ChangeDiff("X-1")
	if err != nil || len(legs) != 1 || legs[0].Error != "" {
		t.Fatalf("diff = %+v, %v", legs, err)
	}
	if f := legs[0].Files; len(f) != 1 || f[0].Path != "b.txt" || f[0].Added != 1 {
		t.Errorf("files = %+v", f)
	}
}
