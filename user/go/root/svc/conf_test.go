package main

// conf_test.go - W38-S06: service files parse to what launch.go applies,
// bad lines name their line, and Order follows after lines.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const httpdConf = `# busybox httpd as www
exec /bin/busybox httpd -f -p 80 -h /var/www
user www
caps net_bind_service
seccomp /etc/seccomp/docker-default.json
landlock /var/www r
landlock /bin/busybox rx
rlimit nofile 256 512
restart always
after syslogd
env LANG=C
`

func TestParseConf(t *testing.T) {
	c, err := ParseConf("httpd", httpdConf)
	if err != nil {
		t.Fatal(err)
	}
	want := &Conf{
		Name: "httpd", Exec: []string{"/bin/busybox", "httpd", "-f", "-p", "80", "-h", "/var/www"},
		User: "www", Caps: []int{10}, CapsSet: true, NoNewPrivs: true, // seccomp implies it
		Seccomp:  "/etc/seccomp/docker-default.json",
		Landlock: []Rule{{"/var/www", "r"}, {"/bin/busybox", "rx"}},
		Limits:   []Limit{{7, 256, 512}}, Restart: "always", After: []string{"syslogd"}, Env: []string{"LANG=C"},
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v\nwant %+v", c, want)
	}
	c, err = ParseConf("x", "exec /bin/x\nlandlock_tcp bind 80\nlandlock_tcp connect 6514\nneeds /etc/x.conf\n")
	if err != nil || !c.TCPSet || !reflect.DeepEqual(c.TCPBind, []uint16{80}) || !reflect.DeepEqual(c.TCPConnect, []uint16{6514}) || c.Needs[0] != "/etc/x.conf" {
		t.Fatalf("tcp and needs: %+v %v", c, err)
	}
	if c, _ := ParseConf("x", "exec /bin/x\nlandlock_tcp none\n"); !c.TCPSet || c.TCPBind != nil {
		t.Fatalf("landlock_tcp none: %+v", c)
	}
	if c, _ := ParseConf("x", "exec /no/such/program\n"); c.Missing() != "/no/such/program" {
		t.Fatalf("Missing: %q", c.Missing())
	}
	if c, _ := ParseConf("x", "exec /bin/x\ncaps none\n"); !c.CapsSet || len(c.Caps) != 0 || c.Restart != "on-failure" {
		t.Fatalf("caps none: %+v", c)
	}
}

func TestParseConfErrors(t *testing.T) {
	for _, bad := range []string{
		"user root",                           // no exec
		"exec bin/x",                          // not absolute
		"exec /bin/x\ncaps sys_magic",         // unknown capability
		"exec /bin/x\nlandlock /x rq",         // unknown right
		"exec /bin/x\nrlimit nofile 9 8",      // soft above hard
		"exec /bin/x\nrestart sometimes",      // unknown policy
		"exec /bin/x\nno_new_privs maybe",     // not yes or no
		"exec /bin/x\nfrobnicate 1",           // unknown key
		"exec /bin/x\nenv NOEQUALS",           // env without =
		"exec /bin/x\nrlimit wishes 1",        // unknown limit
		"exec /bin/x\nlandlock_tcp bind http", // not a port
		"exec /bin/x\nlandlock_tcp listen 80", // not bind or connect
		"exec /bin/x\nneeds etc/x",            // not absolute
	} {
		if _, err := ParseConf("bad", bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	_, err := ParseConf("bad", "exec /bin/x\n\nfrobnicate 1\n")
	if err == nil || !strings.Contains(err.Error(), "bad.conf:3:") {
		t.Errorf("error %v does not name line 3", err)
	}
}

func TestOrder(t *testing.T) {
	confs := map[string]*Conf{
		"httpd":      {Name: "httpd", After: []string{"syslogd"}},
		"dropbear":   {Name: "dropbear", After: []string{"syslogd", "auditshipd"}},
		"auditshipd": {Name: "auditshipd", After: []string{"syslogd"}},
		"syslogd":    {Name: "syslogd"},
	}
	got, err := Order(confs)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"syslogd", "auditshipd", "dropbear", "httpd"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	confs["syslogd"].After = []string{"httpd"}
	if got, err := Order(confs); err == nil || len(got) != len(confs) {
		t.Fatalf("a cycle: %v, %v; want an error and every service", got, err)
	}
	confs["syslogd"].After = []string{"ntpd"}
	if got, err := Order(confs); err == nil || len(got) != len(confs) {
		t.Fatalf("an unknown after: %v, %v; want an error and every service", got, err)
	}
}

// TestBadFileLeavesTheOthers: BUG-0310, one wrong file kept every service
// down, ssh included.
func TestBadFileLeavesTheOthers(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"good": "exec /bin/true\n", "bad": "exce /bin/true\n", "worse": "user root\n"} {
		if err := os.WriteFile(filepath.Join(dir, name+".conf"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	confs, err := LoadConfs(dir)
	if len(confs) != 1 || confs["good"] == nil {
		t.Errorf("services %v, want good alone", confs)
	}
	if err == nil || !strings.Contains(err.Error(), "bad.conf:1") || !strings.Contains(err.Error(), "worse.conf") {
		t.Errorf("error %v, want both files named", err)
	}
	NewSup(confs, nil, "/bin/false").waitFor([]string{"nobody"}) // an after that names nothing
}

func TestCaps(t *testing.T) {
	for name, nr := range map[string]int{"net_bind_service": 10, "CAP_SYS_ADMIN": 21, "cap_audit_write": 29, "checkpoint_restore": 40} {
		if got, ok := capNumber(name); !ok || got != nr {
			t.Errorf("capNumber(%q) = %d %v, want %d", name, got, ok, nr)
		}
	}
	if len(capNames) != capLast+1 || CapName(10) != "cap_net_bind_service" {
		t.Fatalf("%d names, CapName(10) %s", len(capNames), CapName(10))
	}
	if r := rights("rwxc"); r != llHandled {
		t.Fatalf("rights(rwxc) = %#x, want every handled right %#x", r, llHandled)
	}
}

func TestJailKey(t *testing.T) { // W39-S07
	c, err := ParseConf("web", "exec /bin/busybox httpd -f -p 80 -h /www\njail --root /jails/web --net 10.99.0.2/24 --publish 8090:80\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.Jail, " ") != "--root /jails/web --net 10.99.0.2/24 --publish 8090:80" {
		t.Errorf("Jail = %q", c.Jail)
	}
	if _, err := ParseConf("x", "exec /bin/true\njail\n"); err == nil {
		t.Errorf("an empty jail line was taken")
	}
}

// TestShippedConfs: every service file every ext2 root gets parses, and
// ntpd's (W50-S01) keeps only CAP_SYS_TIME and waits for /etc/ntp.conf.
func TestShippedConfs(t *testing.T) {
	files, err := filepath.Glob("etc/*.conf")
	if err != nil || len(files) == 0 {
		t.Fatalf("no service files: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".conf")
		c, err := ParseConf(name, string(b))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if name == "ntpd" && (!reflect.DeepEqual(c.Caps, []int{25}) || !reflect.DeepEqual(c.Needs, []string{"/etc/ntp.conf"})) {
			t.Errorf("ntpd: caps %v needs %v", c.Caps, c.Needs)
		}
	}
}
