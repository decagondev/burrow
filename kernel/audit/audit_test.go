package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"syscall"
	"testing"
)

func fixedLog() *Log { return New(func() int64 { return 1234 }) }

func TestRecordIsOneSortedLine(t *testing.T) {
	l := fixedLog()
	s := &Subject{PID: 7, TID: 8, UID: 1000, AUID: Unset, Comm: "sh", Exe: "/bin/sh", TTY: "tty1"}
	l.Emit(TypeSyscall, s, Fields{"syscall": 39, "result": 7, "success": true})
	h, _ := Device{l}.Open()
	b := make([]byte, 4096)
	n, err := h.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	line := string(b[:n])
	want := `{"result":7,"seq":1,"subj":{"auid":4294967295,"comm":"sh","egid":0,"euid":0,"exe":"/bin/sh","fsgid":0,"fsuid":0,"gid":0,"pid":7,"ppid":0,"ses":0,"sgid":0,"suid":0,"tid":8,"tty":"tty1","uid":1000},"success":true,"syscall":39,"time":1234,"type":"syscall"}` + "\n"
	if line != want {
		t.Fatalf("line =\n%s\nwant\n%s", line, want)
	}
}

func wants(f *Filter, pid int, nr uint64) bool {
	if !f.MayWant(nr) {
		return false
	}
	ok, _ := f.Decide(&Call{Subj: &Subject{PID: pid}, NR: nr})
	return ok
}

func TestFilter(t *testing.T) {
	var f Filter
	if wants(&f, 1, 39) {
		t.Fatal("no rule wanted a call")
	}
	for _, line := range []string{"-a always,exit -F pid=5", "-a always,exit -S 59 -S 2"} {
		if err := f.Apply(line); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	for _, c := range []struct {
		pid  int
		nr   uint64
		want bool
	}{{5, 39, true}, {6, 39, false}, {6, 59, true}, {6, 2, true}, {6, 600, false}} {
		if got := wants(&f, c.pid, c.nr); got != c.want {
			t.Errorf("wants(%d, %d) = %v", c.pid, c.nr, got)
		}
	}
	if err := f.Apply("-D"); err != nil || wants(&f, 5, 39) || f.Rules() != 0 {
		t.Fatalf("-D left rules (%v)", err)
	}
}

func TestFilterRefusesWhatItCannotHonour(t *testing.T) {
	var f Filter
	for _, line := range []string{"-a never,task", "-a always,user", "-a always,exit -F uid=root", "-a always,exit -S execvee",
		"-a always,exit -S 9999", "-a always,exit -F arch=b32", "-a always,exit -F obj_uid=0", "-a always,exit -F pid=x",
		"-a always,exit -S", "-a always,exit -F perm=wa", "-a always,exit -C uid<euid", "-a always,exit -C uid!=pid",
		"-a always,exit -F exit=EACCES", "-a always,exit -F path=rel", "-w etc", "-w /etc -p q", "-b 8192", "-f 2"} {
		if err := f.Apply(line); !errors.Is(err, ErrRule) {
			t.Errorf("%q: %v", line, err)
		}
	}
	if f.Rules() != 0 {
		t.Fatal("a refused line left a rule")
	}
}

func TestControlRecordsEachChange(t *testing.T) {
	l := fixedLog()
	d := Device{l}
	if n, err := d.Write([]byte("-a always,exit -F pid=3\n\n")); err != nil || n != 25 {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if _, err := d.Write([]byte("-x\n")); err != syscall.EINVAL {
		t.Fatalf("a bad line: %v", err)
	}
	h, _ := d.Open()
	b := make([]byte, 4096)
	n, _ := h.Read(b)
	lines := strings.Split(strings.TrimSpace(string(b[:n])), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"rules":1`) || !strings.Contains(lines[1], `"error"`) {
		t.Fatalf("records = %q", lines)
	}
}

// A reader behind the ring is told how many it missed, then reads on.
func TestReaderLearnsWhatItLost(t *testing.T) {
	l := fixedLog()
	h, _ := Device{l}.Open()
	for i := 0; i < RingRecords+10; i++ {
		l.Emit(TypeAudit, nil, Fields{"op": "x"})
	}
	b := make([]byte, 1<<20)
	n, err := h.Read(b)
	if err != nil || n == 0 {
		t.Fatalf("Read = %d, %v", n, err)
	}
	if c := bytes.Count(b[:n], []byte("\n")); c != RingRecords {
		t.Fatalf("%d lines, want the ring's %d", c, RingRecords)
	}
	n, _ = h.Read(b) // the lost record came after the ring's last
	var m map[string]any
	if err := json.Unmarshal(b[:n], &m); err != nil || m["op"] != "lost" || m["count"] != float64(10) {
		t.Fatalf("next = %s (%v)", b[:n], err)
	}
}

func TestReadWaitsAndCancels(t *testing.T) {
	l := fixedLog()
	h, _ := Device{l}.Open()
	r := h.(*reader)
	if rev, _ := r.Poll(); rev != 0x4 { // POLLOUT alone
		t.Fatalf("Poll = %#x with nothing in it", rev)
	}
	cancel := make(chan struct{})
	close(cancel)
	if _, err := r.ReadCancel(make([]byte, 100), cancel); err != syscall.EINTR {
		t.Fatalf("cancel: %v", err)
	}
	done := make(chan int)
	go func() {
		n, _ := r.Read(make([]byte, 4096))
		done <- n
	}()
	l.Emit(TypePower, nil, Fields{"op": "restart"})
	if n := <-done; n == 0 {
		t.Fatal("a waiting read got nothing")
	}
	l.Emit(TypePower, nil, Fields{"op": "restart"})
	if _, err := r.Read(make([]byte, 10)); err != syscall.EINVAL {
		t.Fatalf("a short buffer: %v", err)
	}
}
