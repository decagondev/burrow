package proc

// hostname.go - the node and domain names uname reports (W17-S04), set by
// sethostname and setdomainname (CAP_SYS_ADMIN since W39-S02), "burrow"
// and "(none)" until then; the kernel gives /etc/hostname's at boot. One per UTS namespace
// since W39-S02 (jail.go); /proc/sys/kernel/hostname shows the first one's. Docs: POSIX_COVERAGE.md.

import (
	"strings"
	"syscall"
)

// uname's other fields, which /proc/version and /proc/sys/kernel repeat
const (
	unameSys     = "Burrow"
	unameMachine = "x86_64"
)

// The release and version are the Makefile's (-X: "0.<wave>" and
// "#1 W<wave> <commit>"); these stand in for builds without it (go test).
var (
	unameRelease = "0.0"
	unameVersion = "#1 unversioned"
)

const (
	defaultHost   = "burrow"
	defaultDomain = "(none)"
	hostMax       = 64 // __NEW_UTS_LEN
)

// host is the node and domain names of the UTS namespace u (W39-S02).
func (u *utsNS) host() (node, domain string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	node, domain = u.hostname, u.domainname
	if node == "" {
		node = defaultHost
	}
	if domain == "" {
		domain = defaultDomain
	}
	return node, domain
}

// SetHostname gives the machine the name in text, /etc/hostname's (BUG-0313);
// false, and nothing done, if its first word is none or too long.
func (s *System) SetHostname(text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 || len(f[0]) > hostMax {
		return false
	}
	u := s.rootJail.uts
	u.mu.Lock()
	u.hostname = f[0]
	u.mu.Unlock()
	return true
}

// setName reads n bytes at va as a new name for *dst.
func (p *Process) setName(dst *string, va, n uint64) int64 {
	if c := p.Cred(); !c.nsCapable(p.jail().uts.owner, capSysAdmin) { // W39-S02: as Linux, CAP_SYS_ADMIN in the UTS namespace (W41-S08: its owner's)
		return -int64(syscall.EPERM)
	}
	if n > hostMax {
		return -int64(syscall.EINVAL)
	}
	b := make([]byte, n)
	if err := p.mem.CopyIn(va, b); err != nil {
		return errno(err)
	}
	u := p.jail().uts
	u.mu.Lock()
	*dst = string(b)
	u.mu.Unlock()
	return 0
}

// sethostname(name, len) and setdomainname(name, len).
func sysSethostnameFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.setName(&p.jail().uts.hostname, a[0], a[1]))
}

func sysSetdomainnameFn(p *Process, a [6]uint64) (int64, bool) {
	return ok(p.setName(&p.jail().uts.domainname, a[0], a[1]))
}

func init() {
	table[170] = sysSethostnameFn
	table[171] = sysSetdomainnameFn
}
