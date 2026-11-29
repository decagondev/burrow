// burrow.go - Burrow's own calls in a profile (W38-S07): pledge and unveil
// (0x4010, 0x4011, <burrow/pledge.h>) by name, and AllowNarrowing, which
// lets a profile's program pass them as Docker's default profile passes
// seccomp and landlock_*: they only take rights away. Without it, Docker's
// default action refuses them and a service under the profile cannot
// pledge itself (busybox httpd under svc). Never allows a call that can
// give a process more than it has.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S07).

package seccomp

// Burrow's calls, beside Linux's Numbers.
const (
	NrPledge = 0x4010
	NrUnveil = 0x4011
)

func init() {
	Numbers["pledge"] = NrPledge
	Numbers["unveil"] = NrUnveil
}

// AllowNarrowing appends a rule allowing pledge and unveil to p.
func AllowNarrowing(p *Profile) {
	p.Syscalls = append(p.Syscalls, Rule{Names: []string{"pledge", "unveil"}, Action: "SCMP_ACT_ALLOW"})
}
