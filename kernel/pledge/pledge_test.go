package pledge

// pledge_test.go - promise strings, and the compiled programs run by
// kernel/seccomp's interpreter (W38-S04): what each promise allows and
// refuses, argument rules included, and every set's program checked.

import (
	"testing"

	"burrow/kernel/seccomp"
)

func TestParse(t *testing.T) {
	s, err := Parse("  stdio rpath\tinet ")
	if err != nil || s != Stdio|Rpath|Inet || s.String() != "stdio rpath inet" {
		t.Errorf("Parse = %v %v (%q)", s, err, s.String())
	}
	if _, err := Parse("stdio tmppath"); err != ErrInvalid {
		t.Errorf("an unknown promise: %v", err)
	}
	if s, _ := Parse(""); s != 0 {
		t.Errorf("empty: %v", s)
	}
}

func run(s Set, nr int, args ...uint64) uint32 {
	d := seccomp.Data{NR: int32(nr), Arch: seccomp.ArchX86_64}
	copy(d.Args[:], args)
	return seccomp.Run(Compile(s), &d)
}

func TestCompiledAnswers(t *testing.T) {
	const allow, kill, nosys = seccomp.RetAllow, seccomp.RetKillProcess, seccomp.RetErrno | 38
	for _, c := range []struct {
		name string
		s    Set
		nr   int
		args []uint64
		want uint32
	}{
		{"getpid", Stdio, 39, nil, allow},
		{"exit always", 0, 60, nil, allow},
		{"pledge always", 0, SysPledge, nil, allow},
		{"open without rpath", Stdio, 2, []uint64{0, 0}, kill},
		{"open for reading", Stdio | Rpath, 2, []uint64{0, 0}, allow},
		{"openat for reading", Stdio | Rpath, 257, []uint64{0, 0, 0}, allow},
		{"open for writing, rpath", Stdio | Rpath, 2, []uint64{0, oWronly}, kill},
		{"O_TRUNC, rpath", Stdio | Rpath, 2, []uint64{0, oTrunc}, kill},
		{"open for writing, wpath", Stdio | Wpath, 2, []uint64{0, oWronly}, allow},
		{"O_RDWR wants both", Stdio | Wpath, 2, []uint64{0, 2}, kill},
		{"O_CREAT without cpath", Stdio | Rpath | Wpath, 257, []uint64{0, 0, oWronly | oCreat}, kill},
		{"O_CREAT with cpath", Stdio | Wpath | Cpath, 257, []uint64{0, 0, oWronly | oCreat}, allow},
		{"error: ENOSYS", Stdio | Error, 2, []uint64{0, 0}, nosys},
		{"mmap PROT_EXEC", Stdio, 9, []uint64{0, 4096, 5}, kill},
		{"mmap plain", Stdio, 9, []uint64{0, 4096, 3}, allow},
		{"mmap prot_exec", Stdio | ProtExec, 9, []uint64{0, 4096, 5}, allow},
		{"FIONREAD", Stdio, 16, []uint64{0, 0x541B}, allow},
		{"BUG-0297: TIOCGWINSZ without tty", Stdio, 16, []uint64{1, 0x5413}, allow},
		{"BUG-0297: TCGETS without tty", Stdio, 16, []uint64{0, 0x5401}, allow},
		{"TCSETS without tty", Stdio, 16, []uint64{0, 0x5402}, kill},
		{"TIOCSWINSZ without tty", Stdio, 16, []uint64{0, 0x5414}, kill},
		{"TCGETS with tty", Stdio | Tty, 16, []uint64{0, 0x5401}, allow},
		{"OSS with audio", Stdio | Audio, 16, []uint64{3, 0xC0045002}, allow},
		{"inet socket", Stdio | Inet, 41, []uint64{afInet, 1, 0}, allow},
		{"unix socket, inet only", Stdio | Inet, 41, []uint64{afUnix, 1, 0}, kill},
		{"unix socket", Stdio | Unix, 41, []uint64{afUnix, 1, 0}, allow},
		{"a thread", Stdio, 56, []uint64{cloneThread | 0x100}, allow},
		{"fork's clone", Stdio, 56, []uint64{17}, kill},
		{"fork's clone, proc", Stdio | Proc, 56, []uint64{17}, allow},
		{"prlimit read", Stdio, 302, []uint64{0, 7, 0, 0x1000}, allow},
		{"prlimit set", Stdio, 302, []uint64{0, 7, 0x1000, 0}, kill},
		{"prlimit set, high word", Stdio, 302, []uint64{0, 7, 1 << 40, 0}, kill},
		{"execve", Stdio, 59, nil, kill},
		{"execve, exec", Stdio | Exec, 59, nil, allow},
		{"unlink, cpath", Stdio | Cpath, 87, nil, allow},
		{"setuid, id", Stdio | ID, 105, nil, allow},
	} {
		if got := run(c.s, c.nr, c.args...); got != c.want {
			t.Errorf("%s: %#x, want %#x", c.name, got, c.want)
		}
	}
	d := seccomp.Data{NR: 39, Arch: 0x40000003} // i386: refused before the number
	if seccomp.Run(Compile(Stdio), &d) != seccomp.RetKillProcess {
		t.Errorf("another arch")
	}
}

func TestEverySetChecks(t *testing.T) {
	for i := range names {
		s := Set(1)<<i | Stdio
		if err := seccomp.Check(Compile(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	all := Set(1)<<len(names) - 1
	if p := Compile(all); seccomp.Check(p) != nil || len(p) > seccomp.MaxInsns {
		t.Errorf("every promise: %d instructions", len(p))
	}
}

func TestNeeds(t *testing.T) {
	for nr, want := range map[int]string{39: "stdio", 59: "exec", 2: "rpath", 41: "inet", 99: "vminfo"} {
		if got := Needs(nr); got != want {
			t.Errorf("Needs(%d) = %q, want %q", nr, got, want)
		}
	}
}

func TestLacks(t *testing.T) {
	for _, c := range []struct {
		s    Set
		nr   int
		a    [6]uint64
		want string
	}{
		{Stdio, 2, [6]uint64{0, 0}, "rpath"},
		{Stdio | Rpath, 2, [6]uint64{0, 1}, "wpath"},      // O_WRONLY
		{Stdio | Rpath, 2, [6]uint64{0, 0o1100}, "rpath"}, // O_WRONLY|O_CREAT|O_TRUNC needs two: Needs's answer
		{Stdio | Inet, 41, [6]uint64{1, 1}, "unix"},       // AF_UNIX
		{Stdio, 9, [6]uint64{0, 4096, 5, 0x22}, "prot_exec"},
		{Stdio, 57, [6]uint64{}, "proc"},
	} {
		if got := Lacks(c.s, c.nr, c.a); got != c.want {
			t.Errorf("Lacks(%v, %d, %v) = %q, want %q", c.s, c.nr, c.a, got, c.want)
		}
	}
}
