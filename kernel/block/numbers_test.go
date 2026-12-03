package block

import "testing"

func TestNumber(t *testing.T) {
	for _, c := range []struct {
		name              string
		major, minor, per uint32
		ok                bool
	}{
		{"hda", 3, 0, 64, true}, {"hdb", 3, 64, 64, true}, {"hdc", 22, 0, 64, true}, {"hdd", 22, 64, 64, true},
		{"hde", 0, 0, 0, false}, {"sda", 8, 0, 16, true}, {"sdc", 8, 32, 16, true}, {"vdb", 253, 16, 16, true},
		{"uba", 180, 0, 8, true}, {"ubc", 180, 16, 8, true}, {"nvme0n1", 259, 0, 16, true},
		{"nvme0n2", 259, 16, 16, true}, {"nvme1n1", 259, 256, 16, true}, {"nvme0n0", 0, 0, 0, false},
		{"sdaa", 0, 0, 0, false}, {"eth0", 0, 0, 0, false},
	} {
		ma, mi, per, ok := Number(c.name)
		if ok != c.ok || (ok && (ma != c.major || mi != c.minor || per != c.per)) {
			t.Errorf("Number(%q) = %d:%d/%d %v, want %d:%d/%d %v", c.name, ma, mi, per, ok, c.major, c.minor, c.per, c.ok)
		}
	}
}

func TestRegisterWatchUnregister(t *testing.T) {
	calls := 0
	Watch(func() { calls++ })
	Register("zz-test", NewRAM(make([]byte, 512), 512))
	if _, ok := Get("zz-test"); !ok || calls != 1 {
		t.Fatalf("after Register: present %v, calls %d", ok, calls)
	}
	Unregister("zz-test")
	Unregister("zz-test") // not there: no call
	if _, ok := Get("zz-test"); ok || calls != 2 {
		t.Fatalf("after Unregister: present %v, calls %d", ok, calls)
	}
}
