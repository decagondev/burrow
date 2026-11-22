package uart

import (
	"bytes"
	"fmt"
	"testing"

	"burrow/kernel/haltest"
)

func readyPorts() *haltest.FakePorts {
	p := haltest.NewFakePorts()
	p.OnRead[COM1+regLSR] = func() uint8 { return lsrTHREmpty } // always ready
	return p
}

func TestInitProgramsBaudAndFormat(t *testing.T) {
	p := readyPorts()
	New(p, COM1).Init()
	w := func(port uint16, v uint8) haltest.Write { return haltest.Write{Port: port, Value: v} }
	want := []haltest.Write{
		w(COM1+regSCR, scratchProbe),
		w(COM1+regIER, 0x00), w(COM1+regLCR, 0x80), w(COM1+regData, 0x01),
		w(COM1+regIER, 0x00), w(COM1+regLCR, 0x03), w(COM1+regFCR, 0xC7),
		w(COM1+regMCR, 0x03),
	}
	if fmt.Sprint(p.Writes) != fmt.Sprint(want) {
		t.Fatalf("init sequence\n got %v\nwant %v", p.Writes, want)
	}
}

func TestWriteTranslatesNewline(t *testing.T) {
	p := readyPorts()
	u := New(p, COM1)
	fmt.Fprintf(u, "hi\n")
	if got := p.BytesWrittenTo(COM1 + regData); !bytes.Equal(got, []byte("hi\r\n")) {
		t.Fatalf("got %q", got)
	}
}

func TestWaitsForTransmitterEmpty(t *testing.T) {
	p := haltest.NewFakePorts()
	busy := 3
	p.OnRead[COM1+regLSR] = func() uint8 {
		if busy > 0 {
			busy--
			return 0
		}
		return lsrTHREmpty
	}
	_ = New(p, COM1).WriteByte('x')
	if busy != 0 {
		t.Fatal("driver wrote before the transmitter reported empty")
	}
}

// BUG-0071: most PCs have no COM1. A port nothing answers on reads 0xFF (or
// not what was written); Init must notice and every write return at once,
// and a transmitter that never empties must not hold the kernel's log.
func TestBug0071MissingUARTNeverBlocks(t *testing.T) {
	p := haltest.NewFakePorts()
	p.OnRead[COM1+regSCR] = func() uint8 { return 0xFF }
	p.OnRead[COM1+regLSR] = func() uint8 { return 0 } // would spin forever
	u := New(p, COM1)
	u.Init()
	if u.Present() {
		t.Fatal("a UART that does not keep its scratch byte counts as present")
	}
	fmt.Fprintf(u, "hello\n")
	if got := p.BytesWrittenTo(COM1 + regData); len(got) != 0 {
		t.Fatalf("wrote %q to a missing UART", got)
	}
	if b, ok := u.TryRead(); ok {
		t.Fatalf("read %#x from a missing UART", b)
	}
}

func TestBug0071StuckTransmitterGivesUp(t *testing.T) {
	p := haltest.NewFakePorts()
	u := New(p, COM1)
	u.Init() // FakePorts keeps the scratch byte; LSR reads 0 below
	if !u.Present() {
		t.Fatal("a UART that keeps its scratch byte counts as missing")
	}
	reads := 0
	p.OnRead[COM1+regLSR] = func() uint8 { reads++; return 0 }
	_ = u.WriteByte('x')
	_ = u.WriteByte('y')
	if u.Present() || reads != spinLimit+1 {
		t.Fatalf("present %v after %d LSR reads", u.Present(), reads)
	}
}
