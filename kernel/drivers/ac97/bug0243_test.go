// bug0243_test.go - BUG-0243: with more than about 3.5 GiB of RAM the
// nucleus handed the AC'97 a DMA page above 4 GiB, which its 32-bit
// registers cannot hold, and the driver gave up ("DMA page ... out of
// reach"), so a big boot had no /dev/dsp. The driver takes its pages from
// driver.Env.DMAPage32 (below 4 GiB) when the kernel offers it.
package ac97

import (
	"testing"

	"burrow/kernel/driver"
)

func TestBug0243PagesBelow4GiB(t *testing.T) {
	high := func() (uint64, []byte, error) { return 0x13abde000, make([]byte, 4096), nil }
	ports := func(f *fake) Ports { return Ports{IO8: f, IO16: f, IO32: f, NAM: fakeNAM, NABM: fakeNABM} }
	if _, err := New(ports(newFake()), high); err == nil {
		t.Fatal("New took a DMA page above 4 GiB")
	}
	f := newFake()
	env := &driver.Env{DMAPage: high, DMAPage32: f.page}
	if _, err := New(ports(f), pages(env)); err != nil {
		t.Fatalf("with DMAPage32 offered: %v", err)
	}
	g := newFake()
	if _, err := New(ports(g), pages(&driver.Env{DMAPage: g.page})); err != nil {
		t.Fatalf("without DMAPage32, a low DMAPage: %v", err)
	}
}
