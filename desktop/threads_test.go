package main

import (
	"errors"
	"testing"
)

func TestComponentRejected(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{errors.New("Jira refused the request: components: Component name 'a/b' is not valid"), true},
		{errors.New("Jira refused the request: issuetype: Specify a valid issue type"), false},
		{errors.New("context deadline exceeded"), false},
		{nil, false},
	} {
		if got := componentRejected(c.err); got != c.want {
			t.Errorf("componentRejected(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
