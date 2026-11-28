package audit

import (
	"bufio"
	"errors"
	"os"
	"strings"
	"testing"
)

// loadFile applies a rule file's lines as auditctl -R sends them.
func loadFile(t *testing.T, f *Filter, path string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, err := f.Control(line); err != nil {
			t.Fatalf("%s:%d: %v", path, n, err)
		}
	}
}

// TestListingMatchesAuditctl: the STIG and PCI files list as
// testdata's listings, which are auditctl -l's form of the same lines.
func TestListingMatchesAuditctl(t *testing.T) {
	for _, name := range []string{"stig", "pci"} {
		var f Filter
		loadFile(t, &f, "../../initrd/etc/audit/"+name+".rules")
		want, err := os.ReadFile("testdata/" + name + ".list")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := f.Control("-l")
		if got != string(want) {
			t.Errorf("%s: auditctl -l =\n%s\nwant\n%s", name, got, want)
		}
		// A listing is itself a rule file: loaded again, it lists the same.
		var g Filter
		for _, line := range strings.Split(strings.TrimSpace(got), "\n") {
			if err := g.Apply(line); err != nil {
				t.Errorf("%s: %q: %v", name, line, err)
			}
		}
		if again, _ := g.Control("-l"); again != got {
			t.Errorf("%s: the listing does not round-trip:\n%s", name, again)
		}
	}
}

func TestLockedUntilRestart(t *testing.T) {
	var f Filter
	loadFile(t, &f, "../../initrd/etc/audit/stig.rules")
	if f.Enabled() != 2 {
		t.Fatalf("-e = %d", f.Enabled())
	}
	for _, line := range []string{"-D", "-e 0", "-e 1", "-a always,exit -S getpid", "-W /etc/passwd -p wa -k identity"} {
		if err := f.Apply(line); !errors.Is(err, ErrLocked) {
			t.Errorf("%q while locked: %v", line, err)
		}
	}
	if l, _ := f.Control("-l"); !strings.Contains(l, "-k identity") {
		t.Fatal("-l refused while locked")
	}
}

func TestAddDeleteAndDuplicates(t *testing.T) {
	var f Filter
	must := func(line string) {
		if err := f.Apply(line); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	must("-a always,exit -S getpid -k a")
	if err := f.Apply("-a always,exit -S getpid -F key=a"); !errors.Is(err, ErrExists) {
		t.Fatalf("a duplicate: %v", err)
	}
	must("-A never,exit -S getpid -F pid=9")
	must("-w /etc/passwd -p wa")
	if l, _ := f.Control("-l"); l != "-a never,exit -S getpid -F pid=9\n-a always,exit -S getpid -F key=a\n-w /etc/passwd -p wa\n" {
		t.Fatalf("-l =\n%s", l)
	}
	must("-d always,exit -S getpid -k a")
	must("-W /etc/passwd -p wa")
	if err := f.Apply("-W /etc/passwd -p wa"); !errors.Is(err, ErrNoRule) {
		t.Fatalf("deleting a missing rule: %v", err)
	}
	if f.Rules() != 1 {
		t.Fatalf("%d rules", f.Rules())
	}
	must("-D")
	if l, _ := f.Control("-l"); l != "No rules\n" {
		t.Fatalf("-l = %q", l)
	}
}

func decide(f *Filter, c *Call) (bool, []string) {
	if !f.MayWant(c.NR) {
		return false, nil
	}
	return f.Decide(c)
}

func TestFieldsMatch(t *testing.T) {
	var f Filter
	for _, line := range []string{
		"-a never,exit -S openat -F auid=7",
		"-a always,exit -F arch=b64 -S openat -F exit=-EACCES -F auid>=1000 -F auid!=unset -k denied",
		"-a always,exit -S execve -C uid!=euid -F euid=0 -k execpriv",
		"-a always,exit -S ioctl -F a1&=0x5400 -F success=1 -k tty",
	} {
		if err := f.Apply(line); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	user := &Subject{UID: 1000, EUID: 1000, AUID: 1000}
	for _, c := range []struct {
		name string
		call Call
		want bool
		key  string
	}{
		{"refused by a user", Call{Subj: user, NR: 257, Result: -13}, true, "denied"},
		{"opened by a user", Call{Subj: user, NR: 257, Result: 3}, false, ""},
		{"refused, login unset", Call{Subj: &Subject{AUID: Unset}, NR: 257, Result: -13}, false, ""},
		{"never comes first", Call{Subj: &Subject{AUID: 7}, NR: 257, Result: -13}, false, ""},
		{"set-uid execve", Call{Subj: &Subject{UID: 1000, EUID: 0}, NR: 59}, true, "execpriv"},
		{"plain execve", Call{Subj: &Subject{UID: 0, EUID: 0}, NR: 59}, false, ""},
		{"a tty ioctl", Call{Subj: user, NR: 16, Args: [4]uint64{0, 0x5401}}, true, "tty"},
		{"another ioctl", Call{Subj: user, NR: 16, Args: [4]uint64{0, 0x4004}}, false, ""},
		{"a getpid", Call{Subj: user, NR: 39}, false, ""},
	} {
		got, keys := decide(&f, &c.call)
		if got != c.want || got && (len(keys) != 1 || keys[0] != c.key) {
			t.Errorf("%s: %v %v", c.name, got, keys)
		}
	}
}

func TestWatchesMatchByPerm(t *testing.T) {
	f := Filter{Resolve: func(p string) (string, bool) {
		if p == "/etc/link" {
			return "/etc/passwd", false
		}
		return p, p == "/etc/sudoers.d"
	}}
	for _, line := range []string{"-w /etc/link -p wa -k identity", "-w /etc/sudoers.d/ -p w -k sudo", "-a always,exit -F path=/bin/su -F perm=x -k su"} {
		if err := f.Apply(line); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	if l, _ := f.Control("-l"); !strings.Contains(l, "-w /etc/link -p wa -k identity\n-w /etc/sudoers.d -p w -k sudo\n-w /bin/su -p x -k su\n") {
		t.Fatalf("-l =\n%s", l)
	}
	s := &Subject{}
	const rdonly, wronly = 0, 1
	for _, c := range []struct {
		name string
		call Call
		key  string // "": no record
	}{
		{"open for writing", Call{Subj: s, NR: 2, Paths: []string{"/etc/passwd"}, Perm: PermOf(2, wronly)}, "identity"},
		{"open for reading", Call{Subj: s, NR: 2, Paths: []string{"/etc/passwd"}, Perm: PermOf(2, rdonly)}, ""},
		{"chmod", Call{Subj: s, NR: 90, Paths: []string{"/etc/passwd"}, Perm: PermOf(90, 0)}, "identity"},
		{"rename onto it", Call{Subj: s, NR: 82, Paths: []string{"/tmp/x", "/etc/passwd"}, Perm: PermOf(82, 0)}, "identity"},
		{"a file below the dir", Call{Subj: s, NR: 87, Paths: []string{"/etc/sudoers.d/a"}, Perm: PermOf(87, 0)}, "sudo"},
		{"a sibling of the dir", Call{Subj: s, NR: 87, Paths: []string{"/etc/sudoers.dx"}, Perm: PermOf(87, 0)}, ""},
		{"su run", Call{Subj: s, NR: 59, Paths: []string{"/bin/su"}, Perm: PermOf(59, 0)}, "su"},
		{"su read", Call{Subj: s, NR: 257, Paths: []string{"/bin/su"}, Perm: PermOf(257, rdonly)}, ""},
		{"a stat", Call{Subj: s, NR: 4, Paths: []string{"/etc/passwd"}, Perm: PermOf(4, 0)}, ""},
	} {
		got, keys := decide(&f, &c.call)
		if got != (c.key != "") || got && keys[0] != c.key {
			t.Errorf("%s: %v %v", c.name, got, keys)
		}
	}
	if f.NeedsPaths(39) || !f.NeedsPaths(2) || f.MayWant(39) {
		t.Fatal("a watch wanted calls outside its perm classes")
	}
}

func TestOffKeepsRules(t *testing.T) {
	var f Filter
	f.Apply("-a always,exit -S getpid")
	f.Apply("-e 0")
	if f.MayWant(39) || f.Rules() != 1 {
		t.Fatal("-e 0 still records, or dropped the rules")
	}
	f.Apply("-e 1")
	if !f.MayWant(39) {
		t.Fatal("-e 1 did not turn it back on")
	}
}
