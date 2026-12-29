package block

// flushrefused.go - disks that take no flush command (W57-S06): a USB stick
// that refuses it, a virtio disk that offers none. Most of them keep no
// cache; one that does loses what it was told to keep, and no journal helps.
// The kernel names them when it mounts a volume with a journal. Never sends
// a flush itself. Docs: ADR-0021.

// FlushRefused says whether the disk under d is known to take no flush; a
// stick is known once it has been asked.
func FlushRefused(d Device) bool {
	for d != nil {
		if r, ok := d.(interface{ FlushRefused() bool }); ok {
			return r.FlushRefused()
		}
		switch u := d.(type) {
		case interface{ Under() Device }: // a partition
			d = u.Under()
		case interface{ Unwrap() Device }: // a counted disk
			d = u.Unwrap()
		default:
			return false
		}
	}
	return false
}
