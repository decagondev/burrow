package procfs

// net.go - /proc/sys/net (W41-S06): the network sysctls netavark, pasta
// and `nft` tests touch: net/ipv4/ip_forward, ip_unprivileged_port_start,
// and conf/<interface>/ files under ipv4 and ipv6. Their values belong to
// a network namespace, which procfs cannot tell from a name, so the tree
// here is only names (and each file's default); kernel/proc opens every
// one of them through the caller's namespace (proc/sysctlnet.go). Any
// interface name resolves under conf/, as the caller's namespace decides
// whether it exists. Never takes a write itself.
// Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S06).

import (
	"io/fs"
	gomaps "maps"
	"regexp"
	"slices"

	"burrow/kernel/fsattr"
)

const inoNet = inoSys + 100 // sys/net/ and below

// ifName is a name an interface may have (dev_valid_name, at most IFNAMSIZ-1).
var ifName = regexp.MustCompile(`^[A-Za-z0-9_.@:+-]{1,15}$`)

// netFiles are the files directly under net/ipv4 and their defaults.
// W41-S09: ip_local_port_range, Linux's default, which pasta reads
var netFiles = map[string]string{"ip_forward": "0", "ip_unprivileged_port_start": "1024", "ip_local_port_range": "32768\t60999"}

// confFiles are each family's conf/<interface>/ files and their defaults.
var confFiles = map[string]map[string]string{
	"ipv4": {"forwarding": "0", "route_localnet": "0", "rp_filter": "0", "arp_notify": "0", "accept_local": "0"},
	"ipv6": {"forwarding": "0", "autoconf": "1", "accept_dad": "1", "disable_ipv6": "0", "accept_ra": "1"},
}

// NetSysctl is the default of the file at rest (below sys/net/, as
// "ipv4/ip_forward" or "ipv6/conf/eth0/forwarding"), and its interface
// ("" for none); ok is false when it is not one of the files.
func NetSysctl(rest []string) (def, iface string, ok bool) {
	switch {
	case len(rest) == 2 && rest[0] == "ipv4":
		def, ok = netFiles[rest[1]]
	case len(rest) == 4 && rest[1] == "conf" && ifName.MatchString(rest[2]):
		if files, fam := confFiles[rest[0]]; fam {
			def, ok = files[rest[3]]
			iface = rest[2]
		}
	}
	return def, iface, ok
}

// netNode is sys/net/ or below.
func (f *FS) netNode(rest []string) (node, error) {
	dir := func(name string, ino int, names []string) node {
		return f.dir(name, fsattr.Attr{Ino: uint64(inoNet + ino)}, func() []string { return names })
	}
	switch {
	case len(rest) == 0:
		return dir("net", 0, []string{"ipv4", "ipv6"}), nil
	case confFiles[rest[0]] == nil:
	case len(rest) == 1 && rest[0] == "ipv4":
		return dir("ipv4", 1, append(slices.Sorted(gomaps.Keys(netFiles)), "conf")), nil
	case len(rest) == 1:
		return dir(rest[0], 2, []string{"conf"}), nil
	case rest[1] != "conf":
	case len(rest) == 2:
		return dir("conf", 3, []string{"all", "default"}), nil
	case !ifName.MatchString(rest[2]):
	case len(rest) == 3:
		return dir(rest[2], 4, slices.Sorted(gomaps.Keys(confFiles[rest[0]]))), nil
	}
	if def, _, ok := NetSysctl(rest); ok {
		return f.file(rest[len(rest)-1], dropCachesMode, fsattr.Attr{Ino: inoNet + 5},
			func() []byte { return []byte(def + "\n") }), nil
	}
	return node{}, fs.ErrNotExist
}
