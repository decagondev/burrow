// scload runs a program under a seccomp profile in Docker's JSON format
// (W38-S02): it compiles the profile (burrow/user/go/seccomp), sets
// no_new_privs, installs the filter on every thread (TSYNC) and executes
// the program, as runc does for a container. With -probe it instead
// makes calls whose answer under Docker's default profile is known and
// prints each, then "scload: probe ok" or "scload: probe FAIL"; the same
// lines on the host's Linux and on Burrow say the compiler and the kernel
// agree. Usage:
//
//	scload [-profile file] [-kernel 6.6] [-log] -probe
//	scload [-profile file] [-kernel 6.6] [-log] -- program [args...]
//
// Never runs the program without the filter in place.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S02).
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"burrow/user/go/seccomp"
)

const (
	sysSeccomp      = 317
	setModeFilter   = 1
	filterFlagTsync = 1
	filterFlagLog   = 2 // SECCOMP_FILTER_FLAG_LOG: every answer but allow is an audit record
	prSetNoNewPrivs = 38
	afVsock         = 40
	cloneNewuser    = 0x10000000
	eperm, enosys   = syscall.EPERM, syscall.ENOSYS
	defaultProfile  = "/etc/seccomp/docker-default.json"
)

func main() {
	profile := flag.String("profile", defaultProfile, "a profile in Docker's JSON format")
	kernel := flag.String("kernel", "6.6", "the kernel version includes and excludes are decided against")
	probe := flag.Bool("probe", false, "make known calls under the profile and print their answers")
	logged := flag.Bool("log", false, "install with SECCOMP_FILTER_FLAG_LOG, so refusals are audit records (W38-S07)")
	flag.Parse()
	if !*probe && flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: scload [-profile file] [-kernel 6.6] [-log] (-probe | -- program [args...])")
		os.Exit(2)
	}
	b, err := os.ReadFile(*profile)
	check(err)
	p, err := seccomp.Parse(b)
	check(err)
	seccomp.AllowNarrowing(p) // the program may still pledge and unveil itself (W38-S07)
	env := seccomp.Env{Caps: map[string]bool{}}
	for _, c := range seccomp.DefaultCaps {
		env.Caps[c] = true
	}
	fmt.Sscanf(*kernel, "%d.%d", &env.Kernel[0], &env.Kernel[1])
	prog, err := seccomp.Compile(p, env)
	check(err)
	runtime.LockOSThread() // the thread that installs the filter is the one that executes
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); e != 0 {
		check(fmt.Errorf("prctl(PR_SET_NO_NEW_PRIVS): %v", e))
	}
	code := seccomp.Bytes(prog)
	fprog := struct {
		len uint16
		_   [6]byte
		ptr unsafe.Pointer
	}{len: uint16(len(prog)), ptr: unsafe.Pointer(&code[0])}
	flags := uintptr(filterFlagTsync)
	if *logged {
		flags |= filterFlagLog
	}
	r, _, e := syscall.RawSyscall(sysSeccomp, setModeFilter, flags, uintptr(unsafe.Pointer(&fprog)))
	runtime.KeepAlive(code)
	if e != 0 || r != 0 {
		check(fmt.Errorf("seccomp(SET_MODE_FILTER, TSYNC): %d %v", r, e))
	}
	if *probe {
		os.Exit(probes(len(prog)))
	}
	path := flag.Arg(0)
	err = syscall.Exec(path, flag.Args(), os.Environ())
	check(fmt.Errorf("exec %s: %v", path, err))
}

// probes makes each call and compares its answer with Docker's profile's.
func probes(n int) int {
	fmt.Printf("scload: %d instructions installed\n", n)
	bad := 0
	try := func(name string, want syscall.Errno, nr uintptr, args ...uintptr) {
		var a [6]uintptr
		copy(a[:], args)
		_, _, e := syscall.RawSyscall6(nr, a[0], a[1], a[2], a[3], a[4], a[5])
		ok := e == want
		if want == 0 && e != 0 { // allowed: any answer but the filter's EPERM
			ok = e != eperm
		}
		res := "ok"
		if !ok {
			res, bad = "FAIL", bad+1
		}
		fmt.Printf("scload: %s %s (errno %d)\n", name, res, e)
	}
	try("getpid allowed", 0, syscall.SYS_GETPID)
	try("uname allowed", 0, syscall.SYS_UNAME, uintptr(unsafe.Pointer(new(syscall.Utsname))))
	try("reboot refused", eperm, syscall.SYS_REBOOT, 0, 0, 0)
	try("mount refused", eperm, syscall.SYS_MOUNT)
	try("unshare refused", eperm, syscall.SYS_UNSHARE, cloneNewuser)
	try("keyctl refused", eperm, 250) // keyctl
	try("clone3 is ENOSYS", enosys, 435)
	try("vsock refused", eperm, syscall.SYS_SOCKET, afVsock, syscall.SOCK_STREAM)
	try("personality(1) refused", eperm, syscall.SYS_PERSONALITY, 1)
	try("personality query allowed", 0, syscall.SYS_PERSONALITY, 0xffffffff)
	try("settimeofday refused", eperm, syscall.SYS_SETTIMEOFDAY, 0, 0)
	try("x32 getpid refused", eperm, syscall.SYS_GETPID|0x40000000)
	if bad == 0 {
		fmt.Println("scload: probe ok")
		return 0
	}
	fmt.Println("scload: probe FAIL")
	return 1
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "scload:", err)
		os.Exit(1)
	}
}
