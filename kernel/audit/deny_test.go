package audit

// deny_test.go - W37-S06: deny rules (parsed, listed, refused before the
// call, never an exit rule's decision) and user records written to
// /dev/audit with their writer's subject.

import (
	"encoding/json"
	"strings"
	"syscall"
	"testing"
)

func TestDenyRules(t *testing.T) {
	var f Filter
	rule := "-a always,deny -F arch=b64 -S connect -F uid=1001 -k net-deny"
	if err := f.Apply(rule); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Control("-l"); got != "-a always,deny -F arch=b64 -S connect -F uid=1001 -F key=net-deny\n" {
		t.Fatalf("-l = %q", got)
	}
	alice, root := &Subject{UID: 1001}, &Subject{}
	if !f.MayWant(42) {
		t.Fatal("MayWant(connect) is false with a deny rule")
	}
	if deny, keys := f.Denied(&Call{NR: 42, Subj: alice}); !deny || len(keys) != 1 || keys[0] != "net-deny" {
		t.Fatalf("alice's connect: %v %v", deny, keys)
	}
	if deny, _ := f.Denied(&Call{NR: 42, Subj: root}); deny {
		t.Fatal("root's connect denied")
	}
	if deny, _ := f.Denied(&Call{NR: 41, Subj: alice}); deny {
		t.Fatal("alice's socket denied")
	}
	// A deny rule never records a finished call by itself.
	if want, _ := f.Decide(&Call{NR: 42, Subj: root}); want {
		t.Fatal("a deny rule decided an exit")
	}
}

func TestDenyRulesRefuseWhatTheyCannotHonour(t *testing.T) {
	for _, line := range []string{
		"-a always,deny -F uid=1001",               // every call
		"-a always,deny -S all -F uid=1001",        // every call
		"-a always,deny -S exit_group -F uid=1001", // must always end
		"-a always,deny -S read,rt_sigreturn",      // must always return
		"-a always,deny -S open -F exit=-EACCES",   // no result yet
		"-a always,deny -S open -F success=0",      // no result yet
		"-a never,deny -S open",                    // no such action
	} {
		var f Filter
		if err := f.Apply(line); err == nil {
			t.Errorf("%q accepted", line)
		}
	}
}

func TestUserRecords(t *testing.T) {
	l := fixedLog()
	d := Device{l}
	h, _ := d.Open()
	w := h.(SubjectWriter)
	su := &Subject{UID: 1000, EUID: 0, AUID: 1000}
	in := "user USER_AUTH op=su acct=\"root\" exe=\"/bin/su\" res=success\n-m hello there\n"
	if n, err := w.WriteAs([]byte(in), su); err != nil || n != len(in) {
		t.Fatalf("WriteAs = %d, %v", n, err)
	}
	for _, bad := range []string{"user NOT_A_TYPE res=x\n", "user USER_LOGIN acct=\"x\n", "user USER_LOGIN =x\n", "user USER_LOGIN a=1 a=2\n"} {
		if _, err := w.WriteAs([]byte(bad), su); err != syscall.EINVAL {
			t.Errorf("%q: %v", bad, err)
		}
	}
	b := make([]byte, 1<<16)
	n, _ := h.Read(b) // the last refusal's reason first
	if !strings.HasPrefix(string(b[:n]), "error:") {
		t.Fatalf("reply = %q", b[:n])
	}
	n, _ = h.Read(b)
	lines := strings.Split(strings.TrimSpace(string(b[:n])), "\n")
	if len(lines) != 2 {
		t.Fatalf("records = %q", lines)
	}
	var r map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &r); err != nil {
		t.Fatal(err)
	}
	msg, _ := r["msg"].(map[string]any)
	subj, _ := r["subj"].(map[string]any)
	if r["type"] != TypeUser || r["user_type"] != "USER_AUTH" || msg["acct"] != "root" || msg["res"] != "success" ||
		msg["exe"] != "/bin/su" || subj["uid"] != float64(1000) || subj["auid"] != float64(1000) {
		t.Fatalf("record = %s", lines[0])
	}
	if !strings.Contains(lines[1], `"text":"hello there"`) || !strings.Contains(lines[1], `"user_type":"USER"`) {
		t.Fatalf("-m record = %s", lines[1])
	}
	// -e 0: nothing recorded, as Linux drops them; a config change names its writer.
	if _, err := w.WriteAs([]byte("-e 0\nuser USER_LOGIN acct=x res=failed\n"), su); err != nil {
		t.Fatal(err)
	}
	n, _ = h.Read(b)
	if got := string(b[:n]); strings.Contains(got, "USER_LOGIN") || !strings.Contains(got, `"op":"config"`) || !strings.Contains(got, `"auid":1000`) {
		t.Fatalf("after -e 0: %s", got)
	}
}
