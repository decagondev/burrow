package seccomp

// compile_test.go - compiled profiles decide as their rules say: Docker's
// default profile (initrd/etc/seccomp/docker-default.json) for calls whose
// answer is known, and each argument operator around its boundaries.

import (
	"encoding/binary"
	"os"
	"testing"
)

// run is the subset of classic BPF the compiler emits.
func run(t *testing.T, prog []Insn, nr int, arch uint32, args [6]uint64) uint32 {
	var d [64]byte
	binary.LittleEndian.PutUint32(d[0:], uint32(nr))
	binary.LittleEndian.PutUint32(d[4:], arch)
	for i, a := range args {
		binary.LittleEndian.PutUint64(d[16+8*i:], a)
	}
	var a uint32
	for pc := 0; pc < len(prog); pc++ {
		in := prog[pc]
		switch in.Code {
		case bpfLdAbs:
			a = binary.LittleEndian.Uint32(d[in.K:])
		case bpfAnd:
			a &= in.K
		case bpfJeq, bpfJgt, bpfJge:
			hit := a == in.K
			if in.Code == bpfJgt {
				hit = a > in.K
			} else if in.Code == bpfJge {
				hit = a >= in.K
			}
			if hit {
				pc += int(in.Jt)
			} else {
				pc += int(in.Jf)
			}
		case bpfRet:
			return in.K
		default:
			t.Fatalf("opcode %#x", in.Code)
		}
	}
	t.Fatal("ran off the end")
	return 0
}

func TestDockerDefault(t *testing.T) {
	b, err := os.ReadFile("../../../initrd/etc/seccomp/docker-default.json")
	if err != nil {
		t.Skip(err)
	}
	p, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	caps := map[string]bool{}
	for _, c := range DefaultCaps {
		caps[c] = true
	}
	prog, err := Compile(p, Env{Caps: caps, Kernel: [2]int{6, 6}})
	if err != nil {
		t.Fatal(err)
	}
	const eperm, enosys = retErrno | 1, retErrno | 38
	for _, c := range []struct {
		name string
		args [6]uint64
		want uint32
	}{
		{"getpid", [6]uint64{}, retAllow},
		{"reboot", [6]uint64{}, eperm},          // CAP_SYS_BOOT not held
		{"mount", [6]uint64{}, eperm},           // not in the profile
		{"clone3", [6]uint64{}, enosys},         // without CAP_SYS_ADMIN
		{"ptrace", [6]uint64{}, retAllow},       // minKernel 4.8
		{"socket", [6]uint64{2, 1}, retAllow},   // AF_INET: < 3
		{"socket", [6]uint64{16, 3}, retAllow},  // AF_NETLINK
		{"socket", [6]uint64{40, 1}, eperm},     // AF_VSOCK: not listed
		{"personality", [6]uint64{8}, retAllow}, // UNAME26
		{"personality", [6]uint64{1}, eperm},
		{"personality", [6]uint64{1 << 32}, eperm}, // the high word counts
		{"clone", [6]uint64{0x11}, retAllow},       // SIGCHLD: no namespace flags
		{"clone", [6]uint64{0x20000000}, eperm},    // CLONE_NEWUSER
		{"chroot", [6]uint64{}, retAllow},          // CAP_SYS_CHROOT is Docker's
		{"settimeofday", [6]uint64{}, eperm},
	} {
		if got := run(t, prog, Numbers[c.name], archX86_64, c.args); got != c.want {
			t.Errorf("%s%v: %#x, want %#x", c.name, c.args, got, c.want)
		}
	}
	if got := run(t, prog, Numbers["getpid"], 0x40000003, [6]uint64{}); got != retKillProcess {
		t.Errorf("i386: %#x", got)
	}
	if got := run(t, prog, Numbers["getpid"]|x32Bit, archX86_64, [6]uint64{}); got != eperm {
		t.Errorf("x32: %#x", got)
	}
}

func TestOperators(t *testing.T) {
	const v = 0x1_0000_0005
	for _, c := range []struct {
		op   string
		arg  uint64
		pass bool
	}{
		{"SCMP_CMP_EQ", v, true}, {"SCMP_CMP_EQ", 5, false},
		{"SCMP_CMP_NE", v, false}, {"SCMP_CMP_NE", 5, true}, {"SCMP_CMP_NE", v + 1, true},
		{"SCMP_CMP_LT", v - 1, true}, {"SCMP_CMP_LT", v, false}, {"SCMP_CMP_LT", 6, true}, {"SCMP_CMP_LT", 2 << 32, false},
		{"SCMP_CMP_LE", v, true}, {"SCMP_CMP_LE", v + 1, false},
		{"SCMP_CMP_GT", v + 1, true}, {"SCMP_CMP_GT", v, false}, {"SCMP_CMP_GT", 1 << 40, true}, {"SCMP_CMP_GT", 7, false},
		{"SCMP_CMP_GE", v, true}, {"SCMP_CMP_GE", v - 1, false},
	} {
		p := &Profile{DefaultAction: "SCMP_ACT_ERRNO", Syscalls: []Rule{{Names: []string{"getpid"}, Action: "SCMP_ACT_ALLOW",
			Args: []Arg{{Index: 2, Value: v, Op: c.op}}}}}
		prog, err := Compile(p, Env{})
		if err != nil {
			t.Fatal(err)
		}
		got := run(t, prog, Numbers["getpid"], archX86_64, [6]uint64{0, 0, c.arg}) == retAllow
		if got != c.pass {
			t.Errorf("%s %#x against %#x: %v", c.op, c.arg, uint64(v), got)
		}
	}
	p := &Profile{DefaultAction: "SCMP_ACT_KILL_PROCESS", Syscalls: []Rule{{Names: []string{"clone"}, Action: "SCMP_ACT_ALLOW",
		Args: []Arg{{Index: 0, Value: 0xff00, ValueTwo: 0x1100, Op: "SCMP_CMP_MASKED_EQ"}}}}}
	prog, _ := Compile(p, Env{})
	if run(t, prog, Numbers["clone"], archX86_64, [6]uint64{0x11ff}) != retAllow ||
		run(t, prog, Numbers["clone"], archX86_64, [6]uint64{0x12ff}) != retKillProcess {
		t.Errorf("masked eq")
	}
}

// Docker's default profile refuses Burrow's pledge and unveil; with
// AllowNarrowing they pass and nothing else changes (W38-S07).
func TestAllowNarrowing(t *testing.T) {
	b, err := os.ReadFile("../../../initrd/etc/seccomp/docker-default.json")
	if err != nil {
		t.Skip(err)
	}
	env := Env{Caps: map[string]bool{}, Kernel: [2]int{6, 6}}
	for _, c := range DefaultCaps {
		env.Caps[c] = true
	}
	compile := func(narrow bool) []Insn {
		p, err := Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		if narrow {
			AllowNarrowing(p)
		}
		prog, err := Compile(p, env)
		if err != nil {
			t.Fatal(err)
		}
		return prog
	}
	plain, narrow := compile(false), compile(true)
	const eperm = retErrno | 1
	for _, nr := range []int{NrPledge, NrUnveil} {
		if got := run(t, plain, nr, archX86_64, [6]uint64{}); got != eperm {
			t.Errorf("%#x without AllowNarrowing: %#x, want EPERM", nr, got)
		}
		if got := run(t, narrow, nr, archX86_64, [6]uint64{}); got != retAllow {
			t.Errorf("%#x with AllowNarrowing: %#x, want allow", nr, got)
		}
	}
	for _, name := range []string{"getpid", "reboot", "mount", "settimeofday"} {
		if a, b := run(t, plain, Numbers[name], archX86_64, [6]uint64{}), run(t, narrow, Numbers[name], archX86_64, [6]uint64{}); a != b {
			t.Errorf("%s: %#x without, %#x with AllowNarrowing", name, a, b)
		}
	}
}
