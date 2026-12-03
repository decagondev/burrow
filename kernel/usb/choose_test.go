package usb

// choose_test.go: Linux's choice of a configuration (W42-S01).

import "testing"

func cfgOf(value uint8, class, sub, proto uint8) Config {
	return Config{Value: value, Interfaces: []Interface{{Class: class, SubClass: sub, Protocol: proto}}}
}

func TestChooseConfiguration(t *testing.T) {
	rndis := cfgOf(1, ClassComm, subclassACM, 0xFF)
	ecm := cfgOf(2, ClassComm, subclassECM, 0)
	vendor := cfgOf(1, ClassVendor, 0xFF, 0)
	android := cfgOf(1, ClassWireless, 0x01, 0x03)
	for _, c := range []struct {
		name  string
		cfgs  []Config
		rndis bool
		want  int
	}{
		{"one", []Config{ecm}, false, 0},
		{"rndis then ecm", []Config{rndis, ecm}, false, 1},
		{"ecm then rndis", []Config{ecm, rndis}, false, 0},
		{"rndis preferred", []Config{rndis, ecm}, true, 0},
		{"rndis preferred, second", []Config{ecm, rndis}, true, 1},
		{"vendor then ecm", []Config{vendor, ecm}, false, 1},
		{"vendor then rndis", []Config{vendor, android}, false, 1},
		{"empty first", []Config{{Value: 1}, ecm}, false, 1},
		{"android rndis alone", []Config{android}, false, 0},
	} {
		SetPreferRNDIS(c.rndis)
		if got := Choose(c.cfgs); got != c.want {
			t.Errorf("%s: chose %d, want %d", c.name, got, c.want)
		}
	}
	SetPreferRNDIS(false)
}

func TestIsRNDIS(t *testing.T) {
	for _, ifc := range []Interface{
		{Class: 0xE0, SubClass: 1, Protocol: 3}, {Class: 2, SubClass: 2, Protocol: 0xFF}, {Class: 0xEF, SubClass: 4, Protocol: 1},
	} {
		if !IsRNDIS(ifc) {
			t.Errorf("%+v is RNDIS", ifc)
		}
	}
	if IsRNDIS(Interface{Class: 2, SubClass: 2, Protocol: 1}) { // a modem (ACM)
		t.Error("ACM taken for RNDIS")
	}
}
