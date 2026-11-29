package main

// conf.go - a service's /etc/svc/<name>.conf (W38-S06): one setting per
// line, "key value...", # comments. Keys: exec (the program and its
// arguments, required), user, group, caps (names without CAP_, or none),
// no_new_privs yes|no, seccomp (a profile in Docker's format), landlock
// <path> <rights> (r read, w write and truncate, x execute, c make and
// remove; repeatable), rlimit <name> <soft> [hard] (nofile, nproc, as,
// core, fsize, stack, data, memlock), restart always|on-failure|never,
// after <name>... (started once those are up), env KEY=VALUE (repeatable),
// landlock_tcp none|bind <port>|connect <port> (TCP handled, only those
// ports allowed; repeatable), needs <path> (the service is absent, not
// started, without it; its program always counts).
// Never applies anything: launch.go does, in the order its comment gives.
// Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S06).

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Rule is one landlock line: a path and its rights.
type Rule struct {
	Path   string
	Rights string
}

// Limit is one rlimit line.
type Limit struct {
	Resource   int
	Soft, Hard uint64
}

// Conf is a parsed service file.
type Conf struct {
	Name       string
	Exec       []string
	User       string
	Group      string
	Caps       []int // nil: root keeps every capability, another user none
	CapsSet    bool  // a caps line was given (caps none: an empty set)
	NoNewPrivs bool
	Seccomp    string
	Landlock   []Rule
	Limits     []Limit
	Restart    string
	After      []string
	Env        []string
	TCPSet     bool     // a landlock_tcp line: TCP bind and connect are handled
	TCPBind    []uint16 // ports it may bind
	TCPConnect []uint16 // ports it may connect to
	Needs      []string
	Jail       []string // W39-S07: jail run's flags; the service runs in a jail of its own
}

var rlimits = map[string]int{"cpu": 0, "fsize": 1, "data": 2, "stack": 3, "core": 4, "nproc": 6, "nofile": 7, "memlock": 8, "as": 9}

// ParseConf reads a service file's text.
func ParseConf(name, text string) (*Conf, error) {
	c := &Conf{Name: name, Restart: "on-failure"}
	sc := bufio.NewScanner(strings.NewReader(text))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if err := c.set(f[0], f[1:]); err != nil {
			return nil, fmt.Errorf("%s.conf:%d: %v", name, n, err)
		}
	}
	if len(c.Exec) == 0 {
		return nil, fmt.Errorf("%s.conf: no exec line", name)
	}
	if c.Seccomp != "" {
		c.NoNewPrivs = true // seccomp(2) wants it from a process without CAP_SYS_ADMIN
	}
	return c, nil
}

func (c *Conf) set(key string, v []string) error {
	one := func() (string, error) {
		if len(v) != 1 {
			return "", fmt.Errorf("%s wants one value", key)
		}
		return v[0], nil
	}
	var err error
	switch key {
	case "exec":
		if len(v) == 0 || !filepath.IsAbs(v[0]) {
			return fmt.Errorf("exec wants an absolute program")
		}
		c.Exec = v
	case "user":
		c.User, err = one()
	case "group":
		c.Group, err = one()
	case "caps":
		c.CapsSet, c.Caps, err = true, nil, nil
		for _, w := range v {
			if w == "none" {
				continue
			}
			nr, ok := capNumber(w)
			if !ok {
				return fmt.Errorf("unknown capability %q", w)
			}
			c.Caps = append(c.Caps, nr)
		}
		sort.Ints(c.Caps)
	case "no_new_privs":
		var s string
		if s, err = one(); err == nil {
			c.NoNewPrivs, err = yes(s)
		}
	case "seccomp":
		c.Seccomp, err = one()
	case "landlock":
		if len(v) != 2 || !filepath.IsAbs(v[0]) || strings.Trim(v[1], "rwxc") != "" {
			return fmt.Errorf("landlock wants <absolute path> <rights of rwxc>")
		}
		c.Landlock = append(c.Landlock, Rule{v[0], v[1]})
	case "rlimit":
		return c.limit(v)
	case "restart":
		if c.Restart, err = one(); err == nil && c.Restart != "always" && c.Restart != "on-failure" && c.Restart != "never" {
			err = fmt.Errorf("restart is always, on-failure or never")
		}
	case "after":
		c.After = append(c.After, v...)
	case "landlock_tcp":
		return c.tcp(v)
	case "needs":
		var s string
		if s, err = one(); err == nil && !filepath.IsAbs(s) {
			err = fmt.Errorf("needs wants an absolute path")
		}
		c.Needs = append(c.Needs, s)
	case "jail": // W39-S07: e.g. jail --root /jails/web --net 10.99.0.2/24 --mem 64M --publish 8090:80
		if len(v) == 0 {
			return fmt.Errorf("jail wants jail run's flags (--root at least)")
		}
		c.Jail = v
	case "env":
		if len(v) != 1 || !strings.Contains(v[0], "=") {
			return fmt.Errorf("env wants KEY=VALUE")
		}
		c.Env = append(c.Env, v[0])
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	return err
}

func (c *Conf) tcp(v []string) error {
	c.TCPSet = true
	if len(v) == 1 && v[0] == "none" {
		return nil
	}
	if len(v) != 2 || v[0] != "bind" && v[0] != "connect" {
		return fmt.Errorf("landlock_tcp wants none, bind <port> or connect <port>")
	}
	port, err := strconv.ParseUint(v[1], 10, 16)
	if err != nil {
		return fmt.Errorf("landlock_tcp: port %q", v[1])
	}
	if v[0] == "bind" {
		c.TCPBind = append(c.TCPBind, uint16(port))
	} else {
		c.TCPConnect = append(c.TCPConnect, uint16(port))
	}
	return nil
}

// Missing is the first of the service's program and needs paths that does
// not exist, or "".
func (c *Conf) Missing() string {
	for _, p := range append([]string{c.Exec[0]}, c.Needs...) {
		if _, err := os.Stat(p); err != nil {
			return p
		}
	}
	return ""
}

func (c *Conf) limit(v []string) error {
	if len(v) < 2 || len(v) > 3 {
		return fmt.Errorf("rlimit wants <name> <soft> [hard]")
	}
	r, ok := rlimits[v[0]]
	if !ok {
		return fmt.Errorf("unknown rlimit %q", v[0])
	}
	soft, err := limitValue(v[1])
	if err != nil {
		return err
	}
	hard := soft
	if len(v) == 3 {
		if hard, err = limitValue(v[2]); err != nil {
			return err
		}
	}
	if soft > hard {
		return fmt.Errorf("rlimit %s: soft above hard", v[0])
	}
	c.Limits = append(c.Limits, Limit{r, soft, hard})
	return nil
}

func limitValue(s string) (uint64, error) {
	if s == "unlimited" {
		return ^uint64(0), nil
	}
	return strconv.ParseUint(s, 10, 64)
}

func yes(s string) (bool, error) {
	switch s {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	}
	return false, fmt.Errorf("want yes or no, not %q", s)
}

// LoadConfs reads every <dir>/<name>.conf.
func LoadConfs(dir string) (map[string]*Conf, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.conf"))
	if err != nil {
		return nil, err
	}
	confs := map[string]*Conf{}
	for _, p := range names {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(filepath.Base(p), ".conf")
		c, err := ParseConf(name, string(b))
		if err != nil {
			return nil, err
		}
		confs[name] = c
	}
	return confs, nil
}

// Order is the services' start order: each after the ones it names (an
// unknown name or a cycle is an error).
func Order(confs map[string]*Conf) ([]string, error) {
	var out []string
	state := map[string]int{} // 1 visiting, 2 done
	var visit func(n string) error
	visit = func(n string) error {
		c, ok := confs[n]
		switch {
		case !ok:
			return fmt.Errorf("after names %q, which has no .conf", n)
		case state[n] == 1:
			return fmt.Errorf("a cycle of after lines through %q", n)
		case state[n] == 2:
			return nil
		}
		state[n] = 1
		for _, a := range c.After {
			if err := visit(a); err != nil {
				return err
			}
		}
		state[n] = 2
		out = append(out, n)
		return nil
	}
	names := make([]string, 0, len(confs))
	for n := range confs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := visit(n); err != nil {
			return nil, err
		}
	}
	return out, nil
}
