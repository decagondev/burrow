package i915

// ids.go - which chips are Gen9, and what Intel calls them. The numbers and
// names are Mesa's (include/pci_ids/iris_pci_ids.h), so a program's renderer
// string and `hw` say the same.

// Family is a generation's design; the same commands, other workarounds.
type Family int

const (
	skylake Family = iota
	kabyLake
	coffeeLake // and Whiskey Lake and Comet Lake
)

func (f Family) String() string { return [...]string{"Skylake", "Kaby Lake", "Coffee Lake"}[f] }

// Vendor is Intel's PCI number.
const Vendor = 0x8086

// Model is one PCI device number.
type Model struct {
	Family Family
	Name   string
}

// Models are the chips this driver knows, by PCI device number.
var Models = map[uint16]Model{
	0x1902: {skylake, "Intel HD Graphics 510"},
	0x1906: {skylake, "Intel HD Graphics 510"},
	0x190a: {skylake, "Intel HD Graphics"},
	0x190b: {skylake, "Intel HD Graphics 510"},
	0x190e: {skylake, "Intel HD Graphics"},
	0x1912: {skylake, "Intel HD Graphics 530"},
	0x1913: {skylake, "Intel HD Graphics"},
	0x1915: {skylake, "Intel HD Graphics"},
	0x1916: {skylake, "Intel HD Graphics 520"},
	0x1917: {skylake, "Intel HD Graphics"},
	0x191a: {skylake, "Intel HD Graphics"},
	0x191b: {skylake, "Intel HD Graphics 530"},
	0x191d: {skylake, "Intel HD Graphics P530"},
	0x191e: {skylake, "Intel HD Graphics 515"},
	0x1921: {skylake, "Intel HD Graphics 520"},
	0x1923: {skylake, "Intel HD Graphics 535"},
	0x1926: {skylake, "Intel Iris Graphics 540"},
	0x1927: {skylake, "Intel Iris Graphics 550"},
	0x192a: {skylake, "Intel HD Graphics"},
	0x192b: {skylake, "Intel Iris Graphics 555"},
	0x192d: {skylake, "Intel Iris Graphics P555"},
	0x1932: {skylake, "Intel Iris Pro Graphics 580"},
	0x193a: {skylake, "Intel Iris Pro Graphics P580"},
	0x193b: {skylake, "Intel Iris Pro Graphics 580"},
	0x193d: {skylake, "Intel Iris Pro Graphics P580"},
	0x5902: {kabyLake, "Intel HD Graphics 610"},
	0x5906: {kabyLake, "Intel HD Graphics 610"},
	0x590a: {kabyLake, "Intel HD Graphics"},
	0x5908: {kabyLake, "Intel HD Graphics"},
	0x590b: {kabyLake, "Intel HD Graphics 610"},
	0x590e: {kabyLake, "Intel HD Graphics"},
	0x5913: {kabyLake, "Intel HD Graphics"},
	0x5915: {kabyLake, "Intel HD Graphics"},
	0x5917: {kabyLake, "Intel UHD Graphics 620"},
	0x5912: {kabyLake, "Intel HD Graphics 630"},
	0x5916: {kabyLake, "Intel HD Graphics 620"},
	0x591a: {kabyLake, "Intel HD Graphics P630"},
	0x591b: {kabyLake, "Intel HD Graphics 630"},
	0x591d: {kabyLake, "Intel HD Graphics P630"},
	0x591e: {kabyLake, "Intel HD Graphics 615"},
	0x5921: {kabyLake, "Intel HD Graphics 620"},
	0x5923: {kabyLake, "Intel HD Graphics 635"},
	0x5926: {kabyLake, "Intel Iris Plus Graphics 640"},
	0x5927: {kabyLake, "Intel Iris Plus Graphics 650"},
	0x593b: {kabyLake, "Intel HD Graphics"},
	0x591c: {kabyLake, "Intel UHD Graphics 615"},
	0x87c0: {kabyLake, "Intel UHD Graphics 617"},
	0x87ca: {coffeeLake, "Intel UHD Graphics"},
	0x3e90: {coffeeLake, "Intel UHD Graphics 610"},
	0x3e93: {coffeeLake, "Intel UHD Graphics 610"},
	0x3e99: {coffeeLake, "Intel UHD Graphics 610"},
	0x3e9c: {coffeeLake, "Intel UHD Graphics 610"},
	0x3e91: {coffeeLake, "Intel UHD Graphics 630"},
	0x3e92: {coffeeLake, "Intel UHD Graphics 630"},
	0x3e96: {coffeeLake, "Intel UHD Graphics P630"},
	0x3e98: {coffeeLake, "Intel UHD Graphics 630"},
	0x3e9a: {coffeeLake, "Intel UHD Graphics P630"},
	0x3e9b: {coffeeLake, "Intel UHD Graphics 630"},
	0x3e94: {coffeeLake, "Intel UHD Graphics P630"},
	0x3ea9: {coffeeLake, "Intel UHD Graphics 620"},
	0x3ea5: {coffeeLake, "Intel Iris Plus Graphics 655"},
	0x3ea6: {coffeeLake, "Intel Iris Plus Graphics 645"},
	0x3ea7: {coffeeLake, "Intel HD Graphics"},
	0x3ea8: {coffeeLake, "Intel Iris Plus Graphics 655"},
	0x3ea1: {coffeeLake, "Intel UHD Graphics 610"},
	0x3ea4: {coffeeLake, "Intel UHD Graphics"},
	0x3ea0: {coffeeLake, "Intel UHD Graphics 620"},
	0x3ea3: {coffeeLake, "Intel UHD Graphics"},
	0x3ea2: {coffeeLake, "Intel UHD Graphics"},
	0x9b21: {coffeeLake, "Intel UHD Graphics"},
	0x9ba0: {coffeeLake, "Intel UHD Graphics"},
	0x9ba2: {coffeeLake, "Intel UHD Graphics"},
	0x9ba4: {coffeeLake, "Intel UHD Graphics"},
	0x9ba5: {coffeeLake, "Intel UHD Graphics 610"},
	0x9ba8: {coffeeLake, "Intel UHD Graphics 610"},
	0x9baa: {coffeeLake, "Intel UHD Graphics"},
	0x9bab: {coffeeLake, "Intel UHD Graphics"},
	0x9bac: {coffeeLake, "Intel UHD Graphics"},
	0x9b41: {coffeeLake, "Intel UHD Graphics"},
	0x9bc0: {coffeeLake, "Intel UHD Graphics"},
	0x9bc2: {coffeeLake, "Intel UHD Graphics"},
	0x9bc4: {coffeeLake, "Intel UHD Graphics"},
	0x9bc5: {coffeeLake, "Intel UHD Graphics 630"},
	0x9bc6: {coffeeLake, "Intel UHD Graphics P630"},
	0x9bc8: {coffeeLake, "Intel UHD Graphics 630"},
	0x9bca: {coffeeLake, "Intel UHD Graphics"},
	0x9bcb: {coffeeLake, "Intel UHD Graphics"},
	0x9bcc: {coffeeLake, "Intel UHD Graphics"},
	0x9be6: {coffeeLake, "Intel UHD Graphics P630"},
	0x9bf6: {coffeeLake, "Intel UHD Graphics P630"},
}
