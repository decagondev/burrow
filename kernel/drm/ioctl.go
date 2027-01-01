package drm

// ioctl.go - requests in, answers out: a request is known by its number,
// and its size may differ from ours as Linux allows (an older libdrm's
// struct is shorter: what it lacks is zero, and it gets back only its own
// length). Who may ask is checked here, once, for every request.

import (
	"syscall"
	"unsafe"

	"burrow/kernel/fs/devfs"
)

// Need is what a request wants of its caller.
type Need uint8

const (
	Render     Need = 1 << iota // also answered on a render node
	NeedAuth                    // the master, or a client it vouched for
	NeedMaster                  // the client that has the screens
	NeedKMS                     // a device with screens
)

// Call answers one request; its argument has been copied in and is copied
// out again after it.
type Call struct {
	need Need
	size int
	fn   func(c *Client, arg unsafe.Pointer, u devfs.Caller) error
}

// On makes f, which takes the request's struct, a Call.
func On[T any](need Need, f func(*Client, *T, devfs.Caller) error) Call {
	var t T
	return Call{need, int(unsafe.Sizeof(t)), func(c *Client, arg unsafe.Pointer, u devfs.Caller) error {
		return f(c, (*T)(arg), u)
	}}
}

// Commander is a Driver with requests of its own, by number from 0x40.
type Commander interface{ Commands() map[uint8]Call }

const (
	dirIn, dirOut = 1, 2 // _IOC_WRITE, _IOC_READ: as the program sees it
	typeDRM       = 'd'
	commandBase   = 0x40
	commandEnd    = 0xA0
	maxArgBytes   = 1 << 14
)

type none struct{}

var calls map[uint8]Call

func nr(code uint32) uint8 { return uint8(code) }

func init() {
	calls = map[uint8]Call{
		nr(ioVersion):      On(Render, (*Client).version),
		nr(ioGetUnique):    On(0, (*Client).unique),
		nr(ioGetMagic):     On(0, (*Client).getMagic),
		nr(ioGetClient):    On(0, (*Client).getClient),
		nr(ioSetVersion):   On(NeedMaster, (*Client).setVersion),
		nr(ioGetCap):       On(Render, (*Client).getCap),
		nr(ioSetClientCap): On(0, (*Client).setClientCap),
		nr(ioAuthMagic):    On(NeedMaster, (*Client).authMagic),
		nr(ioSetMaster):    On(0, (*Client).setMaster),
		nr(ioDropMaster):   On(0, (*Client).dropMasterCall),

		nr(ioGemClose):        On(Render, (*Client).gemClose),
		nr(ioGemFlink):        On(NeedAuth, (*Client).gemFlink),
		nr(ioGemOpen):         On(NeedAuth, (*Client).gemOpen),
		nr(ioPrimeHandleToFd): On(Render, (*Client).primeExport),
		nr(ioPrimeFdToHandle): On(Render, (*Client).primeImport),

		nr(ioSyncobjCreate):         On(Render, (*Client).syncobjCreate),
		nr(ioSyncobjDestroy):        On(Render, (*Client).syncobjDestroy),
		nr(ioSyncobjHandleToFd):     On(Render, (*Client).syncobjToFD),
		nr(ioSyncobjFdToHandle):     On(Render, (*Client).syncobjFromFD),
		nr(ioSyncobjWait):           On(Render, (*Client).syncobjWait),
		nr(ioSyncobjReset):          On(Render, (*Client).syncobjReset),
		nr(ioSyncobjSignal):         On(Render, (*Client).syncobjSignal),
		nr(ioSyncobjTimelineWait):   On(Render, (*Client).syncobjTimelineWait),
		nr(ioSyncobjQuery):          On(Render, (*Client).syncobjQuery),
		nr(ioSyncobjTransfer):       On(Render, (*Client).syncobjTransfer),
		nr(ioSyncobjTimelineSignal): On(Render, (*Client).syncobjTimelineSignal),
		nr(ioSyncobjEventfd):        On(Render, (*Client).syncobjEventfd),
	}
	for n, call := range kmsCalls() {
		call.need |= NeedKMS
		calls[n] = call
	}
}

// call is the one for request number n.
func (d *Device) call(n uint8) (Call, bool) {
	if n >= commandBase && n < commandEnd {
		if cm, ok := d.drv.(Commander); ok {
			call, ok := cm.Commands()[n]
			return call, ok
		}
		return Call{}, false
	}
	call, ok := calls[n]
	return call, ok
}

// may checks who asks (drm_ioctl_permit).
func (c *Client) may(need Need) error {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	switch {
	case need&NeedKMS != 0 && len(c.d.kms.outs) == 0:
		return syscall.EOPNOTSUPP
	case c.render && need&Render == 0:
		return syscall.EACCES
	case need&NeedAuth != 0 && !c.render && !c.auth:
		return syscall.EACCES
	case need&NeedMaster != 0 && c.d.master != c:
		return syscall.EACCES
	}
	return nil
}

// IoctlFor answers request req with its argument at arg.
func (c *Client) IoctlFor(req, arg uint64, u devfs.Caller) (int64, error) {
	if uint8(req>>8) != typeDRM {
		return 0, syscall.ENOTTY
	}
	call, ok := c.d.call(uint8(req))
	if !ok {
		return 0, syscall.EINVAL // as Linux says of a number its table lacks
	}
	if err := c.may(call.need); err != nil {
		return 0, err
	}
	dir, size := req>>30&3, int(req>>16&(maxArgBytes-1))
	buf := make([]uint64, max(call.size, 8)/8+1)
	b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), call.size)
	if dir&dirIn != 0 {
		if err := u.In(arg, b[:min(size, call.size)]); err != nil {
			return 0, err
		}
	}
	err := call.fn(c, unsafe.Pointer(&buf[0]), u)
	if dir&dirOut != 0 { // also after an error: what it says may be in there
		if e := u.Out(arg, b[:min(size, call.size)]); e != nil {
			return 0, e
		}
	}
	return 0, err
}
