// iso.go is what a class driver sees of an isochronous endpoint (W60-S06):
// packets on the bus's own time, one each interval, that are never sent
// again when they are lost. They are queued in groups, so that a driver is
// called a few hundred times a second and not eight thousand. The host
// controller calls Got and Done from its interrupt's goroutine: they may
// queue and copy, never wait, and never close the pipe or talk to the
// device. Docs: ADR-0014, docs/04-plan/waves/WAVE-60-chat-and-calls.md.
package usb

import "time"

// IsoPlan is how a pipe is to be run.
type IsoPlan struct {
	Packets int // in a group
	Groups  int // that may be queued at once
	// Got is given each packet of an IN endpoint; nil is one that was lost.
	Got func(packet []byte)
	// Done: a group of an OUT endpoint has left (or was lost).
	Done func()
}

// IsoPipe is an open isochronous endpoint.
type IsoPipe interface {
	// PacketBytes is the most one packet carries.
	PacketBytes() int
	// Interval is the time from one packet to the next.
	Interval() time.Duration
	// Send queues a group on an OUT endpoint: data cut into packets of
	// sizes bytes. It takes a copy, and says no when every group is queued.
	Send(data []byte, sizes []int) bool
	// Queued is the groups sent that have not left yet.
	Queued() int
	// Listen starts an IN endpoint.
	Listen()
	// Close ends it. Got is not called any more once it returns.
	Close()
}

// IsoDevice is a Device whose controller driver has isochronous transfers.
// Choose the interface's alternate setting (SetInterface) after OpenIso,
// as Linux does: the controller keeps the time on the bus free first.
type IsoDevice interface {
	Device
	OpenIso(ep Endpoint, plan IsoPlan) (IsoPipe, error)
	// IsoInterval is the time from one of ep's packets to the next.
	IsoInterval(ep Endpoint) time.Duration
}
