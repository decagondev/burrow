package pledge

// table.go - which Linux calls each promise allows (W38-S04), after
// OpenBSD's kern_pledge.c: calls[p] are allowed whatever their arguments;
// ruled are calls whose arguments decide (open's flags, mmap's PROT_EXEC,
// ioctl's request, socket's domain, clone's flags, prlimit64's new limit).
// Never lists a call under a promise that OpenBSD would not grant it for.

// Burrow's own calls (include/burrow/pledge.h).
const (
	SysPledge = 0x4010
	SysUnveil = 0x4011
)

// sysClone3 passes its flags in memory, where no rule can read them: all
// of it is proc's (BUG-0325).
const sysClone3 = 435

// always are allowed to every pledged process: leaving, a signal's
// return, and the calls that only narrow it further.
var always = []int{60, 231, 15, SysPledge, SysUnveil}

var calls = map[Set][]int{
	Stdio: {
		0, 1, 3, 5, 7, 8, 11, 40, 61, 247, 12, 13, 14, 17, 18, 19, 20, 22, 23, 24, 25, 26, 27, 28, 32, 33, 34, 35, 36, 37, 38, 39,
		44, 45, 46, 47, 48, 53, 63, 72, 74, 75, 77, 95, 96, 97, 98, 100, 102, 104, 107, 108, 110, 111, 115, 118,
		120, 121, 124, 127, 128, 130, 131, 158, 186, 200, 202, 204, 218, 219, 228, 229, 230, 232, 233, 234, 270,
		271, 273, 274, 281, 284, 290, 291, 292, 293, 295, 296, 309, 318, 324, 334,
	},
	Rpath:   {4, 6, 21, 79, 80, 81, 89, 137, 138, 217, 262, 267, 269, 332, 439},
	Wpath:   {76},
	Cpath:   {82, 83, 84, 86, 87, 88, 258, 263, 264, 265, 266, 316},
	Dpath:   {133, 259},
	Fattr:   {90, 91, 132, 235, 261, 268, 280},
	Chown:   {92, 93, 94, 260},
	Flock:   {73},
	Inet:    {42, 43, 49, 50, 51, 52, 54, 55, 288},
	Unix:    {42, 43, 49, 50, 51, 52, 54, 55, 288},
	DNS:     {42, 49, 51, 54, 55},
	Tty:     {},
	Proc:    {57, 58, 62, 109, 112, 140, 141, 203, sysClone3},
	Exec:    {59, 322},
	ID:      {105, 106, 113, 114, 116, 117, 119, 122, 123, 160},
	Settime: {159, 164, 227},
	Vminfo:  {99},
}

// Linux's values the argument rules test.
const (
	oAccMode, oWronly = 3, 1
	oCreat, oTrunc    = 0o100, 0o1000
	oTmpfile          = 0o20000000
	protExec          = 4
	cloneThread       = 0x10000
	afUnix, afInet    = 1, 2
	afInet6           = 10
)

// ioctls every promise set allows (OpenBSD's always-allowed FIO* requests).
var fioctls = []uint32{0x541B, 0x5421, 0x5451, 0x5450, 0x5452} // FIONREAD FIONBIO FIOCLEX FIONCLEX FIOASYNC

// askTTY only ask: isatty is TIOCGWINSZ in musl, which its stdio calls at
// the first write to stdout, and TCGETS elsewhere, so stdio needs them
// (BUG-0297). Changing a terminal stays tty's.
var askTTY = []uint32{0x5413, 0x5401} // TIOCGWINSZ TCGETS

// ttyIoctls are tty's: setting termios and the window size, the foreground
// group.
var ttyIoctls = []uint32{0x5402, 0x5403, 0x5404, 0x5414, 0x540F, 0x5410, 0x540B}

// rule is a call whose arguments decide; block says how for a set (nil:
// the call is not allowed at all).
type rule struct {
	nr    int
	why   string // the promise an audit record names when it refuses
	block func(Set) *block
}

var ruled = []rule{
	{2, "rpath", func(s Set) *block { return openBlock(s, 1) }},
	{257, "rpath", func(s Set) *block { return openBlock(s, 2) }},
	{85, "cpath", creatBlock},
	{9, "prot_exec", func(s Set) *block { return protBlock(s, 2) }},
	{10, "prot_exec", func(s Set) *block { return protBlock(s, 2) }},
	{329, "prot_exec", func(s Set) *block { return protBlock(s, 2) }},
	{16, "tty", ioctlBlock},
	{41, "inet", socketBlock},
	{56, "proc", cloneBlock},
	{302, "id", prlimitBlock},
}

// openBlock is open's (flags in argument arg): what the access mode and
// O_CREAT/O_TRUNC need, each promise's part.
func openBlock(s Set, arg int) *block {
	if s&(Rpath|Wpath|Cpath) == 0 {
		return nil
	}
	b := &block{}
	if s&Rpath == 0 { // reading wants rpath: only O_WRONLY
		b.deny(arg, oAccMode, opNe, oWronly)
	}
	if s&Wpath == 0 { // writing wants wpath
		b.deny(arg, oAccMode, opNe, 0)
		b.deny(arg, oTrunc, opSet, 0)
	}
	if s&Cpath == 0 {
		b.deny(arg, oCreat|oTmpfile, opSet, 0)
	}
	return b
}

// creatBlock is creat's, an open that writes, makes and empties: both
// wpath and cpath (BUG-0325: cpath alone was enough).
func creatBlock(s Set) *block {
	if s&Wpath == 0 || s&Cpath == 0 {
		return nil
	}
	return &block{}
}

func protBlock(s Set, arg int) *block {
	if s&Stdio == 0 {
		return nil
	}
	b := &block{}
	if s&ProtExec == 0 {
		b.deny(arg, protExec, opSet, 0)
	}
	return b
}

func ioctlBlock(s Set) *block {
	if s&Stdio == 0 {
		return nil
	}
	b := &block{}
	for _, r := range fioctls {
		b.allow(1, 0xFFFFFFFF, r)
	}
	for _, r := range askTTY {
		b.allow(1, 0xFFFFFFFF, r)
	}
	if s&Tty != 0 {
		for _, r := range ttyIoctls {
			b.allow(1, 0xFFFFFFFF, r)
		}
	}
	if s&Audio != 0 {
		b.allow(1, 0xFF00, 'P'<<8) // OSS's SNDCTL_DSP_*
	}
	if s&Video != 0 {
		b.allow(1, 0xFF00, 0x46<<8) // FBIO*
		b.allow(1, 0xFF00, 'E'<<8)  // EVIOC*
	}
	b.only = true
	return b
}

func socketBlock(s Set) *block {
	b := &block{only: true}
	if s&(Inet|DNS) != 0 {
		b.allow(0, 0xFFFFFFFF, afInet)
		b.allow(0, 0xFFFFFFFF, afInet6)
	}
	if s&Unix != 0 {
		b.allow(0, 0xFFFFFFFF, afUnix)
	}
	if len(b.anyOf) == 0 {
		return nil
	}
	return b
}

func cloneBlock(s Set) *block {
	switch {
	case s&Proc != 0:
		return &block{}
	case s&Stdio != 0: // a thread is stdio's (OpenBSD's __tfork)
		b := &block{}
		b.deny(0, cloneThread, opEq, 0)
		return b
	}
	return nil
}

func prlimitBlock(s Set) *block {
	switch {
	case s&ID != 0:
		return &block{}
	case s&Stdio != 0: // reading a limit; setting one is id's
		b := &block{}
		b.deny(2, 0xFFFFFFFF, opNe, 0)
		b.denyHigh(2)
		return b
	}
	return nil
}
