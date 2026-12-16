package gfx

// scale_test.go - the console's font scale by screen width (W51-S02).

import "testing"

func TestConsoleScale(t *testing.T) {
	for _, c := range []struct{ w, want int }{
		{640, 2}, {1024, 2}, {1280, 2}, {1600, 2}, {1920, 2}, {2559, 2}, {2560, 2}, {3840, 3}, {5120, 4},
	} {
		if got := ConsoleScale(c.w); got != c.want {
			t.Errorf("ConsoleScale(%d) = %d, want %d", c.w, got, c.want)
		}
	}
}
