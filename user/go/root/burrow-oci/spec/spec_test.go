package spec

// spec_test.go - the translation from config.json to steps, on a config
// shaped as podman writes one (W41-S05).

import (
	"reflect"
	"strings"
	"testing"
)

const podmanConfig = `{
 "ociVersion": "1.2.1",
 "process": {"terminal": false, "user": {"uid": 0, "gid": 0, "additionalGids": [0, 10]},
  "args": ["echo", "hi"], "env": ["PATH=/usr/bin:/bin", "container=podman"], "cwd": "/",
  "capabilities": {"bounding": ["CAP_CHOWN", "CAP_KILL"], "effective": ["CAP_CHOWN", "CAP_KILL"],
   "permitted": ["CAP_CHOWN", "CAP_KILL"]},
  "rlimits": [{"type": "RLIMIT_NOFILE", "hard": 1048576, "soft": 1048576}], "noNewPrivileges": true,
  "selinuxLabel": "system_u:system_r:container_t:s0"},
 "root": {"path": "/var/lib/containers/storage/overlay/abc/merged"},
 "hostname": "c1",
 "mounts": [
  {"destination": "/proc", "type": "proc", "source": "proc", "options": ["nosuid", "noexec", "nodev"]},
  {"destination": "/dev", "type": "tmpfs", "source": "tmpfs", "options": ["nosuid", "strictatime", "mode=755", "size=65536k"]},
  {"destination": "/dev/pts", "type": "devpts", "source": "devpts", "options": ["nosuid", "noexec", "newinstance", "ptmxmode=0666", "mode=0620", "gid=5"]},
  {"destination": "/sys/fs/cgroup", "type": "cgroup", "source": "cgroup", "options": ["rprivate", "nosuid", "noexec", "nodev", "relatime", "ro"]},
  {"destination": "/etc/hosts", "type": "bind", "source": "/run/containers/x/hosts", "options": ["bind", "rprivate"]},
  {"destination": "/etc/resolv.conf", "type": "bind", "source": "/run/r", "options": ["bind", "rprivate", "ro", "nosuid", "nodev"]},
  {"destination": "/run/../../tmp", "type": "tmpfs", "source": "tmpfs", "options": ["rw", "tmpcopyup"]}
 ],
 "linux": {
  "namespaces": [{"type": "pid"}, {"type": "network", "path": "/run/netns/n1"}, {"type": "ipc"}, {"type": "uts"}, {"type": "mount"}, {"type": "cgroup"}],
  "cgroupsPath": "/libpod_parent/libpod-abc",
  "resources": {"memory": {"limit": 67108864, "swap": 134217728}, "cpu": {"shares": 1024, "quota": 50000},
   "pids": {"limit": 64}, "devices": [{"allow": false, "access": "rwm"}]},
  "maskedPaths": ["/proc/kcore"], "readonlyPaths": ["/proc/sys"],
  "seccomp": {"defaultAction": "SCMP_ACT_ERRNO", "syscalls": [{"names": ["read"], "action": "SCMP_ACT_ALLOW"}]}
 }
}`

func TestParsePodmanConfig(t *testing.T) {
	s, err := Parse([]byte(podmanConfig))
	if err != nil {
		t.Fatal(err)
	}
	if s.Root.Path == "" || s.Process.Args[1] != "hi" || s.Linux.Seccomp == nil || len(s.Linux.Seccomp.Syscalls) != 1 {
		t.Fatalf("parsed %+v", s)
	}
	if n := s.Notes(); len(n) != 1 || !strings.Contains(n[0], "selinux") {
		t.Errorf("notes %q", n)
	}
	clone, newCg, joins, err := Namespaces(s.Linux)
	if err != nil {
		t.Fatal(err)
	}
	if want := uintptr(CloneNewPID | CloneNewIPC | CloneNewUTS | CloneNewNS); clone != want || !newCg {
		t.Errorf("clone %#x cgroup %v, want %#x true", clone, newCg, want)
	}
	if len(joins) != 1 || joins[0].Path != "/run/netns/n1" || joins[0].Flag != CloneNewNet {
		t.Errorf("joins %+v", joins)
	}
}

func TestNamespacesRefused(t *testing.T) {
	for _, ns := range [][]Namespace{{{Type: "user"}}, {{Type: "time"}}, {{Type: "pid", Path: "/x"}},
		{{Type: "uts"}, {Type: "uts"}}, {{Type: "bogus"}}} {
		if _, _, _, err := Namespaces(&Linux{Namespaces: ns}); err == nil {
			t.Errorf("%+v accepted", ns)
		}
	}
	maps := []IDMapping{{0, 1, 1000}}
	for _, l := range []Linux{ // W52-S03
		{Namespaces: []Namespace{{Type: "user", Path: "/proc/1/ns/user"}}, UIDMappings: maps, GIDMappings: maps},
		{Namespaces: []Namespace{{Type: "user"}}, UIDMappings: maps},
	} {
		if _, _, _, err := Namespaces(&l); err == nil {
			t.Errorf("%+v accepted", l)
		}
	}
}

// TestKeepID: podman's --userns=keep-id on Burrow (W52-S03, read from the
// bundle podman 6.2 wrote): a new user namespace beside the others, made
// at clone, with uid 1000 mapped to podman's own root.
func TestKeepID(t *testing.T) {
	maps := []IDMapping{{0, 1, 1000}, {1000, 0, 1}, {1001, 1001, 64536}}
	l := &Linux{UIDMappings: maps, GIDMappings: maps}
	for _, n := range []string{"pid", "network", "ipc", "uts", "mount", "user", "cgroup"} {
		l.Namespaces = append(l.Namespaces, Namespace{Type: n})
	}
	clone, newCg, joins, err := Namespaces(l)
	if err != nil {
		t.Fatal(err)
	}
	want := uintptr(CloneNewPID | CloneNewNet | CloneNewIPC | CloneNewUTS | CloneNewNS | CloneNewUser)
	if clone != want || !newCg || len(joins) != 0 {
		t.Errorf("clone %#x cgroup %v joins %v, want %#x true none", clone, newCg, joins, want)
	}
}

func TestSteps(t *testing.T) {
	s, _ := Parse([]byte(podmanConfig))
	steps, err := Steps(s.Mounts)
	if err != nil {
		t.Fatal(err)
	}
	if st := steps[1]; st.Flags != MsNosuid|MsStrictatime || st.Data != "mode=755,size=65536k" || st.Bind {
		t.Errorf("/dev %+v", st)
	}
	if st := steps[3]; st.Type != "cgroup2" || st.Flags != MsNosuid|MsNoexec|MsNodev|MsRelatime|MsRdonly ||
		!reflect.DeepEqual(st.Props, []uintptr{MsPrivate | MsRec}) {
		t.Errorf("cgroup %+v", st)
	}
	if st := steps[4]; !st.Bind || st.Flags != MsBind || st.Remount != 0 || st.Data != "" {
		t.Errorf("hosts %+v", st)
	}
	if st := steps[5]; st.Remount != MsRdonly|MsNosuid|MsNodev {
		t.Errorf("resolv.conf %+v", st)
	}
	if st := steps[6]; st.Target != "/tmp" || !st.CopyUp || st.Flags != 0 {
		t.Errorf("tmpcopyup %+v", st)
	}
	if Join("/r", "/../../etc") != "/r/etc" {
		t.Errorf("join climbed: %s", Join("/r", "/../../etc"))
	}
	if _, err := Steps([]Mount{{Destination: "rel"}}); err == nil {
		t.Error("relative destination accepted")
	}
	if _, err := Steps([]Mount{{Destination: "/a", Type: "bind", Options: []string{"idmap"}}}); err == nil {
		t.Error("idmap accepted")
	}
	if f, _ := RootPropagation(""); f != MsSlave|MsRec {
		t.Errorf("default root propagation %#x", f)
	}
}

func TestCgroupFiles(t *testing.T) {
	s, _ := Parse([]byte(podmanConfig))
	files, notes, err := CgroupFiles(s.Linux.Resources)
	if err != nil {
		t.Fatal(err)
	}
	want := []File{{"memory.max", "67108864"}, {"memory.swap.max", "67108864"}, {"cpu.weight", "39"},
		{"cpu.max", "50000 100000"}, {"pids.max", "64"}}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("files %v, want %v", files, want)
	}
	if len(notes) != 1 {
		t.Errorf("notes %q", notes)
	}
	if c := Controllers(files); !reflect.DeepEqual(c, []string{"memory", "cpu", "pids"}) {
		t.Errorf("controllers %v", c)
	}
	if d, _ := CgroupDir("", "c1"); d != "/burrow-oci/c1" {
		t.Errorf("default dir %s", d)
	}
	if _, err := CgroupDir("machine.slice:libpod:abc", "c"); err == nil {
		t.Error("systemd path accepted")
	}
	neg := int64(-1)
	if f, _, _ := CgroupFiles(&Resources{Pids: &Pids{Limit: &neg}}); f[0].Value != "max" {
		t.Errorf("pids -1: %v", f)
	}
	lim, swap := int64(100), int64(50)
	if _, _, err := CgroupFiles(&Resources{Memory: &Memory{Limit: &lim, Swap: &swap}}); err == nil {
		t.Error("swap below the limit accepted")
	}
}

func TestCapsAndRlimits(t *testing.T) {
	c, err := ProcessCaps(&Capabilities{Bounding: []string{"CAP_SYS_ADMIN", "net_raw"}, Ambient: []string{"CAP_KILL"}})
	if err != nil {
		t.Fatal(err)
	}
	if c.Bounding != 1<<21|1<<13 || c.Ambient != 1<<5 || c.Effective != 0 {
		t.Errorf("caps %+v", c)
	}
	if _, err := ProcessCaps(&Capabilities{Effective: []string{"CAP_NOPE"}}); err == nil {
		t.Error("unknown capability accepted")
	}
	if Names(1<<0 | 1<<40)[1] != "CAP_CHECKPOINT_RESTORE" {
		t.Error("names")
	}
	if err := CheckProcess(&Process{Args: []string{"x"}, Rlimits: []Rlimit{{Type: "RLIMIT_NOFILE", Soft: 2, Hard: 1}}}); err == nil {
		t.Error("soft above hard accepted")
	}
	if n, ok := RlimitNumber("RLIMIT_NPROC"); !ok || n != 6 {
		t.Error("RLIMIT_NPROC")
	}
}

func TestSignal(t *testing.T) {
	for in, want := range map[string]int{"SIGTERM": 15, "term": 15, "9": 9, "KILL": 9, "SIGRTMIN+3": 37, "RTMAX": 64, "WINCH": 28} {
		if got, err := Signal(in); err != nil || got != want {
			t.Errorf("%s: %d %v, want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"0", "65", "SIGNOPE", "RTMIN+40"} {
		if _, err := Signal(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestStateAndStat(t *testing.T) {
	st, start, err := ProcStat("42 (a b) c) S 1 42 42 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 12345 1000 10")
	if err != nil || st != 'S' || start != 12345 {
		t.Errorf("stat: %c %d %v", st, start, err)
	}
	for _, c := range []struct {
		stored         string
		alive, waiting bool
		want           string
	}{{Creating, true, false, Creating}, {Created, true, true, Created}, {Created, true, false, Running},
		{Running, false, false, Stopped}, {Creating, false, false, Stopped}} {
		if got := Status(c.stored, c.alive, c.waiting); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	s := &State{OCIVersion: "1.2.1", ID: "c1", Pid: 9, Bundle: "/b"}
	b, _ := s.Public(Stopped)
	if strings.Contains(string(b), `"pid"`) || !strings.Contains(string(b), `"status": "stopped"`) {
		t.Errorf("stopped state %s", b)
	}
	for _, bad := range []string{"", "..", "a/b", "a b"} {
		if CheckID(bad) == nil {
			t.Errorf("id %q accepted", bad)
		}
	}
	if CheckID("abc-1.2_x") != nil {
		t.Error("good id refused")
	}
}

func TestNoProcessUntilStart(t *testing.T) {
	s, err := Parse([]byte(`{"ociVersion": "1.0.0", "root": {"path": "r"}}`))
	if err != nil || s.Process != nil || len(s.Notes()) != 0 {
		t.Errorf("a config without process: %v %+v", err, s)
	}
	if _, err := Parse([]byte(`{"ociVersion": "1.0.0", "root": {"path": "r"}, "process": {"cwd": "/"}}`)); err == nil {
		t.Error("a process without args accepted")
	}
}

func TestHoldBackPidsMax(t *testing.T) {
	in := []File{{"memory.max", "1"}, {"pids.max", "5"}, {"cpu.weight", "2"}}
	out, v := HoldBack(in, "pids.max")
	if v != "5" || len(out) != 2 || out[0].Name != "memory.max" || out[1].Name != "cpu.weight" {
		t.Fatalf("HoldBack = %v, %q", out, v)
	}
	if got := Controllers(in); !contains(got, "pids") {
		t.Fatalf("Controllers(%v) = %v: the full list still enables pids", in, got)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
