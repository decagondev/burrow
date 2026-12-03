package netstack

// config.go - /etc/net.conf (W17-S02): each card's addresses. Since
// W42-S02 a line may name its card; lines that do not are eth0's, as
// before. Never applies anything: cmd/kernel/net.go does.

import (
	"bufio"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
)

// Config is one card's addresses, read from /etc/net.conf: one setting a
// line,
//
//	address 10.0.2.15/24   (eth0's address and its subnet)
//	gateway 10.0.2.2       (where everything else goes)
//	dns     10.0.2.3       (for /etc/resolv.conf's readers; may repeat)
//	metric  50             (the card's routes' metric, W42-S02: lower
//	                        first; 100 for a wired card, 200 on USB)
//	eth0 dhcp              (ask a DHCP server first, W23-S05; the lines
//	                        above, if any, are what to use without one)
//	eth1 address 10.0.3.15/24   (W42-S02: any setting for another card)
//	eth1 dhcp
//
// with # starting a comment.
type Config struct {
	Addr    netip.Prefix
	Gateway netip.Addr
	DNS     []netip.Addr
	DHCP    bool
	Metric  int // 0: the card's kind decides (routes.go)
}

// ParseConfig reads a net.conf: eth0's settings.
func ParseConfig(r io.Reader) (Config, error) {
	cs, err := ParseConfigs(r)
	if err != nil {
		return Config{}, err
	}
	c := cs["eth0"]
	return c, check(c)
}

// ParseConfigs reads a net.conf: every card it names.
func ParseConfigs(r io.Reader) (map[string]Config, error) {
	cs := map[string]Config{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		name := "eth0"
		if len(f) == 3 && !isSetting(f[0]) || len(f) == 2 && !isSetting(f[0]) {
			name, f = f[0], f[1:]
		}
		c := cs[name]
		var err error
		switch {
		case len(f) == 1 && f[0] == "dhcp":
			c.DHCP = true
		case len(f) == 1:
			err = fmt.Errorf("%s %q: only dhcp", name, f[0])
		case len(f) != 2:
			err = fmt.Errorf("want a setting and one value")
		default:
			err = set(&c, f[0], f[1])
		}
		if err != nil {
			return nil, fmt.Errorf("net.conf:%d: %v", n, err)
		}
		cs[name] = c
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for name, c := range cs {
		if err := check(c); err != nil {
			return nil, fmt.Errorf("%v (%s)", err, name)
		}
	}
	return cs, nil
}

func isSetting(s string) bool {
	switch s {
	case "address", "gateway", "dns", "metric":
		return true
	}
	return false
}

func set(c *Config, key, val string) error {
	var err error
	switch key {
	case "address":
		c.Addr, err = netip.ParsePrefix(val)
	case "gateway":
		c.Gateway, err = netip.ParseAddr(val)
	case "dns":
		var a netip.Addr
		if a, err = netip.ParseAddr(val); err == nil {
			c.DNS = append(c.DNS, a)
		}
	case "metric":
		if c.Metric, err = strconv.Atoi(val); err == nil && c.Metric <= 0 {
			err = fmt.Errorf("metric %d: want 1 or more", c.Metric)
		}
	default:
		err = fmt.Errorf("unknown setting %q", key)
	}
	return err
}

// check: an IPv4 address with its gateway in its subnet, unless a DHCP
// lease will say.
func check(c Config) error {
	if c.DHCP && !c.Addr.IsValid() {
		return nil
	}
	if !c.Addr.IsValid() || !c.Addr.Addr().Is4() {
		return fmt.Errorf("net.conf: no IPv4 address")
	}
	if c.Gateway.IsValid() && !c.Addr.Contains(c.Gateway) {
		return fmt.Errorf("net.conf: gateway %v is not in %v", c.Gateway, c.Addr)
	}
	return nil
}
