package proc

// tun.go - /dev/net/tun (W41-S09): an open of it is a file bound to the
// opener's network namespace; TUNSETIFF makes a tun or tap device there
// (netstack/tun.go) with CAP_NET_ADMIN in the namespace's owner, as Linux
// asks, and the file then reads what the device's stack sends and writes
// what it receives. pasta, rootless podman's network, opens it in the
// container's namespaces. Only IFF_TUN, IFF_TAP, IFF_NO_PI and
// IFF_ONE_QUEUE; no persistent or multi-queue devices, no vnet header.
// Never keeps a device past its file. Docs: WAVE-41-oci-podman.md (S09).

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"syscall"

	"burrow/kernel/netstack"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

const (
	tunPath = "dev/net/tun"

	iffTun      = 0x0001
	iffTap      = 0x0002
	iffNoPI     = 0x1000
	iffOneQueue = 0x2000
	iffVnetHdr  = 0x4000
	iffMulti    = 0x0100

	tunSetIff      = 0x400454ca
	tunSetPersist  = 0x400454cb
	tunSetOwner    = 0x400454cc
	tunSetGroup    = 0x400454ce
	tunGetFeatures = 0x800454cf
	tunSetOffload  = 0x400454d0
	tunGetIff      = 0x800454d2

	ifreqBytes   = 40
	tunPIBytes   = 4
	tunFeatures  = iffTun | iffTap | iffNoPI | iffOneQueue
	tunMaxFrames = 65535
)

// tunFile is one open of /dev/net/tun.
type tunFile struct {
	ns    *netNS
	cred  Cred
	mu    sync.Mutex
	dev   *netstack.Tap
	flags uint16
}

// openTun is the file an open of /dev/net/tun gives, in the namespace net.
func (p *Process) openTun(net *netNS) *tunFile {
	return &tunFile{ns: net, cred: p.Cred()}
}

func (f *tunFile) device() *netstack.Tap {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dev
}

// Ioctl serves the tun requests.
func (f *tunFile) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	switch req {
	case tunGetFeatures:
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], tunFeatures)
		return 0, out(arg, b[:])
	case tunSetIff:
		return f.setIff(arg, in, out)
	case tunGetIff:
		f.mu.Lock()
		dev, flags := f.dev, f.flags
		f.mu.Unlock()
		if dev == nil {
			return 0, syscall.EBADFD
		}
		var r [ifreqBytes]byte
		copy(r[:ifNameBytes-1], dev.Name)
		binary.LittleEndian.PutUint16(r[ifNameBytes:], flags)
		return 0, out(arg, r[:])
	case tunSetPersist, tunSetOffload:
		if arg != 0 { // no persistent devices, no offloads
			return 0, syscall.EINVAL
		}
		return 0, nil
	case tunSetOwner, tunSetGroup: // only persistent devices care
		return 0, nil
	}
	return 0, syscall.ENOTTY
}

// setIff makes the device ifreq names (a "%d" in the name is the lowest
// free number) with ifreq's flags, and writes the name back.
func (f *tunFile) setIff(arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	var r [ifreqBytes]byte
	if err := in(arg, r[:]); err != nil {
		return 0, err
	}
	flags := binary.LittleEndian.Uint16(r[ifNameBytes:])
	kind := flags & (iffTun | iffTap)
	switch {
	case kind != iffTun && kind != iffTap, flags&^tunFeatures != 0:
		return 0, syscall.EINVAL // IFF_VNET_HDR, IFF_MULTI_QUEUE and the rest
	case f.device() != nil:
		return 0, syscall.EINVAL // one device per file
	case !f.cred.nsCapable(f.ns.owner, capNetAdmin):
		return 0, syscall.EPERM
	}
	st := f.ns.stack()
	if st == nil {
		return 0, syscall.ENODEV
	}
	name := cstr(r[:ifNameBytes])
	if name == "" {
		name = map[uint16]string{iffTun: "tun%d", iffTap: "tap%d"}[kind]
	}
	if strings.Contains(name, "%d") {
		for i := 0; ; i++ {
			if n := strings.Replace(name, "%d", fmt.Sprint(i), 1); !nicExists(st, n) {
				name = n
				break
			}
		}
	}
	if len(name) >= ifNameBytes {
		return 0, syscall.EINVAL
	}
	if nicExists(st, name) {
		return 0, syscall.EBUSY // no persistent devices to attach to
	}
	dev, err := netstack.NewTap(st, name, kind == iffTap)
	if err != nil {
		return 0, syscall.EINVAL
	}
	f.mu.Lock()
	f.dev, f.flags = dev, flags
	f.mu.Unlock()
	clear(r[:ifNameBytes])
	copy(r[:ifNameBytes-1], name)
	return 0, out(arg, r[:])
}

// nicExists says whether st has a NIC called name.
func nicExists(st *stack.Stack, name string) bool {
	_, found := nicNamed(st, name, 0)
	return found
}

// Read is the next frame the device's stack sent, cut to b as Linux does,
// with the packet information header unless IFF_NO_PI.
func (f *tunFile) Read(b []byte) (int, error) { return f.ReadCancel(b, nil) }

func (f *tunFile) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	dev := f.device()
	if dev == nil {
		return 0, syscall.EBADFD
	}
	for {
		if frame := dev.Next(); frame != nil {
			return f.withInfo(b, frame), nil
		}
		ready, gone, ch := dev.Ready()
		switch {
		case gone:
			return 0, syscall.EIO
		case ready:
			continue
		}
		select {
		case <-ch:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

// withInfo copies frame into b after the packet information header (flags
// 0, the protocol in network order) when the file has one.
func (f *tunFile) withInfo(b, frame []byte) int {
	f.mu.Lock()
	pi := f.flags&iffNoPI == 0
	f.mu.Unlock()
	if !pi {
		return copy(b, frame)
	}
	var h [tunPIBytes]byte
	binary.BigEndian.PutUint16(h[2:], uint16(f.protoOf(frame)))
	n := copy(b, h[:])
	return n + copy(b[n:], frame)
}

// protoOf is the ethertype of a frame: a tap's from its header, a tun's
// from the IP version.
func (f *tunFile) protoOf(frame []byte) tcpip.NetworkProtocolNumber {
	dev := f.device()
	switch {
	case dev.TAP && len(frame) >= 14:
		return tcpip.NetworkProtocolNumber(binary.BigEndian.Uint16(frame[12:]))
	case !dev.TAP && len(frame) > 0 && frame[0]>>4 == 6:
		return 0x86DD
	}
	return 0x0800
}

// Write gives the device's stack one frame (all of b), after the packet
// information header unless IFF_NO_PI.
func (f *tunFile) Write(b []byte) (int, error) {
	dev := f.device()
	if dev == nil {
		return 0, syscall.EBADFD
	}
	f.mu.Lock()
	pi := f.flags&iffNoPI == 0
	f.mu.Unlock()
	frame, proto := b, tcpip.NetworkProtocolNumber(0)
	if pi {
		if len(b) < tunPIBytes {
			return 0, syscall.EINVAL
		}
		frame, proto = b[tunPIBytes:], tcpip.NetworkProtocolNumber(binary.BigEndian.Uint16(b[2:]))
	}
	if len(frame) > tunMaxFrames || !dev.Deliver(frame, proto) {
		return 0, syscall.EINVAL
	}
	return len(b), nil
}

// Poll: readable with a frame waiting, always writable; an error before
// TUNSETIFF and after the device ends.
func (f *tunFile) Poll() (int16, <-chan struct{}) {
	dev := f.device()
	if dev == nil {
		return pollErr, nil
	}
	ready, gone, ch := dev.Ready()
	switch {
	case gone:
		return pollErr | pollHup, ch
	case ready:
		return pollIn | pollOut, ch
	}
	return pollOut, ch
}

// Close ends the device with its file.
func (f *tunFile) Close() error {
	if dev := f.device(); dev != nil {
		dev.Close()
	}
	return nil
}

func (f *tunFile) Stat() (fs.FileInfo, error) { return tunInfo{}, nil }

type tunInfo struct{ ttyInfo }

func (tunInfo) Name() string      { return "tun" }
func (tunInfo) Mode() fs.FileMode { return fs.ModeDevice | fs.ModeCharDevice | 0o666 }
