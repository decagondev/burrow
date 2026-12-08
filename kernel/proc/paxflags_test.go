package proc

// paxflags_test.go - user.pax.flags "m" exempts a program from W^X
// (paxflags.go, W45-S04); "M", other flags and no attribute do not.

import (
	"testing"

	"burrow/kernel/fs/memfs"
	"burrow/kernel/vfs"
)

func TestPaxFlagsExemptFromWX(t *testing.T) {
	v := vfs.New()
	m := memfs.New()
	if err := v.Mount(".", m, "tmpfs"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"jit", "strict", "plain", "other"} {
		if err := v.WriteFile(name, []byte("\x7fELF")); err != nil {
			t.Fatal(err)
		}
	}
	for name, flags := range map[string]string{"jit": "em", "strict": "M", "other": "e"} {
		if err := v.SetXattr(name, paxFlagsAttr, []byte(flags), 0); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"jit": true, "/jit": true, "strict": false, "plain": false, "other": false, "missing": false} {
		if got := paxNoMprotect(v, name); got != want {
			t.Errorf("%s: exempt %v, want %v", name, got, want)
		}
	}
}
