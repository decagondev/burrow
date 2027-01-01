package i915

// ids7.go - which chips are Haswell's, as ids.go has Gen9's: the numbers and
// names are Mesa's (include/pci_ids/crocus_pci_ids.h). GT is how much of the
// design there is, which nothing else says.

func init() {
	for id, m := range haswells {
		Models[id] = m
	}
}

var haswells = map[uint16]Model{
	0x0402: {haswell, "Intel HD Graphics", 1},
	0x0406: {haswell, "Intel HD Graphics", 1},
	0x040a: {haswell, "Intel HD Graphics", 1},
	0x040b: {haswell, "Intel HD Graphics", 1},
	0x040e: {haswell, "Intel HD Graphics", 1},
	0x0412: {haswell, "Intel HD Graphics 4600", 2},
	0x0416: {haswell, "Intel HD Graphics 4600", 2},
	0x041a: {haswell, "Intel HD Graphics P4600/P4700", 2},
	0x041b: {haswell, "Intel HD Graphics", 2},
	0x041e: {haswell, "Intel HD Graphics 4400", 2},
	0x0422: {haswell, "Intel HD Graphics", 3},
	0x0426: {haswell, "Intel HD Graphics", 3},
	0x042a: {haswell, "Intel HD Graphics", 3},
	0x042b: {haswell, "Intel HD Graphics", 3},
	0x042e: {haswell, "Intel HD Graphics", 3},
	0x0a02: {haswell, "Intel HD Graphics", 1},
	0x0a06: {haswell, "Intel HD Graphics", 1},
	0x0a0a: {haswell, "Intel HD Graphics", 1},
	0x0a0b: {haswell, "Intel HD Graphics", 1},
	0x0a0e: {haswell, "Intel HD Graphics", 1},
	0x0a12: {haswell, "Intel HD Graphics", 2},
	0x0a16: {haswell, "Intel HD Graphics 4400", 2},
	0x0a1a: {haswell, "Intel HD Graphics", 2},
	0x0a1b: {haswell, "Intel HD Graphics", 2},
	0x0a1e: {haswell, "Intel HD Graphics 4200", 2},
	0x0a22: {haswell, "Intel HD Graphics", 3},
	0x0a26: {haswell, "Intel HD Graphics 5000", 3},
	0x0a2a: {haswell, "Intel HD Graphics", 3},
	0x0a2b: {haswell, "Intel HD Graphics", 3},
	0x0a2e: {haswell, "Intel Iris Graphics 5100", 3},
	0x0c02: {haswell, "Intel HD Graphics", 1},
	0x0c06: {haswell, "Intel HD Graphics", 1},
	0x0c0a: {haswell, "Intel HD Graphics", 1},
	0x0c0b: {haswell, "Intel HD Graphics", 1},
	0x0c0e: {haswell, "Intel HD Graphics", 1},
	0x0c12: {haswell, "Intel HD Graphics", 2},
	0x0c16: {haswell, "Intel HD Graphics", 2},
	0x0c1a: {haswell, "Intel HD Graphics", 2},
	0x0c1b: {haswell, "Intel HD Graphics", 2},
	0x0c1e: {haswell, "Intel HD Graphics", 2},
	0x0c22: {haswell, "Intel HD Graphics", 3},
	0x0c26: {haswell, "Intel HD Graphics", 3},
	0x0c2a: {haswell, "Intel HD Graphics", 3},
	0x0c2b: {haswell, "Intel HD Graphics", 3},
	0x0c2e: {haswell, "Intel HD Graphics", 3},
	0x0d02: {haswell, "Intel HD Graphics", 1},
	0x0d06: {haswell, "Intel HD Graphics", 1},
	0x0d0a: {haswell, "Intel HD Graphics", 1},
	0x0d0b: {haswell, "Intel HD Graphics", 1},
	0x0d0e: {haswell, "Intel HD Graphics", 1},
	0x0d12: {haswell, "Intel HD Graphics 4600", 2},
	0x0d16: {haswell, "Intel HD Graphics", 2},
	0x0d1a: {haswell, "Intel HD Graphics", 2},
	0x0d1b: {haswell, "Intel HD Graphics", 2},
	0x0d1e: {haswell, "Intel HD Graphics", 2},
	0x0d22: {haswell, "Intel Iris Pro Graphics 5200", 3},
	0x0d26: {haswell, "Intel Iris Pro Graphics P5200", 3},
	0x0d2a: {haswell, "Intel HD Graphics", 3},
	0x0d2b: {haswell, "Intel HD Graphics", 3},
	0x0d2e: {haswell, "Intel HD Graphics", 3},
}
