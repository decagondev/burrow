package proc

// manual_test.go - the manual follows the kernel (W58-S02): every system
// call in table and ttable has a page in docs/man/man2, by its name among
// the page's .Nm lines; no page names a call the kernel does not serve; and
// POSIX_COVERAGE.md has a row for each. MAN_CALLS=1 prints the calls
// ("call: <nr> <name>") for scripts/man-skeleton.py.
// Docs: docs/04-plan/waves/WAVE-58-manual.md (S02), docs/man/README.md.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"burrow/kernel/audit"
	"burrow/kernel/pledge"
)

const (
	manDir       = "../../docs/man/man2"
	coverageFile = "../../docs/02-architecture/POSIX_COVERAGE.md"
)

// burrowCalls are the names of Burrow's own calls, as their headers have them.
var burrowCalls = map[uint64]string{
	pledge.SysPledge: "pledge", pledge.SysUnveil: "unveil", sysBurrowNAT: "burrow_nat",
}

// manAliases are calls whose page names the C function programs use, where
// the kernel's name differs (scripts/man-lint.py has them too).
var manAliases = map[string]string{
	"exit": "_exit", "newfstatat": "fstatat", "pselect6": "pselect", "umount2": "umount",
	"pread64": "pread", "pwrite64": "pwrite", "fadvise64": "posix_fadvise", "prlimit64": "prlimit",
	"rt_sigaction": "sigaction", "rt_sigprocmask": "sigprocmask", "rt_sigpending": "sigpending", "rt_sigsuspend": "sigsuspend",
	"rt_sigtimedwait": "sigtimedwait", "rt_sigreturn": "sigreturn", "signalfd4": "signalfd", "eventfd2": "eventfd",
	"rt_sigqueueinfo": "sigqueue",
}

func servedCalls(t *testing.T) map[string]uint64 {
	out := map[string]uint64{}
	add := func(nr uint64) {
		name, ok := burrowCalls[nr]
		if !ok {
			name = audit.CallName(nr)
		}
		if _, err := strconv.Atoi(name); err == nil || name == "" {
			t.Errorf("call %d has no name in kernel/audit/names.go", nr)
		}
		out[name] = nr
	}
	for nr := range table {
		add(nr)
	}
	for nr := range ttable {
		add(nr)
	}
	return out
}

// pageNames are the calls a page's .Nm lines before SYNOPSIS name.
func pageNames(t *testing.T, path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head, _, ok := strings.Cut(string(b), "\n.Sh SYNOPSIS\n")
	if !ok {
		t.Errorf("%s has no SYNOPSIS", path)
	}
	var names []string
	for _, l := range strings.Split(head, "\n") {
		if rest, isName := strings.CutPrefix(l, ".Nm "); isName {
			names = append(names, strings.Fields(rest)[0])
		}
	}
	return names
}

func TestManualHasEveryCall(t *testing.T) {
	served := servedCalls(t)
	if os.Getenv("MAN_CALLS") != "" {
		for name, nr := range served {
			fmt.Printf("call: %d %s\n", nr, name)
		}
	}
	on := map[string]string{} // a call's page
	pages, _ := filepath.Glob(manDir + "/*.2")
	for _, p := range pages {
		for _, n := range pageNames(t, p) {
			if other := on[n]; other != "" {
				t.Errorf("%s and %s both document %s", other, p, n)
			}
			on[n] = p
		}
	}
	for name := range served {
		doc := on[name]
		if alias := manAliases[name]; alias != "" && doc == "" {
			doc = on[alias]
		}
		if doc == "" {
			t.Errorf("%s has no page in docs/man/man2 (scripts/man-skeleton.py %s starts one)", name, name)
		}
	}
	delete(on, "intro") // what the calls have in common
	for name, p := range on {
		_, ok := served[name]
		for call, alias := range manAliases {
			_, callServed := served[call]
			ok = ok || alias == name && callServed
		}
		if !ok {
			t.Errorf("%s documents %s, which the kernel does not serve", p, name)
		}
	}
}

func TestCoverageHasEveryCall(t *testing.T) {
	b, err := os.ReadFile(coverageFile)
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| [0-9][^|]*\\|([^|]*)\\|")
	quoted := regexp.MustCompile("`(\\w+)`")
	have := map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(string(b), -1) {
		for _, q := range quoted.FindAllStringSubmatch(m[1], -1) {
			have[q[1]] = true
		}
	}
	for name, nr := range servedCalls(t) {
		if !have[name] {
			t.Errorf("POSIX_COVERAGE.md has no row for %s (%d)", name, nr)
		}
	}
}
