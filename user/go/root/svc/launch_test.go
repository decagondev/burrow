package main

// launch_test.go - what a launched service is given (W56-S01: its locale).

import (
	"reflect"
	"testing"
)

func TestWithLang(t *testing.T) {
	for _, c := range []struct{ env, want []string }{
		{nil, []string{"LANG=C.UTF-8"}},
		{[]string{"A=1"}, []string{"LANG=C.UTF-8", "A=1"}},
		{[]string{"A=1", "LANG=C"}, []string{"A=1", "LANG=C"}},
	} {
		if got := withLang(c.env); !reflect.DeepEqual(got, c.want) {
			t.Errorf("withLang(%q) = %q, want %q", c.env, got, c.want)
		}
	}
}
