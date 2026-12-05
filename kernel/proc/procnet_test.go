package proc

// procnet_test.go - W44-S04: /proc/net/if_inet6's lines as Linux writes
// them, scope by address, sorted by interface and address.

import "testing"

func TestIfInet6(t *testing.T) {
	lo := []byte{15: 1}
	link := []byte{0: 0xFE, 1: 0x80, 15: 0x42}
	global := []byte{0: 0x20, 1: 0x01, 2: 0x0D, 3: 0xB8, 15: 7}
	got := ifInet6([]inet6Addr{
		{ip: global, index: 2, prefix: 64, name: "eth0"},
		{ip: link, index: 2, prefix: 64, name: "eth0"},
		{ip: lo, index: 1, prefix: 128, name: "lo"},
	})
	want := "00000000000000000000000000000001 01 80 10 80       lo\n" +
		"20010db8000000000000000000000007 02 40 00 80     eth0\n" +
		"fe800000000000000000000000000042 02 40 20 80     eth0\n"
	if got != want {
		t.Errorf("if_inet6 =\n%s\nwant\n%s", got, want)
	}
	if s := ipv6Scope([]byte{0: 0xFE, 1: 0xC0, 15: 1}); s != 0x40 {
		t.Errorf("fec0::1's scope = %#x, want site 0x40", s)
	}
}
