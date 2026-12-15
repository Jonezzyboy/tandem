package core

import (
	"errors"
	"slices"
	"testing"

	"github.com/jonezzyboy/tandem/internal/gh"
)

func TestNewPRViewLinksFailedChecks(t *testing.T) {
	pr := &gh.PR{Number: 7, State: "OPEN", StatusCheckRollup: []gh.Check{
		{Name: "test", Status: "COMPLETED", Conclusion: "FAILURE", DetailsURL: "https://github.com/acme/api/actions/runs/11/job/22"},
		{Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Context: "ci/jenkins", State: "FAILURE", DetailsURL: "https://jenkins.example/job/9"},
	}}
	got := NewPRView(pr).FailedChecks
	want := []CheckLink{
		{Name: "test", URL: "https://github.com/acme/api/actions/runs/11/job/22", Rerunnable: true},
		{Name: "ci/jenkins", URL: "https://jenkins.example/job/9"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("FailedChecks = %+v, want %+v", got, want)
	}
}

func TestBlockersCountsAPRClosedWithoutMerging(t *testing.T) {
	for state, want := range map[string][]string{"CLOSED": {"PR closed without merging"}, "MERGED": nil} {
		if got := (LegState{PR: &gh.PR{State: state}}).Blockers(); !slices.Equal(got, want) {
			t.Errorf("%s Blockers = %q, want %q", state, got, want)
		}
	}
}

func TestBlockersTellsAFailedPRLookupFromNoPR(t *testing.T) {
	if got := (LegState{}).Blockers(); !slices.Equal(got, []string{"no PR"}) {
		t.Errorf("no PR: Blockers = %q", got)
	}
	if got := (LegState{PRErr: errors.New("gh: timeout")}).Blockers(); !slices.Equal(got, []string{"couldn't read the PR"}) {
		t.Errorf("lookup failed: Blockers = %q", got)
	}
}
