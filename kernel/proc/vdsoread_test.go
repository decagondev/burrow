package proc_test

// vdsoread_test.go - W48-S02: the vDSO's code is RAM, so the kernel reads it
// for ptrace and /proc/<pid>/mem as Linux does (gdb loads the vDSO's symbols
// from it once /proc/<pid>/auxv names it); [vvar] and writes stay refused.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S02).

import (
	"testing"
	"testing/fstest"

	"burrow/kernel/klog"
	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

func TestVdsoReadableByKernel(t *testing.T) {
	nu := proctest.New()
	data, _ := nu.PageAlloc()
	code, _ := nu.PageAlloc()
	copy(nu.Frame(code), "\x7fELF")
	proctest.VdsoFrames = proc.Vdso{DataPA: data, CodePA: []uint64{code}}
	defer func() { proctest.VdsoFrames = proc.Vdso{} }()
	r := &rig{t: t, nu: nu, console: &syncBuf{}, log: &syncBuf{}}
	r.sys = proc.NewSystem(nu, fstest.MapFS{"bin/prog": {Data: program(), Mode: 0o755}}, r.console, klog.New(r.log, klog.Info))
	go r.sys.Serve()
	p := r.spawn()
	m := p.Mem()
	b := make([]byte, 4)
	if err := m.CopyIn(m.Layout.VdsoBase(), b); err != nil || string(b) != "\x7fELF" {
		t.Errorf("reading [vdso] = %q, %v; want its ELF header", b, err)
	}
	if err := m.CopyOut(m.Layout.VdsoBase(), b); err == nil {
		t.Error("writing [vdso] succeeded")
	}
	if err := m.CopyIn(m.Layout.StackTop, b); err == nil {
		t.Error("reading [vvar] succeeded")
	}
}
