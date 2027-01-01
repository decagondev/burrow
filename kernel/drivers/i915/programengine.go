package i915

// programengine.go - a program's context on the engine: made with its first
// work, and what becomes of it when it breaks.

import "syscall"

// engine is p's context for slot, made with the first work. p.mu is held.
func (p *program) engine(e *Engine, slot int) (*Context, error) {
	if len(p.slots) == 1 && slot == execRender {
		slot = 0 // the legacy name, in a context that names no engines
	}
	if p.closed {
		return nil, syscall.ENOENT
	}
	if slot >= len(p.slots) || !p.slots[slot] {
		return nil, syscall.EINVAL
	}
	if p.hw == nil {
		p.hw = make([]*Context, len(p.slots))
	}
	p.judge()
	if p.guilty > 0 && !p.recoverable || p.guilty > maxGuilty || p.g.dead.Load() {
		return nil, syscall.EIO
	}
	if p.hw[slot] == nil {
		c, err := e.NewContext(p.room.Load().space)
		if err != nil {
			return nil, syscall.ENOMEM
		}
		p.hw[slot] = c
	}
	return p.hw[slot], nil
}

// judge counts p's contexts that broke and lets go of them. p.mu is held.
func (p *program) judge() {
	for i, c := range p.hw {
		if c != nil && c.Broken() {
			p.guilty++
			p.hw[i] = nil
			go c.Close()
		}
	}
}
