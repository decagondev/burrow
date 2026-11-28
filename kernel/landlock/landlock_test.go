package landlock

// landlock_test.go - rulesets and domains as Linux's Landlock decides
// (W38-S03): rights beneath a path, layers each needing to grant, ports,
// scopes, and what a ruleset refuses.

import "testing"

func TestBeneath(t *testing.T) {
	r, _ := NewRuleset(ReadFile|WriteFile|ReadDir|MakeReg, 0, 0)
	if err := r.AddPath("/usr", ReadFile|ReadDir, true); err != nil {
		t.Fatal(err)
	}
	r.AddPath("tmp", ReadFile|WriteFile|MakeReg, true)
	d, _ := (*Domain)(nil).Restrict(r)
	r.AddPath(".", ReadFile, true) // added after restricting: changes nothing
	for _, c := range []struct {
		path string
		want uint64
		ok   bool
	}{
		{"usr/lib/libc.so", ReadFile, true},
		{"usr", ReadDir, true},
		{"usr/lib", WriteFile, false},
		{"usrx/y", ReadFile, false}, // a prefix is not a parent
		{"tmp/a", ReadFile | WriteFile, true},
		{"tmp", MakeReg, true},
		{"etc/passwd", ReadFile, false},
		{"etc/passwd", Execute, true}, // not handled: allowed
		{".", ReadDir, false},
	} {
		if got := d.Allowed(c.path, c.want); got != c.ok {
			t.Errorf("%s %#x: %v", c.path, c.want, got)
		}
	}
}

func TestLayers(t *testing.T) {
	a, _ := NewRuleset(ReadFile, 0, 0)
	a.AddPath(".", ReadFile, true)
	b, _ := NewRuleset(ReadFile|WriteFile, 0, 0)
	b.AddPath("home", ReadFile|WriteFile, true)
	d, _ := (*Domain)(nil).Restrict(a)
	d, _ = d.Restrict(b)
	if !d.Allowed("home/x", ReadFile|WriteFile) || d.Allowed("etc/x", ReadFile) || d.Layers() != 2 {
		t.Errorf("each layer must grant")
	}
	for i := 2; i < MaxLayers; i++ {
		d, _ = d.Restrict(a)
	}
	if _, err := d.Restrict(a); err != ErrTooMany {
		t.Errorf("layer 17: %v", err)
	}
}

func TestRefusals(t *testing.T) {
	if _, err := NewRuleset(0, 0, 0); err != ErrNoAccess {
		t.Errorf("nothing handled: %v", err)
	}
	if _, err := NewRuleset(1<<16, 0, 0); err != ErrInvalid {
		t.Errorf("an unknown right: %v", err)
	}
	r, _ := NewRuleset(ReadFile|MakeDir, BindTCP, 0)
	for name, err := range map[string]error{
		"right not handled": r.AddPath("x", WriteFile, true),
		"no rights":         r.AddPath("x", 0, true),
		"dir right on file": r.AddPath("x", MakeDir, false),
		"port too big":      r.AddPort(70000, BindTCP),
		"net not handled":   r.AddPort(80, ConnectTCP),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if r.AddPath("x", ReadFile, false) != nil {
		t.Errorf("a file rule with file rights")
	}
}

func TestPortsAndScopes(t *testing.T) {
	r, _ := NewRuleset(0, BindTCP|ConnectTCP, ScopeSignal)
	r.AddPort(8080, BindTCP)
	d, _ := (*Domain)(nil).Restrict(r)
	if !d.PortAllowed(8080, BindTCP) || d.PortAllowed(8081, BindTCP) || d.PortAllowed(8080, ConnectTCP) {
		t.Errorf("ports")
	}
	inner, _ := d.Restrict(r)
	if d.Scoped(ScopeSignal, inner) || !d.Scoped(ScopeSignal, nil) || !inner.Scoped(ScopeSignal, d) {
		t.Errorf("signals reach the same domain and below only")
	}
	if d.Scoped(ScopeAbstractUnix, nil) {
		t.Errorf("an unscoped kind")
	}
}

func TestReparent(t *testing.T) {
	r, _ := NewRuleset(ReadFile|WriteFile|Refer, 0, 0)
	r.AddPath("a", ReadFile|WriteFile|Refer, true)
	r.AddPath("b", ReadFile|Refer, true)
	r.AddPath("c", ReadFile|WriteFile, true)
	d, _ := (*Domain)(nil).Restrict(r)
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"a/x", "a/y", true},  // same directory
		{"a/x", "b/x", true},  // loses WriteFile: fine
		{"b/x", "a/x", false}, // would gain WriteFile
		{"a/x", "c/x", false}, // no REFER on c
	} {
		if got := d.MayReparent(c.from, c.to); got != c.ok {
			t.Errorf("%s -> %s: %v", c.from, c.to, got)
		}
	}
	plain, _ := NewRuleset(ReadFile, 0, 0) // REFER not even handled
	plain.AddPath(".", ReadFile, true)
	e, _ := (*Domain)(nil).Restrict(plain)
	if e.MayReparent("a/x", "b/x") || !e.MayReparent("a/x", "a/z") {
		t.Errorf("a layer without REFER refuses every reparent")
	}
}
