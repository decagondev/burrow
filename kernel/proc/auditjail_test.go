package proc_test

// auditjail_test.go - W41-S10: audit's subj.jail names a container: a
// process with a UTS and a cgroup namespace of its own is in one, named by
// its hostname (podman's container_name_as_hostname); a UTS namespace alone
// is not a container. ADR-0019.

import (
	"fmt"
	"testing"
)

const newCgroupNS = 0x02000000

func TestAuditNamesContainerByHostname(t *testing.T) {
	r, a := mountRig(t)
	r, l, read := withAudit(t, r)
	if err := l.Apply(fmt.Sprintf("-a always,exit -F pid=%d -S getpid", a.PID)); err != nil {
		t.Fatal(err)
	}
	jailOf := func() any {
		r.call(a, nrGetpidAudit)
		recs := syscalls(read())
		if len(recs) != 1 {
			t.Fatalf("%d records, want 1: %v", len(recs), recs)
		}
		return recs[0]["subj"].(map[string]any)["jail"]
	}
	if j := jailOf(); j != nil && j != "" {
		t.Errorf("outside any namespace: jail %v", j)
	}
	if e := r.call(a, nrUnshare, newUTS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWUTS) = %d", e)
	}
	r.str(a, scratch, "web")
	if e := r.call(a, nrSethostname, scratch, 3); e != 0 {
		t.Fatalf("sethostname = %d", e)
	}
	if j := jailOf(); j != nil && j != "" {
		t.Errorf("a UTS namespace alone: jail %v", j)
	}
	if e := r.call(a, nrUnshare, newCgroupNS); e != 0 {
		t.Fatalf("unshare(CLONE_NEWCGROUP) = %d", e)
	}
	if j := jailOf(); j != "web" {
		t.Errorf("in a container: jail %v, want web", j)
	}
}
