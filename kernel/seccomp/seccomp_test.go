package seccomp

// seccomp_test.go - the checker refuses what Linux refuses, the interpreter
// answers as Linux's would for the same programs, a chain's strictest
// answer wins (W38-S02).

import "testing"

func stmt(code uint16, k uint32) Insn { return Insn{Code: code, K: k} }
func jmp(code uint16, k uint32, jt, jf uint8) Insn {
	return Insn{Code: code, Jt: jt, Jf: jf, K: k}
}

const (
	ldW   = clsLD | sizeW | modeABS
	jeqK  = clsJMP | jmpJEQ | srcK
	jgeK  = clsJMP | jmpJGE | srcK
	jsetK = clsJMP | jmpJSET | srcK
	ret   = clsRET | retK
)

// denyGetpid: arch checked, getpid (39) answered EPERM, the rest allowed.
var denyGetpid = []Insn{
	stmt(ldW, 4),
	jmp(jeqK, ArchX86_64, 1, 0),
	stmt(ret, RetKillProcess),
	stmt(ldW, 0),
	jmp(jeqK, 39, 0, 1),
	stmt(ret, RetErrno|1),
	stmt(ret, RetAllow),
}

func TestCheckAcceptsAndRuns(t *testing.T) {
	if err := Check(denyGetpid); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		d    Data
		want uint32
	}{
		{Data{NR: 39, Arch: ArchX86_64}, RetErrno | 1},
		{Data{NR: 1, Arch: ArchX86_64}, RetAllow},
		{Data{NR: 39, Arch: 0x40000003}, RetKillProcess}, // i386
	} {
		if got := Run(denyGetpid, &c.d); got != c.want {
			t.Errorf("%+v: %#x, want %#x", c.d, got, c.want)
		}
	}
}

func TestCheckRefuses(t *testing.T) {
	long := make([]Insn, MaxInsns+1)
	for i := range long {
		long[i] = stmt(ret, RetAllow)
	}
	for name, prog := range map[string][]Insn{
		"empty":           {},
		"too long":        long,
		"no return last":  {stmt(ldW, 0)},
		"load outside":    {stmt(ldW, 64), stmt(ret, 0)},
		"load unaligned":  {stmt(ldW, 2), stmt(ret, 0)},
		"byte load":       {stmt(clsLD|0x10|modeABS, 0), stmt(ret, 0)},
		"indirect load":   {stmt(clsLD|sizeW|0x40, 0), stmt(ret, 0)},
		"jump out":        {jmp(jeqK, 1, 5, 0), stmt(ret, 0)},
		"ja out":          {stmt(clsJMP|jmpJA, 1), stmt(ret, 0)},
		"div by zero":     {stmt(clsALU|aluDiv|srcK, 0), stmt(ret, 0)},
		"scratch unset":   {stmt(clsLD|modeMEM, 3), stmt(ret, 0)},
		"scratch range":   {stmt(clsST, 16), stmt(ret, 0)},
		"set on one path": {stmt(ldW, 0), jmp(jeqK, 1, 0, 1), stmt(clsST, 2), stmt(clsLD|modeMEM, 2), stmt(ret, 0)},
	} {
		if Check(prog) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := []Insn{stmt(ldW, 0), jmp(jeqK, 1, 0, 1), stmt(clsST, 2), stmt(clsST, 2), stmt(clsLD|modeMEM, 2), stmt(clsRET|retA, 0)}
	if err := Check(ok); err != nil {
		t.Errorf("set on both paths: %v", err)
	}
}

func TestArgumentAndALU(t *testing.T) {
	// a0's low word & 0xff == 7 -> ERRNO 9; (a1 >> 4) + X(=LEN 64) == 66 -> TRAP|5
	prog := []Insn{
		stmt(ldW, 16),
		stmt(clsALU|aluAnd|srcK, 0xff),
		jmp(jeqK, 7, 0, 1),
		stmt(ret, RetErrno|9),
		stmt(clsLDX|sizeW|modeLEN, 0),
		stmt(ldW, 24),
		stmt(clsALU|aluRsh|srcK, 4),
		stmt(clsALU|aluAdd|srcX, 0),
		jmp(jeqK, 66, 0, 1),
		stmt(ret, RetTrap|5),
		stmt(ldW, 24),
		jmp(jsetK, 0x80000000, 0, 1),
		stmt(ret, RetLog),
		stmt(ret, RetAllow),
	}
	if err := Check(prog); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args [6]uint64
		want uint32
	}{
		{[6]uint64{0x107}, RetErrno | 9},
		{[6]uint64{0, 0x20}, RetTrap | 5},
		{[6]uint64{0, 0x80000000}, RetLog},
		{[6]uint64{1, 1}, RetAllow},
	} {
		d := Data{Args: c.args}
		if got := Run(prog, &d); got != c.want {
			t.Errorf("%v: %#x, want %#x", c.args, got, c.want)
		}
	}
	divX := []Insn{stmt(clsLDX|modeIMM, 0), stmt(clsALU|aluDiv|srcX, 0), stmt(ret, RetAllow)}
	if Check(divX) != nil || Run(divX, &Data{}) != RetKillThread {
		t.Errorf("a division by a zero X must end the program with 0")
	}
}

func TestChainStrictestWins(t *testing.T) {
	allow := []Insn{stmt(ret, RetAllow)}
	errno5 := []Insn{stmt(ret, RetErrno|5)}
	errno7 := []Insn{stmt(ret, RetErrno|7)}
	trap := []Insn{stmt(ret, RetTrap)}
	kill := []Insn{stmt(ret, RetKillProcess)}
	f, _ := Push(nil, allow, false)
	f, _ = Push(f, errno5, true)
	f, _ = Push(f, errno7, false)
	if r, by := f.Decide(&Data{}); r != RetErrno|7 || by.Log {
		t.Errorf("tie: %#x (the newest's data wins)", r)
	}
	g, _ := Push(f, trap, false)
	if r, _ := g.Decide(&Data{}); r != RetTrap {
		t.Errorf("trap over errno: %#x", r)
	}
	h, _ := Push(g, kill, false)
	if r, _ := h.Decide(&Data{}); r != RetKillProcess || h.Count() != 5 {
		t.Errorf("kill over all: %#x, %d filters", r, h.Count())
	}
	if !h.Descends(f) || f.Descends(h) || !h.Descends(nil) {
		t.Errorf("Descends")
	}
	var big *Filter
	var err error
	for i := 0; err == nil; i++ {
		big, err = Push(big, make([]Insn, MaxInsns), false)
		if i > 10 {
			t.Fatal("no limit")
		}
	}
	if err != ErrTooLong {
		t.Errorf("chain limit: %v", err)
	}
}

func TestNeedsIP(t *testing.T) {
	f, _ := Push(nil, []Insn{stmt(ldW, 8), stmt(ret, RetAllow)}, false)
	g, _ := Push(nil, denyGetpid, false)
	if !f.NeedsIP || g.NeedsIP {
		t.Errorf("NeedsIP %v %v", f.NeedsIP, g.NeedsIP)
	}
}

func TestAllowCache(t *testing.T) {
	// socket (41) is allowed only for AF_UNIX (a0 == 1): not cacheable
	prog := append([]Insn{}, denyGetpid[:5]...)
	prog[4] = jmp(jeqK, 39, 3, 0)
	prog = append(prog,
		jmp(jeqK, 41, 0, 3),
		stmt(ldW, 16),
		jmp(jeqK, 1, 1, 0),
		stmt(ret, RetErrno|1),
		stmt(ret, RetAllow))
	if err := Check(prog); err != nil {
		t.Fatal(err)
	}
	f, _ := Push(nil, prog, false)
	for nr, want := range map[int32]bool{1: true, 39: false, 41: false, 511: true, 512: false} {
		if got := f.Allowed(&Data{NR: nr, Arch: ArchX86_64}); got != want {
			t.Errorf("nr %d cached %v", nr, got)
		}
	}
	if f.Allowed(&Data{NR: 1, Arch: 0x40000003}) {
		t.Errorf("another arch is never cached")
	}
	g, _ := Push(f, []Insn{stmt(ldW, 0), jmp(jeqK, 1, 0, 1), stmt(ret, RetErrno|2), stmt(ret, RetAllow)}, false)
	if g.Allowed(&Data{NR: 1, Arch: ArchX86_64}) || !g.Allowed(&Data{NR: 2, Arch: ArchX86_64}) {
		t.Errorf("a chain caches what every filter allows")
	}
	if r, _ := g.Decide(&Data{NR: 41, Arch: ArchX86_64, Args: [6]uint64{2}}); r != RetErrno|1 {
		t.Errorf("socket(2): %#x", r)
	}
}
