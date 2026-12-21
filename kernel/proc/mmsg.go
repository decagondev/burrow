package proc

// mmsg.go - recvmmsg and sendmmsg (W52-S06, BUG-0249: pasta, which relays a
// rootless container's UDP, crashed on recvmmsg's ENOSYS): recvmsg or
// sendmsg once per struct mmsghdr, each message's length into its msg_len.
// An error after the first message ends the call with the count so far, as
// Linux does; MSG_WAITFORONE makes every receive after the first
// non-blocking. recvmmsg's timeout is not kept: pasta and musl's callers
// pass none or MSG_DONTWAIT. Never keeps a user pointer past the call.
// Docs: POSIX_COVERAGE.md.

import "encoding/binary"

const (
	mmsghdrBytes  = 64 // struct mmsghdr {struct msghdr; unsigned msg_len;}
	msgWaitforone = 0x10000
	uioMaxIov     = 1024 // UIO_MAXIOV, the most messages one call takes
)

func init() {
	ttable[299] = sysRecvmmsgFn
	ttable[307] = sysSendmmsgFn
}

func sysRecvmmsgFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.mmsg(a, sysRecvmsgFn))
}

func sysSendmmsgFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.mmsg(a, sysSendmsgFn))
}

// mmsg calls one (recvmsg or sendmsg) on each of a[2] mmsghdrs at a[1].
func (t *Thread) mmsg(a [6]uint64, one thandler) int64 {
	flags := a[3]
	count := int64(0)
	for i := uint64(0); i < min(a[2], uioMaxIov); i++ {
		va := a[1] + i*mmsghdrBytes
		n, _ := one(t, [6]uint64{a[0], va, flags &^ msgWaitforone})
		if n < 0 {
			if count == 0 {
				return n
			}
			break
		}
		var l [4]byte
		binary.LittleEndian.PutUint32(l[:], uint32(n))
		if err := t.p.mem.CopyOut(va+56, l[:]); err != nil {
			if count == 0 {
				return errno(err)
			}
			break
		}
		count++
		if flags&msgWaitforone != 0 {
			flags |= msgDontwait
		}
	}
	return count
}
