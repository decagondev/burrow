package procfs

// random_test.go - W52-S02: sys/kernel/random's boot_id is one version 4
// UUID for the boot, uuid a new one at each open.

import (
	"io/fs"
	"regexp"
	"testing"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\n$`)

func TestRandomUUIDs(t *testing.T) {
	f := New(nil, Static{CPUs: 1})
	read := func(name string) string {
		b, err := fs.ReadFile(f, "sys/kernel/random/"+name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	b1, b2, u1, u2 := read("boot_id"), read("boot_id"), read("uuid"), read("uuid")
	for _, s := range []string{b1, u1, u2} {
		if !uuidV4.MatchString(s) {
			t.Errorf("%q is not a version 4 UUID", s)
		}
	}
	if b1 != b2 {
		t.Errorf("boot_id changed: %q then %q", b1, b2)
	}
	if u1 == u2 {
		t.Errorf("uuid gave %q twice", u1)
	}
}
