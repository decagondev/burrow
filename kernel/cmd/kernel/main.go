//go:build burrow

// Command kernel is the Go half of Burrow. It is built as an ordinary static
// linux/amd64 executable:
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags burrow \
//	    -ldflags='-T <text-addr> -s' -o build/kernel.elf ./cmd/kernel
//
// The nucleus (C) starts it exactly like Linux would start a process: it
// builds argc/argv/envp/auxv on a stack and jumps to the ELF entry point.
// Every system call the Go runtime makes lands in the nucleus syscall shim
// (see ADR-0003, docs/02-architecture/GO_RUNTIME_HOSTING.md).
//
// Boot: banner over COM1, the runtime self-tests (selftest), every
// registered driver (package driver; drivers register in init()), then the
// console on the keyboard and COM1 until `poweroff`.
package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"burrow/kernel/arch/amd64"
	"burrow/kernel/audit"
	"burrow/kernel/bootinfo"
	"burrow/kernel/console"
	"burrow/kernel/driver"
	_ "burrow/kernel/drivers/ac97" // drivers register themselves in init()
	_ "burrow/kernel/drivers/ahci"
	_ "burrow/kernel/drivers/ata"
	_ "burrow/kernel/drivers/bga"
	_ "burrow/kernel/drivers/e1000"
	_ "burrow/kernel/drivers/hda"
	_ "burrow/kernel/drivers/i915"
	_ "burrow/kernel/drivers/nvme"
	_ "burrow/kernel/drivers/pci"
	_ "burrow/kernel/drivers/ps2"
	_ "burrow/kernel/drivers/r8169"
	_ "burrow/kernel/drivers/rtc"
	"burrow/kernel/drivers/uart"
	_ "burrow/kernel/drivers/virtioblk"
	_ "burrow/kernel/drivers/virtiogpu"
	_ "burrow/kernel/drivers/virtioinput"
	_ "burrow/kernel/drivers/virtionet"
	_ "burrow/kernel/drivers/xhci"
	"burrow/kernel/drm"
	"burrow/kernel/hal"
	"burrow/kernel/klog"
	"burrow/kernel/netstack"
	"burrow/kernel/pagecache"
	"burrow/kernel/proc"
	"burrow/kernel/selftest"
	"burrow/kernel/tty"
	"burrow/kernel/v4l2"
	"burrow/kernel/vfs"
	"burrow/kernel/vt"
)

// serialQueueBytes is how much console output may wait for COM1 (W34-S04,
// PIT-141): a screenful of Neovim's frame and more, and at most a few
// seconds of the line, all a crash could cut off.
const serialQueueBytes = 16 << 10

// kernel is the state console commands and later subsystems share.
type kernel struct {
	boot    time.Time
	serial  *uart.Queue // COM1, written by a goroutine of its own (W34-S04)
	log     *klog.Logger
	bootLog *klog.BootLog // W51-S03: /var/log/boot.log; nil with kargs bootlog=off
	modules []bootinfo.Module
	fs      *vfs.VFS
	procs   *proc.System
	tty     *tty.TTY  // the terminal user programs read and write
	input   chan byte // keyboard and serial bytes
	env     []string  // added to every program's environment (a Qt disk's qt.env)
	con     *console.Console
	net     *netstack.Stack  // TCP/IP (W17-S02); nil if it did not start
	cards   *netCards        // the cards joined to it (W42-S02)
	lines   *driver.Lines    // the PCI drivers' interrupt lines (`irqs`, W27-S01)
	cache   *pagecache.Cache // file pages of every ext2 and FAT volume (W33-S01)
	audit   *audit.Log       // the security record, /dev/audit (W37-S02)
	// auditStore writes it to the ext2 root (W37-S04), nil without one
	auditStore *audit.Store
}

func main() {
	k := &kernel{boot: time.Now()}
	com1 := uart.New(amd64.Ports{}, uart.COM1)
	com1.Init()
	serial := uart.NewQueue(com1, serialQueueBytes) // flushed before every stop
	k.serial = serial
	ring := klog.NewRing(512) // BUG-0077: the last lines, for dmesg and a boot with no /bin/login
	bootLogLines = ring.Lines
	bootLog, bootSink := newBootLog() // W51-S03: every line, for /var/log/boot.log
	k.bootLog = bootLog
	log := klog.New(io.MultiWriter(serial, ring, bootSink), klog.Info)
	k.log = log
	log.Infof("hello from Go %s", "(Burrow kernel)")
	testFaults()
	seedRandom(log.With("random")) // W37-S01: reseeded every minute after this
	mods, firmwareFB, err := bootModules(log.With("boot"))
	if err != nil {
		log.Errorf("boot data: %v", err)
		serial.Flush()
		amd64.DebugExit(0x11)
	}
	k.modules = mods
	conSerial := &consoleSerial{log: log, serial: serial, rest: io.MultiWriter(ring, bootSink)}
	out := &consoleOut{ws: []io.Writer{conSerial}} // BUG-0221: see serialtee.go
	dev := k.mountFiles(out)

	done := make(chan int)
	go func() { done <- 42 }()
	fmt.Fprintf(serial, "BURROW:GO:OK goroutine says %d\n", <-done)

	err = selftest.Run(serial, selftest.Kernel())
	if err == nil {
		err = selftest.RunChecks(serial, irqCheck())
	}
	if err != nil {
		log.Infof("selftest FAILED: %v", err)
		serial.Flush()
		amd64.DebugExit(0x11)
	}
	fmt.Fprintln(serial, "BURROW:GO:SELFTEST:OK")

	input := make(chan byte, 256)
	driver.Register(uart.NewInput(com1, "serial", uart.COM1IRQ))
	hooks := registerInput(dev, k.boot)
	hooks.inputs.log = log.With("input")
	keys := &vtKeys{vt: vt.New(), evdev: hooks.scancodes} // the console's modes (W14-S08)
	lines := driver.NewLines(func(line int) hal.IRQLine { return amd64.NewIRQ(line) }, log.With("driver"))
	k.lines = lines
	usbNetKargs()
	driver.StartAll(&driver.Env{
		Ports:       amd64.Ports{},
		Ports16:     amd64.Ports{},
		Ports32:     amd64.Ports{},
		IRQ:         func(line int) hal.IRQLine { return amd64.NewIRQ(line) },
		Lines:       lines,
		AllocMSI:    amd64.AllocMSI,
		Log:         log,
		Input:       input,
		Dev:         dev,
		Scancodes:   keys.Feed,
		Mouse:       hooks.mouse,
		Tablet:      hooks.tablet,
		Pad:         hooks.inputs.pad,
		MapMMIO:     amd64.MapMMIO,
		MapMMIOWC:   amd64.MapMMIOWC,
		DMAPage:     dmaPage,
		DMAPage32:   dmaPage32,
		SetClock:    amd64.SetRealtime,
		Off:         func(name string) bool { return hasKarg("off=" + name) },
		FlushCache:  amd64.FlushFrames,
		Framebuffer: firmwareFB,
	})
	for _, l := range strings.Split(strings.TrimSpace(lines.String()), "\n") {
		if l != "" {
			log.With("driver").Infof("%s", l) // who serves each shared line (W22-S01)
		}
	}
	k.startNetwork(log)
	checkBootDisk(log.With("block"))
	diskTest(log.With("disktest"))
	diskBench(log.With("diskbench"))
	k.cache = newPageCache(log.With("cache"))
	go k.watchMemory()                  // W33-S04: the cache gives way to the Go heap
	k.mountData(log)                    // each disk logs as its file system: [fat] or [ext2]
	k.startBootLog(log.With("bootlog")) // W51-S03: on the root once it is mounted

	rows, cols := 25, 80
	withFB := false
	var onScreen *screenOut
	if screen := startScreen(); screen != nil {
		so := &screenOut{con: screen}
		onScreen = so
		onAlt := screen.OnAltScreen
		conSerial.alt.Store(&onAlt) // BUG-0221: full-screen redraws never wait for COM1
		so.answerTo(&keys.term)     // ESC [ 5 n and 6 n answered (W34-S04)
		so.serveScroll()            // W51-S01: Shift+PageUp and PageDown
		scroll := so.scrollView
		keys.view.Store(&scroll)
		out.Add(so) // the console on serial and on screen
		cols, rows = screen.Size()
		keys.vt.Graphics = so.holdGraphics
		if err := registerFB0(dev, so); err != nil {
			log.Warnf("/dev/fb0: %v", err)
		} else {
			withFB = true
		}
	}
	makeCards(dev, onScreen, log.With("drm")) // W61-S03: /dev/dri
	k.mountSys(withFB, log.With("sysfs"))     // W32-S01: fb0 on the platform bus, for Xorg's fbdevhw
	watchDisks(dev, log.With("block"))        // W42-S06: /sys/block, /dev's disks, /proc/partitions
	k.writeHWReport(log.With("hw"), out)      // W27-S05: /var/log/hw.txt, and the screen with kargs hwreport
	k.procs = proc.NewSystem(reclaimNucleus{cache: k.cache}, k.fs, out, log.With("proc"))
	k.procs.SetPageCache(k.cache)                // /proc/meminfo, drop_caches
	k.procs.SetPower(k.power)                    // W28-S04: reboot(2) and PID 1's signals
	k.procs.SetAudit(k.audit)                    // W37-S02: calls the rules ask for, recorded
	k.procs.SetClock(amd64.SetRealtime)          // W37-S05: root's clock_settime, settimeofday (ntpd)
	k.procs.SetRandomize(!hasKarg("norandmaps")) // W38-S05: ASLR for programs
	k.procs.SetWX(wxMode(log.With("proc")))      // W38-S05: kargs wx=
	hooks.inputs.setNotify(k.procs.DeviceNode)   // W40-S03: /dev/input's devices that come and go
	k.audit.Emit(audit.TypeAudit, nil, audit.Fields{"op": "start", "rules": 0})
	k.startAuditStore(out) // W37-S04: /var/log/audit/audit.log, chained
	k.loadAuditRules()     // W37-S06: /etc/audit/audit.rules
	k.loadKeymap()         // W56-S02: /etc/vconsole.conf
	k.loadHostname()       // BUG-0313: /etc/hostname
	k.mountProc(log.With("procfs"))
	v4l2.NewMemory = func(n int64) (v4l2.Memory, error) { return k.procs.NewDeviceBuffer(n), nil } // W60-S07
	drm.NewMemory = func(n int64) (drm.Memory, error) { return k.procs.NewDeviceBuffer(n), nil }   // W61-S03
	k.tty, k.input = tty.New(out, rows, cols), input
	k.procs.SetTerminal(k.tty)
	k.procs.SetVT(keys.vt)
	if k.net != nil {
		k.procs.SetNetwork(k.net.Stack) // AF_INET sockets (W17-S03)
		k.procs.SetCards(k.net)         // W42-S02: rtnetlink hears the cards come and go
	}
	keys.term.Store(k.tty)
	dump := func() { k.procs.Dump(out) } // SysRq (W20-S01): every process and thread, for a hang
	keys.sysrq.Store(&dump)
	go k.procs.Serve() // the one dispatcher for every user syscall (W9)
	go k.syncEvery()   // R-11: ext2's metadata written out every few seconds
	con := console.New(out, input)
	k.con = con
	addCommands(con, k)
	if hasKarg("svc") { // W38-S06: the service supervisor, before login (svcboot.go)
		go superviseSvc(k, log.With("svc"))
	}
	if loginAtBoot() { // W19-S06: someone logs in first; after they log out, the console
		if loginMissing(k) { // BUG-0077: no root, so say why on the screen
			writeBootTrouble(k, out)
		} else {
			log.With("console").Infof("login: /bin/login on the console")
			runWithTerm(k, []string{"/bin/login"}, out, "linux") // W34-S04
		}
	}
	log.With("console").Infof("ready: type on the keyboard or the serial line (help lists commands)")
	con.Run()
}
