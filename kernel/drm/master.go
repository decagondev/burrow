package drm

// master.go - whose the screens are. One client is the master: the first to
// open the card, or one that asks when nobody is. Only it sets what is
// shown. It may vouch for another client, which hands it a number (magic),
// so that one may name shared buffers on the card's node. When the master
// that set a screen goes, the text console has it back.

import (
	"syscall"

	"burrow/kernel/fs/devfs"
)

const capSysAdmin = 21

func (c *Client) getMagic(q *Auth, _ devfs.Caller) error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if c.magic == 0 {
		d.magic++
		c.magic = d.magic
		d.magics[c.magic] = c
	}
	q.Magic = c.magic
	return nil
}

func (c *Client) authMagic(q *Auth, _ devfs.Caller) error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	other := d.magics[q.Magic]
	if q.Magic == 0 || other == nil {
		return syscall.EINVAL
	}
	other.auth = true
	delete(d.magics, q.Magic) // once
	return nil
}

func (c *Client) setMaster(_ *none, u devfs.Caller) error {
	d := c.d
	capable := u.Capable(capSysAdmin)
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case !c.wasMaster && !capable: // one that was may come back to its screens
		return syscall.EACCES
	case d.master == c:
		return nil
	case d.master != nil:
		return syscall.EBUSY
	}
	d.master, c.wasMaster, c.auth = c, true, true
	return nil
}

func (c *Client) dropMasterCall(_ *none, u devfs.Caller) error {
	c.d.mu.Lock()
	is := c.d.master == c
	allowed := c.wasMaster || u.Capable(capSysAdmin)
	c.d.mu.Unlock()
	switch {
	case !allowed:
		return syscall.EACCES
	case !is:
		return syscall.EINVAL
	}
	c.d.dropMaster(c)
	return nil
}

// dropMaster takes the screens from c, if it has them; the console gets
// back the ones c set. Until it has, nobody else can be master.
func (d *Device) dropMaster(c *Client) {
	d.mu.Lock()
	if d.master != c || d.leaving {
		d.mu.Unlock()
		return
	}
	had := d.shown == c
	d.leaving, d.shown = true, nil
	d.mu.Unlock()
	if had {
		d.kms.giveBack(func() { d.hold(false) })
	}
	d.mu.Lock()
	d.master, d.leaving = nil, false
	d.mu.Unlock()
}

// takeScreen is called before c shows something; false when the screens
// are no longer c's (its picture comes late).
func (d *Device) takeScreen(c *Client) bool {
	d.mu.Lock()
	if d.master != c || d.leaving {
		d.mu.Unlock()
		return false
	}
	had := d.shown
	d.shown = c
	d.mu.Unlock()
	if had == nil {
		d.hold(true)
	}
	return true
}
