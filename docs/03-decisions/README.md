# Architecture Decision Records

An ADR records one significant decision: context, options, choice, consequences. ADRs are **never edited after acceptance** except to change Status to `Superseded by ADR-xxxx`. Copy `ADR-0000-template.md` to add one.

| ADR | Title | Status |
|---|---|---|
| [0001](ADR-0001-language-layering.md) | Assembly, then C, then Go | Accepted |
| [0002](ADR-0002-own-bios-bootloader.md) | Own BIOS bootloader first, UEFI later | Accepted |
| [0003](ADR-0003-go-runtime-hosting.md) | Host the stock Go runtime on a Linux-syscall shim | Accepted (spike W6-S01 confirms) |
| [0004](ADR-0004-syscall-gate.md) | One SYSCALL gate, caller classified by RIP range | Proposed |
| [0005](ADR-0005-irq-as-wakeups.md) | Interrupts become goroutine wake-ups | Accepted |
| [0006](ADR-0006-linux-abi-userland.md) | Linux x86-64 syscall ABI + musl for user space | Accepted |
| [0007](ADR-0007-test-strategy.md) | Serial markers + QEMU debug-exit as the test interface | Accepted |
| [0008](ADR-0008-disk-manifest.md) | Raw disk + manifest, filesystem later | Accepted |
| [0009](ADR-0009-gvisor-tcpip.md) | gVisor's TCP/IP stack in the kernel, vendored | Accepted |
| [0010](ADR-0010-ext2.md) | ext2 as Burrow's Unix file system | Accepted |
| [0011](ADR-0011-smp.md) | Per-CPU state through GS, and how the other CPUs start | Accepted |
| [0012](ADR-0012-vdso-dispatcher.md) | A vDSO, and the dispatcher answers what never blocks | Accepted |
| [0013](ADR-0013-uefi-loader.md) | A UEFI loader of our own beside the BIOS chain | Accepted |
| [0014](ADR-0014-modern-devices.md) | The I/O APIC and MSI beside virtual wire; one USB stack for HID and storage | Accepted |
| [0015](ADR-0015-audit.md) | Audit in the Go kernel: records, rules, an append-only hash-chained store; only shipping is a program | Accepted |
| [0016](ADR-0016-sandboxing.md) | Sandboxing as Linux's ABI (capabilities, seccomp, Landlock), pledge and unveil as front ends; a supervisor program | Accepted |
| [0017](ADR-0017-jails.md) | Jails as one object with Linux's namespaces and cgroup v2 as its views; the cpu controller in the nucleus; a gVisor stack per network namespace | Accepted |
| [0018](ADR-0018-emulators.md) | Games and emulators as SDL2 ports on Linux's device interfaces (one Burrow SDL video driver, pads through evdev and uinput, Mesa's llvmpipe, recompilers kept to W^X, the devices' video and input groups); the user's own ROMs on a disk of their own | Accepted |
| [0019](ADR-0019-containers.md) | Real podman over Burrow's own OCI runtime (`burrow-oci`), Linux's container interfaces in the kernel (overlayfs, xattrs, propagation, nftables, user namespaces, tun); a container named in audit by its hostname | Accepted |
| [0020](ADR-0020-quick-answers.md) | The nucleus answers what Go has already decided: first touches of memory from ranges Go shares, futex calls that wait for nothing | Accepted |
| [0021](ADR-0021-ext4.md) | ext3 and ext4 as additions to ext2's package, with Linux's journal format | Accepted |
| [0022](ADR-0022-sound-mixing.md) | The kernel mixes the programs' sound: a stream for each open of `/dev/dsp` | Accepted |
| [0023](ADR-0023-drm.md) | Linux's DRM interface (`/dev/dri`), one core and small drivers | Accepted |
