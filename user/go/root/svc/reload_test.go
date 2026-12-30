package main

// reload_test.go - W56-S06: start reads the service's file again, so a
// service written after svc started can be started and one removed is gone.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReload(t *testing.T) {
	old := confDir
	confDir = t.TempDir()
	defer func() { confDir = old }()
	s := NewSup(map[string]*Conf{}, nil, "/bin/false")
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(confDir, "new.conf"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if s.Reload("new") == nil {
		t.Error("a service without a file was taken")
	}
	write("exec /bin/one\nneeds /nowhere\n")
	if out, err := s.do([]string{"start", "new"}); err != nil || len(out) != 1 || out[0] != "new absent: no /bin/one" { // BUG-0310: said, not hidden
		t.Fatalf("start without the program: %q, %v", out, err)
	}
	if out, err := s.Status("new"); err != nil || len(out) != 1 {
		t.Errorf("status after start: %v, %v", out, err)
	}
	write("exec /bin/two\nneeds /nowhere\n")
	if err := s.Reload("new"); err != nil || s.services["new"].conf.Exec[0] != "/bin/two" {
		t.Errorf("the changed file was not read: %v", err)
	}
	write("nonsense\n")
	if s.Reload("new") == nil || s.services["new"].conf.Exec[0] != "/bin/two" {
		t.Error("a bad file replaced a good one")
	}
	os.Remove(filepath.Join(confDir, "new.conf"))
	if s.Reload("new") == nil || len(s.services)+len(s.order) != 0 {
		t.Error("the service outlived its file")
	}
	if s.Reload("../passwd") == nil {
		t.Error("a path was taken for a name")
	}
}
