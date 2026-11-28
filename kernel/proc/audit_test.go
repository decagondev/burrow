package proc_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"syscall"
	"testing"

	"burrow/kernel/audit"
)

const nrGetpidAudit, nrOpenAudit = 39, 2

// auditRig is permRig with a log, and a reader at its start.
func auditRig(t *testing.T) (*rig, *audit.Log, func() []map[string]any) {
	r, _ := permRig(t)
	return withAudit(t, r)
}

// withAudit gives r a log and a reader at its start.
func withAudit(t *testing.T, r *rig) (*rig, *audit.Log, func() []map[string]any) {
	l := audit.New(nil)
	r.sys.SetAudit(l)
	h, err := audit.Device{L: l}.Open()
	if err != nil {
		t.Fatal(err)
	}
	read := func() []map[string]any {
		b := make([]byte, 1<<20)
		n, err := h.(interface {
			ReadCancel([]byte, <-chan struct{}) (int, error)
		}).ReadCancel(b, closed())
		if err != nil && err != syscall.EINTR {
			t.Fatal(err)
		}
		var out []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(string(b[:n])), "\n") {
			if line == "" {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			out = append(out, m)
		}
		return out
	}
	return r, l, read
}

func closed() chan struct{} { c := make(chan struct{}); close(c); return c }

func syscalls(recs []map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range recs {
		if m["type"] == audit.TypeSyscall {
			out = append(out, m)
		}
	}
	return out
}

// A call on the dispatcher (getpid, quick.go) and one in a goroutine (a
// refused open) are both recorded, with the subject and the path; another
// process's calls are not.
func TestAuditRecordsBothPaths(t *testing.T) {
	r, l, read := auditRig(t)
	root := r.spawn()
	r.create(root, "/tmp/secret", 0o600)
	u := r.user(1000)
	other := r.user(1001)
	if err := l.Apply(fmt.Sprintf("-a always,exit -F pid=%d", u.PID)); err != nil {
		t.Fatal(err)
	}
	if got := r.call(u, nrGetpidAudit); got != int64(u.PID) {
		t.Fatalf("getpid = %d", got)
	}
	if e := r.call(u, nrOpenAudit, r.str(u, scratch, "/tmp/secret"), 0); e != -int64(syscall.EACCES) {
		t.Fatalf("open = %d", e)
	}
	r.call(other, nrGetpidAudit)
	recs := syscalls(read())
	if len(recs) != 2 {
		t.Fatalf("%d records, want 2: %v", len(recs), recs)
	}
	g, o := recs[0], recs[1]
	subj := g["subj"].(map[string]any)
	if g["syscall"] != float64(39) || g["result"] != float64(u.PID) || subj["uid"] != float64(1000) ||
		subj["pid"] != float64(u.PID) || subj["auid"] != float64(audit.Unset) || subj["tty"] != "tty1" {
		t.Errorf("getpid's record: %v", g)
	}
	if o["syscall"] != float64(2) || o["path"] != "/tmp/secret" || o["denied"] != true || o["success"] != false {
		t.Errorf("open's record: %v", o)
	}
}

// A credential change carries the ids before and after; the login uid
// set through /proc/self/loginuid is in every later record, a fork's too.
func TestAuditCredAndLogin(t *testing.T) {
	r, l, read := withAudit(t, newRig(t)) // a tree with /proc paths, as comm_test.go writes them
	p := r.spawn()
	if err := l.Apply(fmt.Sprintf("-a always,exit -F pid=%d", p.PID)); err != nil {
		t.Fatal(err)
	}
	fd := r.call(p, nrOpenAudit, r.str(p, scratch, fmt.Sprintf("/proc/%d/loginuid", p.PID)), oWRONLY)
	if fd < 0 {
		t.Fatalf("open loginuid = %d", fd)
	}
	r.put(p, scratch+512, []byte("1000"))
	if n := r.call(p, 1, uint64(fd), scratch+512, 4); n != 4 { // write
		t.Fatalf("write loginuid = %d", n)
	}
	r.call(p, nrClose, uint64(fd))
	if e := r.call(p, nrSetresuid, 1000, 1000, 1000); e != 0 {
		t.Fatalf("setresuid = %d", e)
	}
	var last map[string]any
	for _, m := range syscalls(read()) {
		last = m
	}
	if last["syscall"] != float64(117) || last["cred_before"] == nil || last["cred_after"] == nil {
		t.Fatalf("setresuid's record: %v", last)
	}
	after := last["cred_after"].(map[string]any)
	if after["auid"] != float64(1000) || after["uid"].([]any)[1] != float64(1000) {
		t.Errorf("cred_after = %v", after)
	}
	if auid, ses := p.Login(); auid != 1000 || ses == audit.Unset {
		t.Errorf("Login() = %d, %d", auid, ses)
	}
	// root may set only its own
	q := r.spawn()
	if e := r.call(q, nrOpenAudit, r.str(q, scratch, fmt.Sprintf("/proc/%d/loginuid", p.PID)), oWRONLY); e != -int64(syscall.EPERM) {
		t.Errorf("root's open of another's loginuid = %d", e)
	}
	// a fresh process has none
	if auid, _ := q.Login(); auid != audit.Unset {
		t.Errorf("a fresh process's login uid = %d", auid)
	}
}

// With no rule nothing is recorded, and Wants is cheap.
func TestAuditOffRecordsNothing(t *testing.T) {
	r, _, read := auditRig(t)
	p := r.spawn()
	r.call(p, nrGetpidAudit)
	if recs := read(); len(recs) != 0 {
		t.Fatalf("records with no rule: %v", recs)
	}
}

func BenchmarkAuditWantsNoRule(b *testing.B) {
	l := audit.New(nil)
	for i := 0; i < b.N; i++ {
		if l.MayWant(39) {
			b.Fatal("wanted")
		}
	}
}

// W37-S06: a deny rule refuses a matching call with EACCES before it
// runs (an open that would succeed creates nothing) and records it; the
// same call by another user runs.
func TestAuditDenyRule(t *testing.T) {
	r, l, read := auditRig(t)
	root := r.spawn()
	u := r.user(1000)
	if err := l.Apply("-a always,deny -S getpid,open -F uid=1000 -k nope"); err != nil {
		t.Fatal(err)
	}
	if got := r.call(u, nrGetpidAudit); got != -int64(syscall.EACCES) {
		t.Fatalf("user's getpid = %d, want EACCES", got)
	}
	if got := r.call(u, nrOpenAudit, r.str(u, scratch, "/tmp/made"), oWRONLY|0o100); got != -int64(syscall.EACCES) {
		t.Fatalf("user's open(O_CREAT) = %d, want EACCES", got)
	}
	if got := r.call(root, nrGetpidAudit); got != int64(root.PID) {
		t.Fatalf("root's getpid = %d", got)
	}
	if e := r.call(root, nrOpenAudit, r.str(root, scratch, "/tmp/made"), 0); e != -int64(syscall.ENOENT) {
		t.Fatalf("the denied open created its file: open = %d", e)
	}
	recs := syscalls(read())
	if len(recs) != 2 {
		t.Fatalf("%d records, want the two refusals: %v", len(recs), recs)
	}
	for _, m := range recs {
		if m["action"] != "deny" || m["denied"] != true || m["result"] != float64(-13) || fmt.Sprint(m["key"]) != "[nope]" {
			t.Errorf("record: %v", m)
		}
	}
}
