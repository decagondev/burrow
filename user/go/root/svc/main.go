// svc - Burrow's service supervisor (W38-S06). `svc daemon` (as root,
// which the kernel starts at boot with kargs svc) reads /etc/svc/*.conf,
// starts each service in its own sandbox (launch.go) in the order their
// after lines give, restarts them by their restart lines and answers
// /run/svc.sock (ctl.go). `svc status [name]`, `svc start|stop|restart
// <name>` are its client; `svc -check [dir]` parses the files and prints
// the order; `svc -launch <name>` is the child it forks for a service.
// Never runs a service's program with more than its file allows.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06), docs/06-guides/SANDBOXING.md.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// confDir and ctlPath (ctl.go) are SVC_DIR and SVC_SOCK when set: host tests.
var confDir = envOr("SVC_DIR", "/etc/svc")

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}
	switch args[0] {
	case "daemon":
		os.Exit(daemon())
	case "-launch":
		if len(args) != 2 {
			usage()
		}
		os.Exit(launchOne(args[1]))
	case "-check":
		dir := confDir
		if len(args) > 1 {
			dir = args[1]
		}
		os.Exit(check(dir))
	case "status", "start", "stop", "restart":
		os.Exit(client(args))
	}
	usage()
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: svc daemon | status [name] | start|stop|restart <name> | -check [dir]")
	os.Exit(2)
}

func daemon() int {
	if os.Getuid() != 0 {
		fmt.Fprintln(os.Stderr, "svc: daemon runs as root")
		return 1
	}
	confs, err := LoadConfs(confDir)
	order, bad := Order(confs)
	if err = errors.Join(err, bad); err != nil { // the others start all the same (BUG-0310)
		complain(err)
	}
	self, err := os.Executable()
	if err != nil {
		self = "/bin/svc"
	}
	s := NewSup(confs, order, self)
	fmt.Fprintf(os.Stderr, "svc: starting %s\n", strings.Join(order, " "))
	s.StartAll()
	if err := s.Serve(); err != nil {
		fmt.Fprintf(os.Stderr, "svc: %s: %v\n", ctlPath, err)
		return 1
	}
	return 0
}

func launchOne(name string) int {
	b, err := os.ReadFile(filepath.Join(confDir, name+".conf"))
	if err == nil {
		var c *Conf
		if c, err = ParseConf(name, string(b)); err == nil {
			err = launch(c) // returns only on failure
		}
	}
	fmt.Fprintf(os.Stderr, "svc: %s: %v\n", name, err)
	return launchFailed
}

func check(dir string) int {
	confs, err := LoadConfs(dir)
	order, bad := Order(confs)
	fmt.Println(strings.Join(order, " "))
	if err = errors.Join(err, bad); err != nil {
		complain(err)
		return 1
	}
	return 0
}

// complain prints each of err's lines.
func complain(err error) {
	for _, l := range strings.Split(err.Error(), "\n") {
		fmt.Fprintf(os.Stderr, "svc: %s\n", l)
	}
}
