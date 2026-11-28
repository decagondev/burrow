// Package pledge is OpenBSD's pledge(2) promises over Linux's calls
// (W38-S04): Parse turns a promise string into a set, and Compile turns a
// set into a classic BPF program for seccomp's machinery (kernel/seccomp)
// that allows the calls and arguments the promises name and answers the
// rest with a kill, or ENOSYS under "error". The table follows OpenBSD's
// kern_pledge.c; what a filter cannot see (a path, a message's control
// data) is left to unveil (Landlock) or granted with the call. Pure: it
// installs nothing and knows nothing of processes. Never grants a call no
// promise names.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S04).
package pledge

import (
	"errors"
	"strings"
)

// Promise is one promise's bit; a Set holds several.
type Set uint64

const (
	Stdio Set = 1 << iota
	Rpath
	Wpath
	Cpath
	Dpath
	Inet
	Unix
	DNS
	Fattr
	Chown
	Flock
	Getpw
	Sendfd
	Recvfd
	Tty
	Proc
	Exec
	ID
	ProtExec
	Settime
	PS
	Vminfo
	Error
	Audio
	Video
	Unveil
)

var names = []string{"stdio", "rpath", "wpath", "cpath", "dpath", "inet", "unix", "dns", "fattr", "chown",
	"flock", "getpw", "sendfd", "recvfd", "tty", "proc", "exec", "id", "prot_exec", "settime", "ps", "vminfo",
	"error", "audio", "video", "unveil"}

// ErrInvalid is an unknown promise (EINVAL).
var ErrInvalid = errors.New("pledge: unknown promise")

// Parse reads a space-separated promise string.
func Parse(s string) (Set, error) {
	var set Set
	for _, w := range strings.Fields(s) {
		i := index(w)
		if i < 0 {
			return 0, ErrInvalid
		}
		set |= 1 << i
	}
	return set, nil
}

func index(w string) int {
	for i, n := range names {
		if n == w {
			return i
		}
	}
	return -1
}

// String is the set as a promise string, in the table's order.
func (s Set) String() string {
	var out []string
	for i, n := range names {
		if s&(1<<i) != 0 {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// Needs is the first promise that would allow call nr with no argument
// rule, or a promise whose argument rule mentions it ("" if none): what an
// audit record says the process lacked.
func Needs(nr int) string {
	for i, n := range names {
		for _, c := range calls[Set(1)<<i] {
			if c == nr {
				return n
			}
		}
	}
	for _, r := range ruled {
		if r.nr == nr {
			return r.why
		}
	}
	return ""
}
