package netstack

import (
	"testing"
)

// BUG-0314: the root's net.conf sets the cards it names, unless it only
// repeats the initrd's.
func TestBUG0314RootConfigs(t *testing.T) {
	const initrd = "# QEMU's\naddress 10.0.2.15/24\ngateway 10.0.2.2\ndns 10.0.2.3\n"
	for _, c := range []struct {
		name, root string
		cards      int
		fails      bool
	}{
		{"absent or empty", "", 0, false},
		{"only comments", "# address 192.168.1.20/24\n", 0, false},
		{"the initrd's settings with other comments", "address 10.0.2.15/24 # as made\ngateway 10.0.2.2\ndns 10.0.2.3\n", 0, false},
		{"another address", "address 192.168.1.20/24\ngateway 192.168.1.1\n", 1, false},
		{"the initrd's and another card", initrd + "eth1 dhcp\n", 2, false},
		{"a wrong line", "adress 1.2.3.4/24\n", 0, true},
	} {
		cs, err := RootConfigs([]byte(c.root), []byte(initrd))
		if len(cs) != c.cards || (err != nil) != c.fails {
			t.Errorf("%s: %d cards (%v), %v; want %d, failing %v", c.name, len(cs), cs, err, c.cards, c.fails)
		}
	}
	cs, _ := RootConfigs([]byte("address 192.168.1.20/24\ndns 9.9.9.9\n"), []byte(initrd))
	if c := cs["eth0"]; c.Addr.String() != "192.168.1.20/24" || len(c.DNS) != 1 || c.Gateway.IsValid() {
		t.Errorf("eth0 = %+v", c)
	}
}
