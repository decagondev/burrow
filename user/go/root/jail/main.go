// jail runs a command in a jail of its own (W39-S07, on every ext2 root):
// a new mount, UTS, IPC, pid, network and cgroup namespace each, a root
// directory pivot_rooted into, a cgroup under /sys/fs/cgroup/jails with
// its limits, a veth end on bridge0 (10.99.0.1/24, masqueraded out of
// eth0), published ports, and root's dangerous capabilities dropped.
//
//	jail run --name N --root DIR [--hostname H] [--net 10.99.0.X/24] [--mem BYTES]
//	         [--pids N] [--cpu PERCENT] [--publish HOSTPORT:JAILPORT]... -- COMMAND...
//	jail list | jail exec N -- COMMAND... | jail stop N
//
// run stays until the command ends, then takes the jail's ports and cgroup
// away. Never runs without root. Docs: docs/04-plan/waves/WAVE-39-jails.md (S07).
package main

import (
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const (
	cgJails  = "/sys/fs/cgroup/jails"
	sysSetns = 308 // setns(2), which package syscall does not name
)

type runOpts struct {
	name, root, hostname string
	addr                 netip.Prefix
	mem                  string
	pids, cpu            int
	publish              []string
	inside, outside      string // the veth end in the jail and the one on the bridge
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func parseRun(args []string) (runOpts, []string, error) {
	var o runOpts
	var net string
	var pub multi
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.StringVar(&o.name, "name", "", "the jail's name")
	fs.StringVar(&o.root, "root", "", "its root directory")
	fs.StringVar(&o.hostname, "hostname", "", "its host name (its name by default)")
	fs.StringVar(&net, "net", "", "its address on bridge0, 10.99.0.X/24")
	fs.StringVar(&o.mem, "mem", "", "memory.max")
	fs.IntVar(&o.pids, "pids", 0, "pids.max")
	fs.IntVar(&o.cpu, "cpu", 0, "a percentage of one CPU (cpu.max)")
	fs.Var(&pub, "publish", "HOSTPORT:JAILPORT, a TCP port of the machine sent to the jail")
	if err := fs.Parse(args); err != nil {
		return o, nil, err
	}
	o.publish = pub
	cmd := fs.Args()
	switch {
	case o.name == "" || o.root == "" || len(cmd) == 0:
		return o, nil, errors.New("run needs --name, --root and a command")
	case o.hostname == "":
		o.hostname = o.name
	}
	if net != "" {
		p, err := netip.ParsePrefix(net)
		if err != nil {
			return o, nil, fmt.Errorf("--net: %v", err)
		}
		o.addr = p
	} else if len(pub) > 0 {
		return o, nil, errors.New("--publish needs --net") // BUG-0311: it was passed over
	}
	short := o.name
	if len(short) > 11 {
		short = short[:11]
	}
	o.inside, o.outside = "vj"+short, "vh"+short
	return o, cmd, nil
}

func put(path, text string) error { return os.WriteFile(path, []byte(text), 0o644) }

// cgroup makes the jail's group with its limits.
func (o runOpts) cgroup() (string, error) {
	put("/sys/fs/cgroup/cgroup.subtree_control", "+pids +memory +cpu")
	os.Mkdir(cgJails, 0o755)
	put(cgJails+"/cgroup.subtree_control", "+pids +memory +cpu")
	dir := cgJails + "/" + o.name
	if ev, err := os.ReadFile(dir + "/cgroup.events"); err == nil && strings.Contains(string(ev), "populated 0") {
		os.Remove(dir) // an empty group a killed run left behind (svc restarts after a kill -9)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", fmt.Errorf("cgroup: %v (is a jail of that name running?)", err)
	}
	limits := map[string]string{}
	if o.mem != "" {
		limits["memory.max"] = o.mem
	}
	if o.pids > 0 {
		limits["pids.max"] = strconv.Itoa(o.pids)
	}
	if o.cpu > 0 {
		limits["cpu.max"] = fmt.Sprintf("%d 100000", o.cpu*1000)
	}
	for f, v := range limits {
		if err := put(dir+"/"+f, v); err != nil {
			return dir, fmt.Errorf("%s: %v", f, err)
		}
	}
	return dir, nil
}

// bridge makes bridge0 and its NAT the first time a jail needs them.
func bridge() {
	if index("bridge0") != 0 {
		return
	}
	makeBridge("bridge0")
	addAddr("bridge0", netip.PrefixFrom(gateway, 24))
	linkUp("bridge0")
	nat(1, netip.MustParsePrefix("10.99.0.0/24"), "eth0", 0, 0, netip.Addr{})
}

func run(args []string) int {
	o, _, err := parseRun(args)
	if err != nil {
		return fail(err)
	}
	dir, err := o.cgroup()
	if err != nil {
		return fail(err)
	}
	defer os.Remove(dir)
	r, w, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	c := exec.Command("/proc/self/exe", append([]string{"-init"}, args...)...)
	c.Stdin, c.Stdout, c.Stderr, c.ExtraFiles = os.Stdin, os.Stdout, os.Stderr, []*os.File{r}
	c.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNS | syscall.CLONE_NEWUTS | syscall.CLONE_NEWIPC |
		syscall.CLONE_NEWPID | syscall.CLONE_NEWNET | syscall.CLONE_NEWCGROUP}
	if err := c.Start(); err != nil {
		return fail(fmt.Errorf("start: %v", err))
	}
	r.Close()
	if err := o.place(c.Process.Pid, dir); err != nil {
		c.Process.Kill()
		c.Wait()
		return fail(err)
	}
	w.Write([]byte{'g'})
	w.Close()
	err = c.Wait()
	o.unpublish()
	put(dir+"/cgroup.kill", "1") // anything it left behind
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return 0
}

// place puts the jail's first process in its cgroup and its veth end in its namespace.
func (o runOpts) place(pid int, dir string) error {
	if err := put(dir+"/cgroup.procs", strconv.Itoa(pid)); err != nil {
		return fmt.Errorf("cgroup.procs: %v", err)
	}
	if !o.addr.IsValid() {
		return nil
	}
	bridge()
	steps := []func() error{
		func() error { return makeVeth(o.outside, o.inside) },
		func() error { return moveTo(o.inside, pid) },
		func() error { return enslave(o.outside, "bridge0") },
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return fmt.Errorf("network: %v", err)
		}
	}
	for _, p := range o.publish {
		h, j, ok := strings.Cut(p, ":")
		hp, err1 := strconv.Atoi(h)
		jp, err2 := strconv.Atoi(j)
		if !ok || err1 != nil || err2 != nil {
			return fmt.Errorf("--publish %q: want HOSTPORT:JAILPORT", p)
		}
		nat(3, netip.Prefix{}, "", uint16(hp), 0, netip.Addr{}) // a forward a killed run left behind
		if err := nat(2, netip.Prefix{}, "", uint16(hp), uint16(jp), o.addr.Addr()); err != nil {
			return fmt.Errorf("--publish %s: %v", p, err)
		}
	}
	return nil
}

func (o runOpts) unpublish() {
	for _, p := range o.publish {
		h, _, _ := strings.Cut(p, ":")
		if hp, err := strconv.Atoi(h); err == nil {
			nat(3, netip.Prefix{}, "", uint16(hp), 0, netip.Addr{})
		}
	}
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "jail:", err)
	return 1
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: jail run|list|exec|stop ...")
		os.Exit(2)
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "-init":
		if err := jailInit(args); err != nil {
			fmt.Fprintln(os.Stderr, "jail init:", err)
		}
		os.Exit(127)
	case "run":
		os.Exit(run(args))
	case "list":
		os.Exit(list())
	case "exec":
		os.Exit(execIn(args))
	case "stop":
		os.Exit(stop(args))
	}
	fmt.Fprintln(os.Stderr, "jail: unknown command", os.Args[1])
	os.Exit(2)
}
