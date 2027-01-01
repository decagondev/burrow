# =============================================================================
# Burrow - top-level Makefile
#
#   make            build disk image (build/disk.img)
#   make run        boot it in QEMU (serial on your terminal, Ctrl-A X quits)
#   make debug      boot paused, waiting for gdb on :1234 (see docs/06-guides)
#   make test       unit tests (host) + smoke + go-smoke + ktest + regression (QEMU)
#   make go-smoke   boot build/go.img (nucleus + Go kernel), check the Go markers
#   make run-go     boot the Go image interactively
#   make test-unit  host-only tests: C (gcc) + Go (go test)
#   make smoke      boot headless, assert serial markers, check exit code
#   make ktest      boot one image per tests/ktest suite, run in-kernel tests
#   make regress    boot deliberately broken images, assert they fail loudly
#   make census     Go runtime syscalls on the host (strace) vs the pinned set
#   make sizes      show how full stage1/stage2/loader are
#   make docs-check parse every Mermaid diagram (needs node + npm)
#   make clean
# =============================================================================

BUILD    := build
# E32.F01: OUT is where the smokes write (their logs, scratch and test disks,
# recordings, the host's halves); $(BUILD) for make test, a job's own folder
# under tests/parallel.py, which the scripts see as SMOKE_OUT (smoke.sh then
# attaches every disk outside it snapshot=on). docs/05-testing/PARALLEL_SUITE.md
OUT      ?= $(BUILD)
ifneq ($(OUT),$(BUILD))
export SMOKE_OUT := $(OUT)
$(shell mkdir -p $(OUT))
endif
# /tmp names for the host's halves, one set per job
TMP_TAG  := $(if $(filter-out $(BUILD),$(OUT)),-$(subst /,-,$(OUT)))
NASM     ?= nasm
# On x86-64 Linux the system gcc works. Elsewhere use a cross compiler:
#   make CC_TARGET=x86_64-elf-gcc LD_TARGET=x86_64-elf-ld
CC_TARGET ?= gcc
LD_TARGET ?= ld
OBJCOPY   ?= objcopy
HOSTCC    ?= gcc
GO        ?= go
QEMU      ?= qemu-system-x86_64

# Flags for code that runs on the bare machine.
#  -ffreestanding        no hosted libc assumptions
#  -mno-red-zone         interrupts would clobber the 128-byte red zone
#  -mgeneral-regs-only   SSE is NOT enabled yet (CR4.OSFXSR=0) -> no xmm use
#  -fno-pic -static      we are linked at a fixed address
LOADER_CFLAGS := -std=c11 -O2 -g -Wall -Wextra -Werror \
	-ffreestanding -fno-stack-protector -fno-pic -fno-pie \
	-mno-red-zone -mgeneral-regs-only -mcmodel=small \
	-fno-asynchronous-unwind-tables -fno-builtin \
	-Iinclude -Icommon -Iloader
LOADER_LDFLAGS := -nostdlib -static -no-pie -T loader/linker.ld -z max-page-size=0x1000

# common/ holds freestanding code shared by the loader and the nucleus. Each
# side compiles it with its own flags (the nucleus needs -mcmodel=kernel).
COMMON_C   := $(wildcard common/*.c)
COMMON_H   := $(wildcard common/*.h include/burrow/*.h)

LOADER_C   := $(wildcard loader/*.c)
LOADER_OBJ := $(patsubst loader/%.c,$(BUILD)/loader/%.o,$(LOADER_C)) \
	$(patsubst common/%.c,$(BUILD)/loader/common_%.o,$(COMMON_C)) $(BUILD)/loader/entry.o

# The nucleus runs in the top 2 GiB (-mcmodel=kernel).
NUCLEUS_CFLAGS := $(filter-out -mcmodel=small -Iloader,$(LOADER_CFLAGS)) \
	-mcmodel=kernel -Inucleus
NUCLEUS_LDFLAGS := -nostdlib -static -no-pie -T nucleus/linker.ld -z max-page-size=0x1000
NUCLEUS_ASM := $(wildcard nucleus/*.asm)
NUCLEUS_OBJ := $(patsubst nucleus/%.c,$(BUILD)/nucleus/%.o,$(wildcard nucleus/*.c)) \
	$(patsubst common/%.c,$(BUILD)/nucleus/common_%.o,$(COMMON_C)) \
	$(patsubst nucleus/%.asm,$(BUILD)/nucleus/%_asm.o,$(NUCLEUS_ASM))

# The nucleus-only images run in 128 MiB; the Go images get more (W14-S01).
GO_MEM ?= 512M
# The interactive targets (run, run-go, run-dev, run-unix, run-desktop, ...)
# get room for building and running big ports: RUN_SMP CPUs and RUN_MEM of
# RAM (RAM above 4 GiB is used, and checked by frames.c's bitmap since
# W29). The smokes keep SMP and their own MEM, so their budgets compare.
RUN_SMP ?= 8
RUN_MEM ?= 8G
# W20-S02, S03: a CPU with SMEP and SMAP (the nucleus switches them on), XSAVE and
# AVX; qemu64 with +xsave hangs QEMU 10.0 TCG at the CR4.OSXSAVE write.
# ACCEL=kvm boots every target under KVM (/dev/kvm, read-write for the user)
# with the host's own CPU, which needs those four and an XSAVE area of at
# most 1024 bytes (no AVX-512: QEMU_CPU=Broadwell-noTSX-IBRS on such a host);
# ACCEL ?= tcg stays the reference, as CI has no KVM. Exported, as SMP is,
# to smoke.sh, poweroff.py and run_all.sh.
ACCEL       ?= tcg
QEMU_ACCEL_tcg := -accel tcg,thread=multi
QEMU_ACCEL_kvm := -accel kvm
QEMU_ACCEL   = $(QEMU_ACCEL_$(ACCEL))
$(if $(QEMU_ACCEL),,$(error ACCEL is tcg or kvm, not "$(ACCEL)"))
QEMU_CPU    ?= $(if $(filter kvm,$(ACCEL)),host,Broadwell-noTSX-IBRS)
export ACCEL QEMU_CPU
# W20-S08: four CPUs on multi-threaded TCG for every boot (SMP=1 for one);
# tests/smoke/smoke.sh and poweroff.py read SMP from the environment.
SMP         ?= 4
export SMP
# W22-S02: an AC'97 for the interactive targets; RUN_AUDIO=pa plays through
# PulseAudio (WSLg), none keeps the card but makes no sound.
RUN_AUDIO ?= none
RUN_SOUND  = -audiodev $(RUN_AUDIO),id=snd0 -device AC97,audiodev=snd0
# W22-S04: QEMU's virtio tablet for the interactive targets (TABLET=0 leaves
# only the PS/2 mouse). Smoke boots keep the PS/2 mouse their keys files
# drive, and make tablet-smoke boots with the tablet.
TABLET ?= 1
TABLET_DEV = -device virtio-tablet-pci
# W27-S01: virtio devices interrupt by MSI-X; tablet-smoke's own boot takes
# the tablet without it (vectors=0), so it still proves W22's shared INTx line.
TABLET_DEV_INTX = -device virtio-tablet-pci,vectors=0
RUN_TABLET = $(if $(filter 1,$(TABLET)),$(TABLET_DEV))
# W23-S04: the bus of the data disks; the boot disk stays IDE, which the
# BIOS reads. The smokes' disks follow DISK_IF (ide; make virtio-smoke sets
# virtio), the run targets' RUN_DISK_IF, virtio since W23-S07 (make
# disk-bench: 92x IDE's writes, 17x its reads; RUN_DISK_IF=ide for the old
# bus). data_drive and run_drive are $(call ...,image,ide-index).
DISK_IF ?= ide
RUN_DISK_IF ?= virtio
comma := ,
ide_drive = -drive file=$(1)$(comma)format=raw$(comma)if=ide$(comma)index=$(2)$(comma)media=disk
virtio_drive = -drive file=$(1)$(comma)format=raw$(comma)if=virtio
# W27-S02: DISK_IF=ahci puts each data disk on an AHCI controller of its own
# (sda, sdb, ... in command-line order), DISK_IF=nvme on an NVMe one (nvme0n1, ...).
ahci_drive = -device ahci$(comma)id=ahci$(2) -drive file=$(1)$(comma)format=raw$(comma)if=none$(comma)id=sata$(2) -device ide-hd$(comma)drive=sata$(2)$(comma)bus=ahci$(2).0
nvme_drive = -drive file=$(1)$(comma)format=raw$(comma)if=none$(comma)id=nvme$(2) -device nvme$(comma)serial=burrow$(2)$(comma)drive=nvme$(2)
# W27-S04: DISK_IF=usb puts each data disk on a usb-storage device behind an
# xHCI controller of its own (uba, ubb, ...).
usb_drive = -device qemu-xhci$(comma)id=usbx$(2) -drive file=$(1)$(comma)format=raw$(comma)if=none$(comma)id=usbd$(2) -device usb-storage$(comma)bus=usbx$(2).0$(comma)drive=usbd$(2)
drive_on = $(if $(filter virtio,$(3)),$(call virtio_drive,$(1)),$(if $(filter ahci,$(3)),$(call ahci_drive,$(1),$(2)),$(if $(filter nvme,$(3)),$(call nvme_drive,$(1),$(2)),$(if $(filter usb,$(3)),$(call usb_drive,$(1),$(2)),$(call ide_drive,$(1),$(2))))))
data_drive = $(call drive_on,$(1),$(2),$(DISK_IF))
run_drive = $(call drive_on,$(1),$(2),$(RUN_DISK_IF))
# W23-S05: the network card of the run targets: virtio-net since W23-S07
# (make net-bench: 12.3 MB/s against the e1000's 5), or NIC=e1000, or
# NIC=e1000e (the 82574L, W28-S01). The smokes choose theirs (NIC_MODEL,
# e1000 unless virtio-smoke or nic-smoke).
NIC ?= virtio
NIC_MODEL = $(if $(filter virtio,$(NIC)),virtio-net-pci,$(if $(filter e1000e,$(NIC)),e1000e,e1000))
RUN_NIC = $(if $(filter virtio,$(NIC)),-nic user$(comma)model=virtio-net-pci)
# the expect file of a smoke on DISK_IF: the IDE one, or its virtio copy
xp = $(if $(filter virtio ahci nvme usb,$(DISK_IF)),$(BUILD)/$(DISK_IF)-expect/$(notdir $(1)),$(1))
# W26-S05: UEFI=1 boots a run target's UEFI twin (go-dev-uefi.img for
# go-dev.img, uefi.img for disk.img) with OVMF, whose variables persist in
# build/run-ovmf-vars.fd like a PC's. run_common is QEMU_COMMON with the
# boot disk named; run_img the image a run target boots.
UEFI ?= 0
ifeq ($(UEFI),1)
run_img = $(BUILD)/$(if $(filter disk,$(1)),uefi,$(1)-uefi).img
RUN_FW = -drive if=pflash,format=raw,unit=0,readonly=on,file=$(OVMF_CODE) -drive if=pflash,format=raw,unit=1,file=$(BUILD)/run-ovmf-vars.fd
RUN_FW_DEP = $(BUILD)/run-ovmf-vars.fd
else
run_img = $(BUILD)/$(1).img
endif
run_common = $(RUN_FW) $(subst $(BUILD)/disk.img,$(call run_img,$(1)),$(QEMU_COMMON))
QEMU_COMMON := -machine pc -cpu $(QEMU_CPU) -m 128M -smp $(RUN_SMP) $(QEMU_ACCEL) $(RUN_SOUND) $(RUN_TABLET) $(RUN_NIC) \
	-drive file=$(BUILD)/disk.img,format=raw,if=ide,index=0,media=disk \
	-no-reboot

.PHONY: libdrm drm-smoke gl-smoke gl-smoke-run x11-gl-smoke x11-gl-smoke-run real-sound-smoke real-gpu-smoke gl-cts gl-tests graphics-demo-smoke real-demo-smoke calls-demo-smoke webapp-smoke video-call-smoke camera-programs-smoke webcam-smoke headset-smoke record-smoke chat-smoke call-smoke browser-sound-smoke browser-gl-smoke real-browser-smoke netconf-smoke netconf-smoke-run loose-ends-demo-smoke loose-ends-demo-smoke-run man-demo-smoke man-demo-smoke-run man man-pages man-lint man-smoke man-smoke-run ext4-demo-smoke ext4-demo-smoke-run ext4-root-smoke ext4-interop ext4-smoke ext4-smoke-run powercut-smoke powercut-smoke-run everyday-demo-smoke everyday-demo-smoke-run cups print-smoke print-smoke-run print-programs-smoke print-programs-smoke-run remote-smoke remote-smoke-run wireguard-smoke wireguard-smoke-run ntfs-interop ntfs-smoke ntfs-smoke-run exfat-interop exfat-smoke exfat-smoke-run keymap-smoke keymap-smoke-run fonts fonts-smoke fonts-smoke-run fs-bench bash bash-census bash-smoke bash-smoke-run bash-demo-smoke bash-demo-smoke-run bash-bench bash-host-tests bash-tests bash-tests-run gnu gnu-census gnu-smoke gnu-smoke-run gnu-smoke-suite gnu-host-tests gnu-tests gnu-tests-run runtimes runtimes-census avalonia-census dotnet nuget-packages dotnet-tests-build dotnet-host-tests dotnet-smoke dotnet-smoke-run dotnet-net-smoke dotnet-net-smoke-run pwsh-smoke pwsh-smoke-run avalonia-smoke avalonia-smoke-run dotnet-demo-smoke dotnet-demo-smoke-run dotnet-bench dotnet-tests dotnet-tests-run java jtreg java-host-tests java-smoke java-smoke-run java-tests java-net-smoke java-net-smoke-run maven-repo java-xawt java-maven-smoke java-maven-smoke-run java-swing-smoke java-swing-smoke-run java-demo-smoke java-demo-smoke-run java-bench go-toolchain go-census go-modules golang-smoke golang-smoke-run golang-smoke-cgo self-build-smoke self-build-smoke-run go-kernel-host-tests go-kernel-tests go-kernel-tests-run go-demo-smoke go-demo-smoke-run go-bench audit-smoke audit-smoke-run audit-ship-smoke audit-ship-smoke-run audit-demo-smoke audit-demo-smoke-run audit-bench gdb gdb-census gdb-smoke gdb-smoke-run core-smoke core-smoke-run javamin runtime-groundwork-smoke runtime-groundwork-smoke-run debug-demo-smoke debug-demo-smoke-run debug-bench strace strace-census strace-smoke strace-smoke-run btop btop-census btop-smoke btop-smoke-run qol-demo-smoke qol-demo-smoke-run util-linux util-linux-census util-linux-smoke util-linux-smoke-run dev-demo-smoke dev-demo-smoke-run tmux fzf rust-tools tmux-census tmux-smoke tmux-smoke-run geany-smoke geany-smoke-run git git-census nvim nvim-census nvim-smoke nvim-smoke-run git-smoke git-smoke-run git-host-tests git-tests test-par xorg gtk gtk-census gtk-smoke gtk-smoke-run gtk-bench cache-bench mem-smoke-cache cache-demo-smoke cache-demo-smoke-run gtk-demo-smoke gtk-demo-smoke-run gtk-editor-smoke gtk-editor-smoke-run qt-x11-smoke qt-x11-smoke-run node node-census node-smoke node-smoke-run node-net-smoke node-net-smoke-run node-npm-smoke node-npm-smoke-run npm-packages node-demo-smoke node-demo-smoke-run node-bench node-host-tests node-tests gcc gcc-census gcc-smoke gcc-smoke-run gcc-demo-smoke gcc-demo-smoke-run gcc-bench gcc-pyext-smoke gcc-pyext-smoke-run python-dyn gcc-ports-smoke gcc-ports-smoke-run usb-all usb-all-smoke run-usb-all python python-census python-smoke python-smoke-run python-smoke-st python-net-smoke python-net-smoke-run python-demo-smoke python-demo-smoke-run python-bench python-host-tests python-tests nic-smoke nic-smoke-run usb-net-smoke usb-net-smoke-run tether-demo-smoke tether-demo-smoke-run tether-bench usb-smoke-hub q35-full-smoke q35-full-smoke-run reboot-smoke reboot-smoke-pc hda-smoke hda-smoke-doom hda-smoke-doom-run storage-smoke q35-smoke usb-smoke usb-desktop-smoke usb-desktop-smoke-run usb-initrd usb-initrd-smoke usb-smoke-x11 usb-smoke-storage uefi-smoke uefi-smoke-doom uefi-smoke-doom-run uefi-smoke-net uefi-smoke-net-run uefi-smoke-usb uefi-smoke-usb-run uefi-usb run-usb uefi-interop uefi-ktest boot-bench all run run-go run-busybox run-doom hostsim debug test test-unit test-c test-go census fat-interop ext2-interop acpi-smoke vbe-smoke fb-smoke fb-smoke-doom fb-smoke-x11 sound-smoke tablet-smoke tablet-smoke-x11 tablet-smoke-qt poweroff-smoke smoke go-smoke devices-smoke desk-smoke disk-smoke run-dev dev-smoke dev-smoke-run ports-smoke mem-smoke ports x11 x11-census x11-smoke x11-smoke-run x11-bench run-desktop desktop-smoke desktop-smoke-run net-smoke net-smoke-run unix-smoke unix-smoke-run run-unix net-bench run-net mem-bench smp-bench fb-bench qt qt-census qt-bench qt-smoke qt-smoke-run qtpad-smoke run-qt ports-dl-smoke ports-dl-smoke-run doom doom-smoke doom-smoke-run doom-bench busybox busybox-smoke busybox-smoke-run scrollback-smoke scrollback-smoke-run proc-smoke proc-smoke-run virtio-smoke virtio-net-smoke disk-bench net-ports net-census tls-smoke tls-smoke-run ssh-census ssh-smoke ssh-smoke-run svc-smoke svc-smoke-run time-smoke time-smoke-run cron-smoke cron-smoke-run x11-basics-smoke x11-basics-smoke-run basics-demo-smoke basics-demo-smoke-run jail-smoke jail-smoke-run jail-demo-smoke jail-demo-smoke-run jail-bench sdl sdl-census sdl-smoke sdl-smoke-run sdl-games sdl-games-smoke sdl-games-smoke-run dosbox dosbox-smoke dosbox-smoke-run scummvm scummvm-smoke scummvm-smoke-run rdp rdp-census rdp-smoke rdp-smoke-run rdp-demo-smoke rdp-demo-smoke-run rdp-bench amiberry amiberry-smoke amiberry-smoke-run 86box 86box-smoke 86box-smoke-run pc-roms user-roms emu-demo-smoke emu-demo-smoke-run emu-demo-smoke-pc emu-bench usb-mine podman pod-smoke pod-smoke-run pod-demo-smoke pod-demo-smoke-run pod-bench pod-images pod-census apk-mirror alpine-census apk-tests apk-smoke apk-smoke-run alpine-smoke alpine-smoke-run alpine-demo-smoke alpine-demo-smoke-run alpine-programs-smoke alpine-programs-demo-smoke alpine-programs-smoke-run oci-tests oci-smoke oci-smoke-run nft-smoke nft-smoke-run mesa mesa-smoke mesa-smoke-run mesa-bench sandbox-demo-smoke sandbox-demo-smoke-run sandbox-bench ssh-bench browser browser-census browser-smoke browser-smoke-run browser-bench unix-desktop-smoke unix-desktop-smoke-run lat-bench lat-linux fault-bench keys-lint ktest regress sizes docs-check site gallery clean
all: $(BUILD)/disk.img

# ---- boot sectors -----------------------------------------------------------
$(BUILD)/stage1.bin: boot/stage1.asm boot/boot_abi.inc boot/lib16.inc | $(BUILD)
	$(NASM) -f bin -I boot/ $< -o $@ -l $(BUILD)/stage1.lst

$(BUILD)/stage2.bin: boot/stage2.asm boot/boot_abi.inc boot/lib16.inc | $(BUILD)
	$(NASM) -f bin -I boot/ $< -o $@ -l $(BUILD)/stage2.lst

# ---- loader (C) -------------------------------------------------------------
$(BUILD)/loader/%.o: loader/%.c $(wildcard loader/*.h) $(COMMON_H) | $(BUILD)/loader
	$(CC_TARGET) $(LOADER_CFLAGS) -c $< -o $@

$(BUILD)/loader/common_%.o: common/%.c $(COMMON_H) | $(BUILD)/loader
	$(CC_TARGET) $(LOADER_CFLAGS) -c $< -o $@

$(BUILD)/loader/entry.o: loader/entry.asm | $(BUILD)/loader
	$(NASM) -f elf64 $< -o $@

$(BUILD)/loader.elf: $(LOADER_OBJ) loader/linker.ld
	$(LD_TARGET) $(LOADER_LDFLAGS) $(LOADER_OBJ) -o $@

$(BUILD)/loader.bin: $(BUILD)/loader.elf
	$(OBJCOPY) -O binary $< $@

# ---- nucleus (C, higher half) -----------------------------------------------
$(BUILD)/nucleus/%.o: nucleus/%.c $(wildcard nucleus/*.h) $(COMMON_H) | $(BUILD)/nucleus
	$(CC_TARGET) $(NUCLEUS_CFLAGS) -c $< -o $@

$(BUILD)/nucleus/common_%.o: common/%.c $(COMMON_H) | $(BUILD)/nucleus
	$(CC_TARGET) $(NUCLEUS_CFLAGS) -c $< -o $@

$(BUILD)/nucleus/%_asm.o: nucleus/%.asm $(wildcard nucleus/*.inc) | $(BUILD)/nucleus
	$(NASM) -f elf64 -I nucleus/ $(NASM_DEFS) $< -o $@

# The vDSO (W25-S02): user/vdso built as a small shared object with Linux's
# version names (vdso.lds), position independent with no relocations (the
# image runs wherever it is mapped), carried in the nucleus by
# vdso_image.asm and mapped into every process by the Go kernel.
VDSO_SO := $(BUILD)/vdso/vdso.so
$(VDSO_SO): user/vdso/vdso.c user/vdso/vdso.lds include/burrow/vdso.h
	@mkdir -p $(dir $@)
	$(CC_TARGET) -std=c11 -O2 -Wall -Wextra -Werror -ffreestanding -fPIC -fno-stack-protector \
		-fno-asynchronous-unwind-tables -fno-builtin -Iinclude -nostdlib -shared \
		-Wl,-T,user/vdso/vdso.lds -Wl,--hash-style=both -Wl,-soname,linux-vdso.so.1 \
		-Wl,--build-id=none -Wl,-z,noexecstack -o $@ user/vdso/vdso.c
	@if readelf -rW $@ | grep -q 'R_X86_64'; then echo "vdso: $@ has relocations"; readelf -rW $@; exit 1; fi
$(BUILD)/nucleus/vdso_image_asm.o: $(VDSO_SO)
$(BUILD)/nucleus/vdso_image_asm.o: NASM_DEFS := -DVDSO_SO='"$(VDSO_SO)"'

$(BUILD)/nucleus.elf: $(NUCLEUS_OBJ) nucleus/linker.ld
	$(LD_TARGET) $(NUCLEUS_LDFLAGS) $(NUCLEUS_OBJ) -o $@

# The disk copy drops debug info (gdb uses nucleus.elf); the loader reads all of it.
$(BUILD)/nucleus.disk.elf: $(BUILD)/nucleus.elf
	$(OBJCOPY) --strip-debug $< $@

# ---- Go kernel (stock GOOS=linux binary, GO_RUNTIME_HOSTING.md §2) ---------
# -T puts its text high in the lower half (MEMORY_MAP.md §2); the nucleus maps
# its segments itself, the loader only hands the file over as a boot module.
GO_KERNEL_TEXT := 0x7e0000000000
GO_KERNEL_SRC  := $(shell find kernel -name '*.go' -o -name '*.s') kernel/go.mod

# uname's release and version (kernel/proc/hostname.go): 0.<newest wave
# file's number> and "#1 W<n> <commit>". The release keeps Linux below 2.6, so
# libuv, CPython and friends never take Burrow for a kernel with newer calls.
# build/kernel-version.txt changes only when the string does, and rebuilds.
KERNEL_WAVE    := $(shell ls docs/04-plan/waves | sed -n 's/^WAVE-0*\([0-9][0-9]*\)-.*/\1/p' | sort -n | tail -1)
KERNEL_COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
KERNEL_RELEASE := 0.$(KERNEL_WAVE)
KERNEL_VERSION := \#1 W$(KERNEL_WAVE) $(KERNEL_COMMIT)

$(BUILD)/kernel-version.txt: FORCE | $(BUILD)
	@echo '$(KERNEL_RELEASE) $(KERNEL_VERSION)' | cmp -s - $@ || echo '$(KERNEL_RELEASE) $(KERNEL_VERSION)' > $@
# W57-S07: the file system of the root disks and homes made here (ext2,
# ext3, ext4), and of the data disks when they are made next. Each kind has
# a test root of its own; burrow-root.img is the user's and stays as it is.
# KEPT_FS is for the roots people keep, run-unix's and the USB sticks': ext4,
# whose journal survives a pulled plug, unless ROOT_FS was named. The tests'
# roots stay ext2, and ext4-root-smoke runs four of them on ext4.
KEPT_FS ?= $(if $(filter undefined,$(origin ROOT_FS)),ext4,$(ROOT_FS))
KEPT_FS := $(KEPT_FS)
ROOT_FS ?= ext2
DATA_FS ?= ext2
export ROOT_FS DATA_FS KEPT_FS
ROOT_TEST := $(BUILD)/root-test$(if $(filter ext2,$(ROOT_FS)),,-$(ROOT_FS)).img
.PHONY: FORCE
FORCE:

# W48-S04: /etc/os-release names the system for programs that read it
# (.NET's RuntimeInformation, Python's platform.freedesktop_os_release,
# installers): Burrow, its version uname's release (0.<newest wave>), no
# ID_LIKE (Burrow is no other distribution: an installer told "alpine"
# would reach for apk). Rewritten only when the release changes, so roots
# and initrds are not made again at every commit. It goes in every initrd
# and, through root-lib, every ext2 root.
$(BUILD)/os-release: FORCE | $(BUILD)
	@printf 'NAME="Burrow"\nID=burrow\nVERSION_ID=%s\nVERSION="%s (W%s)"\nPRETTY_NAME="Burrow %s"\n' \
		'$(KERNEL_RELEASE)' '$(KERNEL_RELEASE)' '$(KERNEL_WAVE)' '$(KERNEL_RELEASE)' > $@.new.$$$$ && \
	{ cmp -s $@.new.$$$$ $@ && rm -f $@.new.$$$$ || mv -f $@.new.$$$$ $@; } # one name per make: parallel jobs share build/ (W49-S02)

# W43-S04: the flags live in scripts/kernel-build-flags.sh, which
# tests/go/kernel-build.sh sources on Burrow too (no VCS stamps, so a tree
# without .git builds the same bytes); KB runs a recipe's line with them.
KB = GO='$(GO)' && . ./scripts/kernel-build-flags.sh &&
$(BUILD)/kernel.elf: $(GO_KERNEL_SRC) $(BUILD)/kernel-version.txt scripts/kernel-build-flags.sh | $(BUILD)
	$(KB) kb_kernel kernel $@ '$(KERNEL_RELEASE)' '$(KERNEL_VERSION)'

# ---- host tools -------------------------------------------------------------
$(BUILD)/mkimage: $(wildcard tools/mkimage/*.go) | $(BUILD)
	cd tools && $(GO) build -o ../$@ ./mkimage

# W37-S04: the audit log's verifier, a static Linux program for the host
# and for Burrow, with kernel/audit's own chain code
$(BUILD)/auditverify: $(wildcard kernel/audit/*.go kernel/cmd/auditverify/*.go) | $(BUILD)
	cd kernel && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -o ../$@ ./cmd/auditverify

# ---- disk image -------------------------------------------------------------
BOOT_PARTS := $(BUILD)/stage1.bin $(BUILD)/stage2.bin $(BUILD)/loader.bin \
	$(BUILD)/nucleus.disk.elf $(BUILD)/mkimage
MKIMAGE_BOOT = $(BUILD)/mkimage -o $@ -stage1 $(BUILD)/stage1.bin -stage2 $(BUILD)/stage2.bin \
	-payload loader=$(BUILD)/loader.bin -payload nucleus=$(BUILD)/nucleus.disk.elf
# W21-S01: the Go images ask stage2 for a VBE mode (a "video" payload);
# the nucleus-only images (disk.img, ktest) ask for none.
VIDEO ?= 1024x768x32
MKIMAGE_GO = $(MKIMAGE_BOOT) -video $(VIDEO)

$(BUILD)/disk.img: $(BOOT_PARTS)
	$(MKIMAGE_BOOT)

# ---- UEFI (W26) -------------------------------------------------------------
# The UEFI loader (loader/efi/) is a static position-independent ELF that
# mkimage -efi-app turns into a PE32+ EFI application; its boot partition
# (the loader, the manifest, the payloads) is a FAT32 volume kernel/cmd/mkfat
# makes, and mkimage -gpt wraps it in a GPT disk. OVMF boots it.
EFI_CFLAGS := $(filter-out -fno-pic -fno-pie -mcmodel=small -Iloader,$(LOADER_CFLAGS)) \
	-fpie -fshort-wchar -Iloader/efi -Iloader
EFI_LDFLAGS := -nostdlib -static -pie --no-dynamic-linker -z text -z max-page-size=0x1000 -T loader/efi/linker.ld
EFI_LOADER_C := loader/manifest.c loader/memmap.c loader/handoff.c loader/palloc.c loader/elf_load.c loader/vmsetup.c
EFI_OBJ := $(patsubst loader/efi/%.c,$(BUILD)/efi/%.o,$(wildcard loader/efi/*.c)) \
	$(patsubst loader/%.c,$(BUILD)/efi/loader_%.o,$(EFI_LOADER_C)) \
	$(patsubst common/%.c,$(BUILD)/efi/common_%.o,$(COMMON_C))
OVMF_CODE ?= /usr/share/OVMF/OVMF_CODE_4M.fd
OVMF_VARS ?= /usr/share/OVMF/OVMF_VARS_4M.fd

$(BUILD)/efi/%.o: loader/efi/%.c $(wildcard loader/efi/*.h) $(COMMON_H)
	@mkdir -p $(@D)
	$(CC_TARGET) $(EFI_CFLAGS) -c $< -o $@

$(BUILD)/efi/common_%.o: common/%.c $(COMMON_H)
	@mkdir -p $(@D)
	$(CC_TARGET) $(EFI_CFLAGS) -c $< -o $@

$(BUILD)/efi/loader_%.o: loader/%.c $(wildcard loader/*.h) $(COMMON_H)
	@mkdir -p $(@D)
	$(CC_TARGET) $(EFI_CFLAGS) -c $< -o $@

$(BUILD)/efi/loader.elf: $(EFI_OBJ) loader/efi/linker.ld
	$(LD_TARGET) $(EFI_LDFLAGS) $(EFI_OBJ) -o $@

$(BUILD)/efi/BOOTX64.EFI: $(BUILD)/efi/loader.elf $(BUILD)/mkimage
	$(BUILD)/mkimage -efi-app $< -o $@ >/dev/null

# $(call uefi_image,name,payload flags): build/<name>.img from its boot partition
define uefi_image
	$(BUILD)/mkimage -esp-dir $(BUILD)/esp/$(1) -efi $(BUILD)/efi/BOOTX64.EFI $(2) >/dev/null
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(BUILD)/esp/$(1).fat -label BURROWBOOT $(if $(3),-size $(3)) ../$(BUILD)/esp/$(1)
	$(BUILD)/mkimage -gpt $(BUILD)/esp/$(1).fat -o $(BUILD)/$(1).img >/dev/null
endef

$(BUILD)/uefi.img: $(BUILD)/efi/BOOTX64.EFI $(BUILD)/nucleus.disk.elf $(BUILD)/mkimage $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	$(call uefi_image,uefi,-payload nucleus=$(BUILD)/nucleus.disk.elf)

# W26-S04: go.img's UEFI twin, from the same payloads (the video request is
# GOP's mode here). W50: a 64 MiB boot partition like the other twins; the
# kernel and initrd outgrew FAT32's 34 MiB smallest.
$(BUILD)/go-uefi.img: $(BUILD)/efi/BOOTX64.EFI $(BUILD)/nucleus.disk.elf $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/mkimage $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	$(call uefi_image,go-uefi,-video $(VIDEO) -payload nucleus=$(BUILD)/nucleus.disk.elf -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar,64)

# W51-S02: go-uefi.img asking for the monitor's own size (-video native):
# the UEFI loader reads GOP's EDID, else keeps the firmware's mode.
$(BUILD)/go-uefi-native.img: $(BUILD)/efi/BOOTX64.EFI $(BUILD)/nucleus.disk.elf $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/mkimage $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	$(call uefi_image,go-uefi-native,-video native -payload nucleus=$(BUILD)/nucleus.disk.elf -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar,64)

# W28-S01: go-uefi.img with kargs net=dhcp, for q35's own card in q35-smoke.
$(BUILD)/go-uefi-dhcp.img: $(UEFI_PARTS) $(BUILD)/initrd.tar
	echo net=dhcp > $(BUILD)/kargs-uefi-dhcp.txt
	$(call uefi_image,go-uefi-dhcp,-video $(VIDEO) -payload nucleus=$(BUILD)/nucleus.disk.elf -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-uefi-dhcp.txt,64)

# W26-S05: the other Go images' UEFI twins (go-busybox, go-doom, go-dev,
# go-unix), each from its BIOS image's payload list (GO_*_PAYLOADS), the
# nucleus and the video request; $(call uefi_go_image,name,payloads).
# The boot partition is 64 MiB unless a third argument says (W38-S02:
# go-dev's kernel and initrd outgrew mkfat's 34 MiB); a fourth is the video
# request in place of $(VIDEO) (W51-S02: $(VIDEO_STICK) for the sticks).
UEFI_PARTS := $(BUILD)/efi/BOOTX64.EFI $(BUILD)/nucleus.disk.elf $(BUILD)/mkimage $(BUILD)/kernel.elf $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
uefi_go_image = $(call uefi_image,$(1),-video $(or $(4),$(VIDEO)) -payload nucleus=$(BUILD)/nucleus.disk.elf $(2),$(or $(3),64))
# W51-S02: the sticks for real PCs ask for the monitor's own size (GOP's
# EDID, else the firmware's mode, which real firmware sets to the panel's).
# Their smokes tell QEMU the monitor is 1024x768 (STICK_EDID), so OVMF sets
# that mode and their pixel checks hold.
VIDEO_STICK ?= native
STICK_EDID := -vga none -device VGA,edid=on,xres=1024,yres=768

# W26-S01: OVMF runs the UEFI loader (tests/smoke/expect/boot_to_efi.txt);
# skips without the ovmf package. S03: on to BURROW:NUCLEUS:OK, then again
# with 2 GiB, where OVMF loads the loader near 2 GiB, above the identity map.
# S04: go-uefi.img to the Go console (boot_to_go_uefi.txt), the screen at
# GOP's mode, and a power-off through ACPI with no debug-exit device.
# W51-S02: go-uefi-native.img on a VGA whose EDID says 1600x900.
OVMF_ENV = OVMF_CODE="$(OVMF_CODE)" OVMF_VARS="$(OVMF_VARS)" QEMU="$(QEMU)"
uefi-smoke: $(BUILD)/uefi.img $(BUILD)/go-uefi.img $(BUILD)/go-uefi-native.img
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "UEFI SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	$(OVMF_ENV) tests/smoke/smoke.sh $(BUILD)/uefi.img tests/smoke/expect/boot_to_efi.txt 60 && \
	MEM=2G $(OVMF_ENV) tests/smoke/smoke.sh $(BUILD)/uefi.img tests/smoke/expect/boot_to_efi.txt 60 && \
	MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) tests/smoke/smoke.sh $(BUILD)/go-uefi.img \
		tests/smoke/expect/boot_to_go_uefi.txt 120 tests/smoke/keys/boot_to_go_uefi.keys && \
	MEM=$(GO_MEM) POWEROFF=acpi QEMU_EXTRA="-vga none -device VGA,edid=on,xres=1600,yres=900" $(OVMF_ENV) \
		tests/smoke/smoke.sh $(BUILD)/go-uefi-native.img tests/smoke/expect/boot_to_go_uefi_native.txt 120 \
		tests/smoke/keys/boot_to_go_uefi_native.keys && \
	$(MAKE) --no-print-directory uefi-smoke-doom uefi-smoke-net uefi-smoke-usb; fi

# W26-S05: the demos under OVMF, each skipping without its ports: Doom on
# go-doom-uefi.img (doom-smoke's keys, markers, pixels and sounds), the
# network on go-dev-uefi.img (net-smoke's fetches and ping), and the desktop
# as burrow from the USB stick alone (unix-desktop-smoke's session, its
# root and data volumes partitions of the boot disk). Logs: smoke-*-uefi.log.
uefi-smoke-doom:
	@if [ -f $(BUILD)/doom-root/doom ]; then $(MAKE) --no-print-directory uefi-smoke-doom-run; \
	else echo "UEFI DOOM SMOKE SKIP (make doom)"; fi
uefi-smoke-doom-run: $(BUILD)/go-doom-uefi.img $(BUILD)/doom-data.img
	rm -f $(DOOM_WAV)
	SMOKE_NAME=doom-uefi MEM=$(GO_MEM) $(OVMF_ENV) QEMU_EXTRA="$(DOOM_DRIVE) $(DOOM_SOUND)" \
		tests/smoke/smoke.sh $(BUILD)/go-doom-uefi.img tests/smoke/expect/doom.txt 150 tests/smoke/keys/doom.keys
	python3 tests/smoke/checkwav.py $(DOOM_WAV) sounds 4
uefi-smoke-net:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory uefi-smoke-net-run; \
	else echo "UEFI NET SMOKE SKIP (make busybox ports)"; fi
uefi-smoke-net-run: $(BUILD)/go-dev-uefi.img
	SMOKE_NAME=net-uefi MEM=$(GO_MEM) $(OVMF_ENV) tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-uefi.img net 150
uefi-smoke-usb:
	@if [ -f $(BUILD)/net-root/bin/netsurf ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory uefi-smoke-usb-run; \
	else echo "UEFI USB SMOKE SKIP (make x11 busybox net-ports browser, and an ssh client on the host)"; fi
uefi-smoke-usb-run: $(BUILD)/burrow-usb.img
	cp $(USB_IMG) $(OUT)/usb-test.img
	ROOT_FS=$(KEPT_FS) SMOKE_NAME=unix-desktop-usb MEM=$(GO_MEM) $(OVMF_ENV) EXPECT=tests/smoke/expect/unix-desktop-usb.txt \
		tests/smoke/unix-desktop.sh $(BUILD) $(OUT)/usb-test.img - 600

# W27-S05: the M27 stick: build/burrow-usb.img booted by OVMF on q35 from a
# usb-storage stick alone (smoke.sh's BOOT_IF=usb) with no PS/2 controller:
# the USB keyboard logs burrow in, the unix-desktop session runs from the
# stick's root, net and X partitions, and the host checks it over ssh.
# Its first half boots the initrd-only stick (make usb-initrd) the same way:
# the hardware report on the screen, busybox, Doom's title from the initrd.
usb-desktop-smoke:
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "USB DESKTOP SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; \
	elif [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/doom-root/freedoom1.wad ]; then $(MAKE) --no-print-directory usb-initrd-smoke; \
	else echo "USB INITRD SMOKE SKIP (make busybox doom)"; fi
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then :; \
	elif [ -f $(BUILD)/net-root/bin/netsurf ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory usb-desktop-smoke-run; \
	else echo "USB DESKTOP SMOKE SKIP (make x11 busybox net-ports browser, and an ssh client on the host)"; fi
usb-desktop-smoke-run: $(BUILD)/burrow-usb.img
	cp $(BUILD)/burrow-usb.img $(OUT)/usb-desktop.img
	ROOT_FS=$(KEPT_FS) SMOKE_NAME=usb-desktop MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GO_MEM) $(OVMF_ENV) QEMU_MORE="$(USB_HID)" \
		EXPECT=tests/smoke/expect/usb-desktop.txt tests/smoke/unix-desktop.sh $(BUILD) $(OUT)/usb-desktop.img - 900
usb-initrd-smoke: $(BUILD)/burrow-initrd-usb.img
	cp $(BUILD)/burrow-initrd-usb.img $(OUT)/usb-initrd-test.img
	SMOKE_NAME=usb-initrd MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(USB_HID) $(STICK_EDID)" \
		tests/smoke/smoke.sh $(OUT)/usb-initrd-test.img tests/smoke/expect/usb-initrd.txt 240 tests/smoke/keys/usb-initrd.keys

# W27-S05: make usb-initrd writes build/burrow-initrd-usb.img, a first "does
# it boot" stick for a real PC: one GPT disk with the boot partition only,
# whose initrd holds busybox, Doom and the Freedoom WAD (/opt/doom), so the
# console, busybox and Doom need no disk driver at all; kargs hwreport puts
# the hardware report on the screen (docs/06-guides/REAL_HARDWARE.md).
$(BUILD)/initrd-usb.tar: $(BUILD)/initrd.tar $(BUILD)/busybox $(BUILD)/doom-root/doom $(BUILD)/doom-root/freedoom1.wad
	rm -rf $(BUILD)/initrd-usb-root && cp -R $(BUILD)/initrd-root $(BUILD)/initrd-usb-root
	cp $(BUILD)/busybox $(BUILD)/initrd-usb-root/bin/busybox
	cp $(BUILD)/doom-root/doom $(BUILD)/initrd-usb-root/bin/doom
	mkdir -p $(BUILD)/initrd-usb-root/opt/doom && cp $(BUILD)/doom-root/freedoom1.wad $(BUILD)/initrd-usb-root/opt/doom/
	python3 scripts/mkinitrd.py $(BUILD)/initrd-usb-root $@  # modes by content (W19-S04)
$(BUILD)/kargs-hwreport.txt: | $(BUILD)
	echo hwreport > $@
GO_USB_INITRD_PAYLOADS = -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-usb.tar -payload kargs=$(BUILD)/kargs-hwreport.txt
$(BUILD)/burrow-initrd-usb.img: $(UEFI_PARTS) $(BUILD)/initrd-usb.tar $(BUILD)/kargs-hwreport.txt
	$(call uefi_go_image,burrow-initrd-usb,$(GO_USB_INITRD_PAYLOADS),96,$(VIDEO_STICK))
	@echo "wrote $@ ($$(du -m $@ | cut -f1) MiB): the boot partition, with busybox and Doom in the initrd"
usb-initrd: $(BUILD)/burrow-initrd-usb.img

# W26-S06: how long a boot takes from the firmware's first line on COM1 to
# BURROW:GO:OK, go.img under SeaBIOS and go-uefi.img under OVMF, three boots
# each taken in turns (OVMF with a fresh variable store each time), stamped
# by tests/smoke/bootbench.py and checked against tests/smoke/boot-budgets.py
# (not in make test; needs the ovmf package).
BOOT_BENCH_RUNS ?= 3
BOOT_BENCH_QEMU = $(QEMU) -machine pc -cpu $(QEMU_CPU) -m $(GO_MEM) -smp $(SMP) $(QEMU_ACCEL) -display none -no-reboot
BOOT_BENCH_OUT = $(BUILD)/boot-bench.txt
boot-bench: $(BUILD)/go.img $(BUILD)/go-uefi.img
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "BOOT BENCH needs $(OVMF_CODE): apt install ovmf"; exit 1; fi
	rm -f $(BOOT_BENCH_OUT)
	for n in $$(seq $(BOOT_BENCH_RUNS)); do \
		python3 tests/smoke/bootbench.py bios $$n 120 $(BUILD) -- $(BOOT_BENCH_QEMU) \
			-drive file=$(BUILD)/go.img,format=raw,if=ide,index=0,media=disk >> $(BOOT_BENCH_OUT) || { cat $(BOOT_BENCH_OUT); exit 1; }; \
		cp "$(OVMF_VARS)" $(BUILD)/boot-bench-vars.fd; \
		python3 tests/smoke/bootbench.py uefi $$n 120 $(BUILD) -- $(BOOT_BENCH_QEMU) \
			-drive if=pflash,format=raw,unit=0,readonly=on,file=$(OVMF_CODE) -drive if=pflash,format=raw,unit=1,file=$(BUILD)/boot-bench-vars.fd \
			-drive file=$(BUILD)/go-uefi.img,format=raw,if=ide,index=0,media=disk >> $(BOOT_BENCH_OUT) || { cat $(BOOT_BENCH_OUT); exit 1; }; \
	done
	python3 tests/smoke/boot-budgets.py $(BOOT_BENCH_OUT) $(BOOT_BENCH_RUNS)

# W26-S03: the ktest suites that touch what the firmware leaves behind
# (memory, interrupts, timers, the other CPUs), booted by OVMF through the
# UEFI loader, each on one CPU and four (smp only on four); skips without OVMF.
UEFI_KTEST_SUITES := mm sched smp irq
$(BUILD)/uefi-ktest-%.img: tests/ktest/%.txt $(BUILD)/efi/BOOTX64.EFI $(BUILD)/nucleus.disk.elf $(BUILD)/mkimage $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	$(call uefi_image,uefi-ktest-$*,-payload nucleus=$(BUILD)/nucleus.disk.elf -payload ktest=$<)
uefi-ktest: $(patsubst %,$(BUILD)/uefi-ktest-%.img,$(UEFI_KTEST_SUITES))
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "UEFI KTEST SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	for s in $(UEFI_KTEST_SUITES); do for n in 1 4; do test $$s = smp -a $$n = 1 && continue; \
		SMP=$$n OVMF_CODE="$(OVMF_CODE)" OVMF_VARS="$(OVMF_VARS)" QEMU="$(QEMU)" \
		tests/smoke/smoke.sh $(BUILD)/uefi-ktest-$$s.img tests/ktest/expect/$$s.txt 90 || exit 1; done; done; fi

# W27-S01: QEMU's q35 machine (ICH9: no IDE controller, PCI interrupts on
# GSIs 16-23 and the PIRQ-routed ISA lines) under OVMF: the irq ktests on one
# CPU and four, then go-uefi.img with the data disk on virtio-blk (MSI-X)
# and an e1000 (its INTx line through the I/O APIC). The BIOS images stay on
# pc: their loader reads the disk by IDE, which q35 has not (W27-S02).
# W28-S01: then go-uefi-dhcp.img with no -nic, so q35's own card, the
# 82574L (e1000e), on MSI, takes its address by DHCP (kargs net=dhcp).
Q35_EXTRA = -drive file=$(BUILD)/data.img,format=raw,if=virtio -nic user,model=e1000
q35-smoke: $(BUILD)/uefi-ktest-irq.img $(BUILD)/go-uefi.img $(BUILD)/go-uefi-dhcp.img $(BUILD)/data.img
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "Q35 SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	for n in 1 4; do SMOKE_NAME=q35-irq-$$n SMP=$$n MACHINE=q35 $(OVMF_ENV) \
		tests/smoke/smoke.sh $(BUILD)/uefi-ktest-irq.img tests/ktest/expect/irq.txt 90 || exit 1; done && \
	SMOKE_NAME=q35 MACHINE=q35 MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(Q35_EXTRA)" \
		tests/smoke/smoke.sh $(BUILD)/go-uefi.img tests/smoke/expect/boot_to_q35.txt 120 tests/smoke/keys/q35.keys && \
	SMOKE_NAME=q35-e1000e MACHINE=q35 MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) \
		QEMU_EXTRA="-drive file=$(BUILD)/data.img,format=raw,if=virtio" \
		tests/smoke/smoke.sh $(BUILD)/go-uefi-dhcp.img tests/smoke/expect/q35-e1000e.txt 120 tests/smoke/keys/q35-e1000e.keys; fi

# W27-S03: q35 under OVMF with no PS/2 controller (i8042=off): the keyboard
# and mouse are USB devices on QEMU's xHCI controller. usb.keys types into
# the console and sh and drives mousetest and paint through them; then
# x11-smoke's keys and expect file run unchanged on go-dev-uefi.img with the
# X disk on virtio (skipped without make x11 busybox ports doom).
USB_HID = -device qemu-xhci,id=xhci -device usb-kbd,bus=xhci.0 -device usb-mouse,bus=xhci.0
USB_Q35 = SMOKE_NAME=$(1) MACHINE=q35,i8042=off MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV)
usb-smoke: $(BUILD)/go-uefi.img $(BUILD)/data.img
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "USB SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	$(call USB_Q35,usb) QEMU_EXTRA="$(Q35_EXTRA) $(USB_HID)" \
		tests/smoke/smoke.sh $(BUILD)/go-uefi.img tests/smoke/expect/usb.txt 180 tests/smoke/keys/usb.keys && \
	$(MAKE) --no-print-directory usb-smoke-hub && \
	if [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ] && [ -f $(BUILD)/doom-root/freedoom1.wad ]; then \
		$(MAKE) --no-print-directory usb-smoke-x11; else echo "USB SMOKE X11 SKIP (make x11 busybox ports doom)"; fi; fi
	$(MAKE) --no-print-directory usb-smoke-storage
# W27-S04: USB storage on pc: disk-smoke and dev-smoke with their data
# disks on usb-storage (uba..), then go.img reads a stick, the stick is
# pulled (device_del), its reads fail, and the kernel goes on.
USB_STICK = -device qemu-xhci,id=xhci -drive file=$(OUT)/usb-stick.img,format=raw,if=none,id=stick -device usb-storage,bus=xhci.0,drive=stick,id=stickdev
usb-smoke-storage: $(BUILD)/go.img $(BUILD)/data.img
	$(MAKE) --no-print-directory DISK_IF=usb disk-smoke dev-smoke
	cp $(BUILD)/data.img $(OUT)/usb-stick.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_STICK)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/usb-unplug.txt 120 tests/smoke/keys/usb-unplug.keys
# W28-S05, the M28 demo: q35 under OVMF with its own devices and no PS/2
# controller boots go-m28-uefi.img (go-doom-uefi's payloads, kargs
# net=dhcp) from a stick behind a USB hub, with the keyboard and mouse on
# the same hub, Doom's WAD on an NVMe disk and an ICH9 HD Audio controller
# recording; m28.keys reads the hardware report and the network the e1000e
# took by DHCP, plays Doom, restarts through the FADT's reset register and
# powers off. checkwav.py hears Doom; checkhw.py wants a driver for every
# PCI function but the bridges and the SMBus.
M28_WAV := $(OUT)/m28.wav
M28_DEVICES = -device usb-kbd,bus=bootxhci.0,port=1.2 -device usb-mouse,bus=bootxhci.0,port=1.3 \
	-drive file=$(BUILD)/doom-data.img,format=raw,if=none,id=m28nvme -device nvme,drive=m28nvme,serial=burrow-m28 \
	-audiodev wav,id=snd0,path=$(M28_WAV) -device ich9-intel-hda -device hda-output,audiodev=snd0
$(BUILD)/go-m28-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd-doom.tar
	echo net=dhcp > $(BUILD)/kargs-m28.txt
	$(call uefi_go_image,go-m28-uefi,$(GO_DOOM_PAYLOADS) -payload kargs=$(BUILD)/kargs-m28.txt)
q35-full-smoke:
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "Q35 FULL SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; \
	elif [ ! -f $(BUILD)/doom-root/doom ]; then echo "Q35 FULL SMOKE SKIP (make doom)"; \
	else $(MAKE) --no-print-directory q35-full-smoke-run; fi
q35-full-smoke-run: $(BUILD)/go-m28-uefi.img $(BUILD)/doom-data.img
	rm -f $(M28_WAV)
	ALLOW_REBOOT=1 BOOT_IF=usbhub SMOKE_NAME=m28 MACHINE=q35,i8042=off MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) \
		QEMU_EXTRA="$(M28_DEVICES)" tests/smoke/smoke.sh $(BUILD)/go-m28-uefi.img tests/smoke/expect/m28.txt 600 tests/smoke/keys/m28.keys
	python3 tests/smoke/checkwav.py $(M28_WAV) sounds 4
	python3 tests/smoke/checkhw.py $(OUT)/smoke-m28.log

# W28-S02: hubs. QEMU's usb-hub (full speed) on a root port carries the
# keyboard, a second hub with the mouse behind it, and a stick; the console
# session, the stick's file and mousetest go through them, then the stick is
# pulled and a second one plugged into the same hub port (QEMU deletes a
# -drive with its device: stick2 is declared up front).
USB_HUBS = -device qemu-xhci,id=xhci -device usb-hub,bus=xhci.0,port=1,id=hub1 \
	-device usb-kbd,bus=xhci.0,port=1.1 -device usb-hub,bus=xhci.0,port=1.2,id=hub2 -device usb-mouse,bus=xhci.0,port=1.2.1 \
	-drive file=$(OUT)/usb-stick.img,format=raw,if=none,id=stick -device usb-storage,bus=xhci.0,port=1.3,drive=stick,id=stickdev \
	-drive file=$(OUT)/usb-stick2.img,format=raw,if=none,id=stick2
usb-smoke-hub: $(BUILD)/go-uefi.img $(BUILD)/data.img
	cp $(BUILD)/data.img $(OUT)/usb-stick.img && cp $(BUILD)/data.img $(OUT)/usb-stick2.img
	$(call USB_Q35,usb-hub) QEMU_EXTRA="$(USB_HUBS)" \
		tests/smoke/smoke.sh $(BUILD)/go-uefi.img tests/smoke/expect/usb-hub.txt 180 tests/smoke/keys/usb-hub.keys
usb-smoke-x11: $(BUILD)/go-dev-uefi.img $(BUILD)/x11-data.img
	$(call USB_Q35,usb-x11) QEMU_EXTRA="$(call virtio_drive,$(BUILD)/x11-data.img) $(USB_HID)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev-uefi.img tests/smoke/expect/x11.txt 360 tests/smoke/keys/x11.keys

# W26-S01: the UEFI image against sfdisk, mtools and fsck.fat, the EFI
# application against objdump (skips what is not installed).
uefi-interop: $(BUILD)/uefi.img
	tests/regression/uefi_interop.sh $(BUILD)

# User programs (W9): static Linux x86-64 executables from user/, no libc,
# installed in the initrd's /bin.
USER_ASM  := $(wildcard user/*.asm)
USER_C    := $(wildcard user/*.c)
USER_BINS := $(patsubst user/%.asm,$(BUILD)/user/%,$(USER_ASM)) $(patsubst user/%.c,$(BUILD)/user/%,$(USER_C))
# Go user programs (W12-S03): user/go/<name>/ built as static GOOS=linux
# binaries by the host's Go toolchain (no cgo), like any Linux Go program.
USER_GO   := $(patsubst user/go/%/main.go,$(BUILD)/user/%,$(wildcard user/go/*/main.go))
USER_BINS += $(USER_GO)
USER_BINS += $(BUILD)/user/wxtest-needed # W38-S05: wxtest with the W^X exemption note
$(BUILD)/user/%: user/go/%/main.go user/go/go.mod $(wildcard user/go/seccomp/*.go) scripts/kernel-build-flags.sh | $(BUILD)/user
	$(KB) kb_user user/go ./$* $@
$(BUILD)/user/%.o: user/%.asm | $(BUILD)/user
	$(NASM) -f elf64 $< -o $@
$(BUILD)/user/%: $(BUILD)/user/%.o
	$(LD_TARGET) -static -nostdlib -o $@ $<
# C programs: static musl (W9-S06). Debian/Ubuntu: sudo apt install musl-tools.
MUSL_GCC ?= musl-gcc
$(BUILD)/user/%: user/%.c $(BUILD)/uapi/.stamp | $(BUILD)/user
	@command -v $(MUSL_GCC) >/dev/null || { echo "$(MUSL_GCC) not found: install musl-tools (sudo apt install musl-tools) or set MUSL_GCC=..."; exit 1; }
	$(MUSL_GCC) -static -Os -I user/include -isystem $(BUILD)/uapi -o $@ $<
# W61-S03: <drm/drm.h> and the cards' own, beside the headers above (order
# only: an older build/uapi gets the link without everything built again).
$(USER_C:user/%.c=$(BUILD)/user/%): | $(BUILD)/uapi/drm
$(BUILD)/uapi/drm: | $(BUILD)/uapi/.stamp
	ln -s $(UAPI_INCLUDE)/drm $@
# W38-S05: aslrtest is a static PIE, so its code moves too; wxtest-needed
# is wxtest with a .note.burrow.wxneeded section (exempt from W^X).
$(BUILD)/user/aslrtest: user/aslrtest.c $(BUILD)/uapi/.stamp | $(BUILD)/user
	$(MUSL_GCC) -static-pie -fPIE -Os -isystem $(BUILD)/uapi -o $@ $<
$(BUILD)/user/wxtest-needed: $(BUILD)/user/wxtest
	printf 'Burrow\0\0' > $@.note && $(OBJCOPY) --add-section .note.burrow.wxneeded=$@.note --set-section-flags .note.burrow.wxneeded=noload,readonly $< $@ && rm $@.note
# W38-S05: $(call wx_exempt,<program>) adds the same note in place, once
# (node: V8's code space is writable and executable at once).
wx_exempt = grep -qa '\.note\.burrow\.wxneeded' $(1) || { printf 'Burrow\0\0' > $(1).wxnote && \
	$(OBJCOPY) --add-section .note.burrow.wxneeded=$(1).wxnote --set-section-flags .note.burrow.wxneeded=noload,readonly $(1) && rm $(1).wxnote; }
# W38-S04: Burrow's own headers (user/include/burrow/pledge.h).
$(BUILD)/user/pledgetest: user/include/burrow/pledge.h
# W38-S03: Linux's Landlock sample; its <linux/prctl.h> clashes with musl's
# <sys/prctl.h>, so an empty one comes first.
$(BUILD)/user/sandboxer: user/sandboxer.c user/landlock-shim/linux/prctl.h $(BUILD)/uapi/.stamp | $(BUILD)/user
	$(MUSL_GCC) -static -Os -I user/landlock-shim -isystem $(BUILD)/uapi -o $@ $<
# Dynamic linking (W18-S05): user/dyn/ builds with musl-gcc without -static
# against the host's musl, whose loader (its libc.so) goes on the initrd as
# /lib/ld-musl-x86_64.so.1 with the libraries: libgreet.so is linked by
# dynhello, libplug.so opened by it with dlopen.
MUSL_LOADER ?= $(firstword $(wildcard /usr/lib/x86_64-linux-musl/libc.so /usr/x86_64-linux-musl/lib64/libc.so))
DYN_LIBS    := $(BUILD)/user/lib/libgreet.so $(BUILD)/user/lib/libplug.so
$(BUILD)/user/lib/lib%.so: user/dyn/lib%.c | $(BUILD)/user
	mkdir -p $(dir $@) && $(MUSL_GCC) -shared -fPIC -Os -o $@ $<
$(BUILD)/user/dynhello: user/dyn/dynhello.c $(DYN_LIBS)
	$(MUSL_GCC) -Os -o $@ $< -L$(BUILD)/user/lib -lgreet
# Linux UAPI headers (linux/, asm/, asm-generic/) for programs that use the
# device interfaces (fbdev, evdev, W11): links to the host's linux-libc-dev
# (links, not copies: some names differ only in case, which a Windows-backed
# checkout cannot hold), never glibc's own headers, so musl sees only kernel ones.
UAPI_INCLUDE ?= /usr/include
# the asm/ headers: Debian keeps them per architecture, Fedora in /usr/include
UAPI_ASM     ?= $(firstword $(wildcard /usr/include/x86_64-linux-gnu/asm /usr/include/asm))
$(BUILD)/uapi/.stamp: | $(BUILD)
	@test -f $(UAPI_INCLUDE)/linux/fb.h || { echo "no Linux UAPI headers in $(UAPI_INCLUDE): sudo apt install linux-libc-dev"; exit 1; }
	rm -rf $(BUILD)/uapi && mkdir -p $(BUILD)/uapi
	ln -s $(UAPI_INCLUDE)/linux $(UAPI_INCLUDE)/asm-generic $(BUILD)/uapi/
	ln -s $(UAPI_ASM) $(BUILD)/uapi/asm
	touch $@

# The initial file tree (W8): initrd/ plus the user programs in bin/, packed
# as ustar reproducibly (sorted names, owner 0, mtime 0, modes 644/755
# whatever the checkout says), mounted at / by the Go kernel (kernel/fs/tarfs).
INITRD_FILES := $(shell find initrd -type f)
$(BUILD)/initrd.tar: $(INITRD_FILES) $(USER_BINS) $(BUILD)/user/dynhello $(DYN_LIBS) $(BUILD)/os-release scripts/mkinitrd.py | $(BUILD)
	rm -rf $(BUILD)/initrd-root && mkdir -p $(BUILD)/initrd-root/bin $(BUILD)/initrd-root/lib
	cp -R initrd/. $(BUILD)/initrd-root/
	cp $(BUILD)/os-release $(BUILD)/initrd-root/etc/os-release
	cp $(USER_BINS) $(BUILD)/user/dynhello $(BUILD)/initrd-root/bin/
	cp $(MUSL_LOADER) $(BUILD)/initrd-root/lib/ld-musl-x86_64.so.1
	cp $(DYN_LIBS) $(BUILD)/initrd-root/lib/
	python3 scripts/mkinitrd.py $(BUILD)/initrd-root $@  # modes by content (W19-S04)

# busybox (W10-S08): `make busybox` downloads the pinned source release once
# (scripts/busybox.sh, sha256-checked) and builds build/busybox. It goes only
# on build/go-busybox.img, whose initrd is the usual one plus /bin/busybox, so
# go.img and its expect file stay as they are.
busybox: | $(BUILD) $(BUILD)/uapi/.stamp
	MUSL_GCC="$(MUSL_GCC)" scripts/busybox.sh $(BUILD)/busybox
$(BUILD)/initrd-busybox.tar: $(BUILD)/initrd.tar $(BUILD)/busybox
	rm -rf $(BUILD)/initrd-busybox-root && cp -R $(BUILD)/initrd-root $(BUILD)/initrd-busybox-root
	cp $(BUILD)/busybox $(BUILD)/initrd-busybox-root/bin/busybox
	# modes by content (W19-S04); /bin/sh is busybox's ash, a POSIX shell, as
	# programs that run "sh -c" or #!/bin/sh scripts expect (W29-S03: CPython's
	# subprocess, os.system and test scripts); user/sh stays /bin/sh elsewhere
	python3 scripts/mkinitrd.py $(BUILD)/initrd-busybox-root $@ 'bin/sh->busybox'
GO_BUSYBOX_PAYLOADS = -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-busybox.tar
$(BUILD)/go-busybox.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-busybox.tar
	$(MKIMAGE_GO) $(GO_BUSYBOX_PAYLOADS) >/dev/null
$(BUILD)/go-busybox-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd-busybox.tar
	$(call uefi_go_image,go-busybox-uefi,$(GO_BUSYBOX_PAYLOADS))

# Doom (W11): `make doom` downloads doomgeneric (pinned commit) and Freedoom
# (pinned sha256) once (scripts/doom.sh) and builds build/doom-root/doom with
# the Burrow backend, plus freedoom1.wad. The game boots from go-doom.img
# (the usual initrd plus /bin/doom) with the WAD on doom-data.img, a FAT32
# disk mounted at /mnt; go.img and data.img stay as they are.
doom: $(BUILD)/uapi/.stamp
	MUSL_GCC="$(MUSL_GCC)" scripts/doom.sh $(BUILD)/doom-root $(abspath $(BUILD)/uapi)
$(BUILD)/initrd-doom.tar: $(BUILD)/initrd.tar $(BUILD)/doom-root/doom
	rm -rf $(BUILD)/initrd-doom-root && cp -R $(BUILD)/initrd-root $(BUILD)/initrd-doom-root
	cp $(BUILD)/doom-root/doom $(BUILD)/initrd-doom-root/bin/doom
	python3 scripts/mkinitrd.py $(BUILD)/initrd-doom-root $@  # modes by content (W19-S04)
GO_DOOM_PAYLOADS = -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-doom.tar
$(BUILD)/go-doom.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-doom.tar
	$(MKIMAGE_GO) $(GO_DOOM_PAYLOADS) >/dev/null
$(BUILD)/go-doom-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd-doom.tar
	$(call uefi_go_image,go-doom-uefi,$(GO_DOOM_PAYLOADS))
DOOM_DRIVE := -drive file=$(BUILD)/doom-data.img,format=raw,if=ide,index=1,media=disk
$(BUILD)/doom-data.img: $(BUILD)/doom-root/freedoom1.wad $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	rm -rf $(BUILD)/doom-data && mkdir -p $(BUILD)/doom-data
	cp $(BUILD)/doom-root/freedoom1.wad $(BUILD)/doom-data/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label doomdata -size 48 ../$(BUILD)/doom-data

# The data disk (W8): datadisk/ as FAT32, the primary slave, mounted at /mnt.
DATADISK_FILES := $(shell find datadisk -type f)
DATA_DRIVE := -drive file=$(BUILD)/data.img,format=raw,if=ide,index=1,media=disk
$(BUILD)/data.img: $(DATADISK_FILES) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label burrowdata ../datadisk

# An ext2 volume for disk-smoke's hdc (W19-S01), made by the host's mke2fs
# (e2fsprogs), never by kernel/fs/ext2: a file, a symbolic and a hard link.
MKE2FS ?= $(shell command -v mke2fs 2>/dev/null || echo /usr/sbin/mke2fs)
EXT2_DRIVE := -drive file=$(BUILD)/ext2.img,format=raw,if=ide,index=2,media=disk
$(BUILD)/ext2.img: | $(BUILD)
	rm -rf $(BUILD)/ext2-src && mkdir -p $(BUILD)/ext2-src/docs
	echo "Hello from an ext2 volume (made by mke2fs, read by kernel/fs/ext2)." > $(BUILD)/ext2-src/hello.txt
	ln -s hello.txt $(BUILD)/ext2-src/link.txt
	ln $(BUILD)/ext2-src/hello.txt $(BUILD)/ext2-src/docs/hard.txt
	rm -f $@ && $(MKE2FS) -q -F -t ext2 -b 1024 -L BURROWEXT2 -E root_owner=0:0 -d $(BUILD)/ext2-src $@ 4M

# The same boot chain plus the Go kernel and the initrd. Separate from
# disk.img so the nucleus images stay fast (1.7 MiB over ATA PIO costs
# ~1.5 s per boot).
$(BUILD)/go.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar >/dev/null

# One image per ktest suite: the same boot chain plus a "ktest" payload that
# names the in-kernel tests to run (nucleus/ktest.h).
KTEST_SUITES := $(basename $(notdir $(wildcard tests/ktest/*.txt)))

$(BUILD)/ktest-%.img: tests/ktest/%.txt $(BOOT_PARTS)
	$(MKIMAGE_BOOT) -payload ktest=$< >/dev/null

# ---- run / debug ------------------------------------------------------------
run: $(call run_img,disk) $(RUN_FW_DEP)
	$(QEMU) $(call run_common,disk) -serial mon:stdio -display none

debug: $(BUILD)/disk.img
	@echo "QEMU paused. In another terminal: gdb -x scripts/gdbinit"
	$(QEMU) $(QEMU_COMMON) -serial mon:stdio -display none -s -S

# ---- tests ------------------------------------------------------------------
test: test-unit census fat-interop ext2-interop ext4-interop exfat-interop ntfs-interop uefi-interop smoke uefi-smoke go-smoke devices-smoke disk-smoke ports-smoke mem-smoke desk-smoke ports-dl-smoke dev-smoke doom-smoke busybox-smoke scrollback-smoke ext4-smoke powercut-smoke ext4-root-smoke ext4-demo-smoke exfat-smoke ntfs-smoke qt-smoke x11-smoke desktop-smoke net-smoke unix-smoke bash-smoke man-smoke man-demo-smoke bash-tests gnu-smoke bash-demo-smoke audit-smoke audit-ship-smoke audit-demo-smoke time-smoke cron-smoke x11-basics-smoke basics-demo-smoke acpi-smoke vbe-smoke fb-smoke drm-smoke gl-smoke x11-gl-smoke sound-smoke record-smoke headset-smoke webcam-smoke hda-smoke tablet-smoke proc-smoke virtio-smoke nic-smoke usb-net-smoke tether-demo-smoke storage-smoke q35-smoke usb-smoke usb-desktop-smoke q35-full-smoke python-smoke python-net-smoke python-demo-smoke gcc-smoke gcc-pyext-smoke gcc-demo-smoke node-smoke node-net-smoke node-npm-smoke node-demo-smoke gtk-smoke gtk-editor-smoke qt-x11-smoke gtk-demo-smoke geany-smoke fonts-smoke keymap-smoke cache-demo-smoke git-smoke nvim-smoke tmux-smoke btop-smoke qol-demo-smoke strace-smoke util-linux-smoke gdb-smoke core-smoke runtime-groundwork-smoke java-smoke java-net-smoke java-maven-smoke java-swing-smoke java-demo-smoke dotnet-smoke dotnet-net-smoke pwsh-smoke avalonia-smoke dotnet-demo-smoke debug-demo-smoke dev-demo-smoke tls-smoke netconf-smoke loose-ends-demo-smoke ssh-smoke wireguard-smoke remote-smoke print-smoke print-programs-smoke everyday-demo-smoke svc-smoke jail-smoke jail-demo-smoke sdl-smoke sdl-games-smoke mesa-smoke dosbox-smoke scummvm-smoke amiberry-smoke 86box-smoke emu-demo-smoke rdp-smoke rdp-demo-smoke pod-smoke pod-demo-smoke apk-smoke alpine-smoke alpine-demo-smoke alpine-programs-smoke alpine-programs-demo-smoke chat-smoke browser-sound-smoke browser-gl-smoke graphics-demo-smoke call-smoke camera-programs-smoke video-call-smoke webapp-smoke calls-demo-smoke oci-smoke nft-smoke sandbox-demo-smoke golang-smoke self-build-smoke go-kernel-tests rust-smoke rust-build-smoke rust-tests go-demo-smoke browser-smoke unix-desktop-smoke poweroff-smoke reboot-smoke ktest uefi-ktest regress

# E32.F01: make test-par runs make test's boots side by side (tests/parallel.py,
# docs/05-testing/PARALLEL_SUITE.md): the quick serial checks first, then every
# smoke target once on 4 CPUs and once on 1, each in its own folder under
# build/par (OUT, SMOKE_OUT; disks outside it attached snapshot=on, ports from
# PORT_BASE), PAR_JOBS ?= 4 at a time within PAR_VCPUS ?= 12 guest CPUs.
# A job whose inputs (tests/parskip.py) match its last pass is skipped and
# named; FULL=1 runs every job (each wave's end and checkpoints).
test-par: test-unit census fat-interop ext2-interop ext4-interop exfat-interop ntfs-interop uefi-interop
	python3 tests/parallel.py $(if $(FULL),--full)

test-unit: test-c test-go keys-lint man-lint apk-tests

# W58-S02: the manual's pages keep their form (scripts/man-lint.py) and
# broken ones are refused; that every system call has a page is test-go's
# (kernel/proc/manual_test.go)
man-lint:
	python3 scripts/man-lint.py --mandoc $(BUILD)/man/bin/mandoc --pages $(BUILD)/man/pages docs/man
	@python3 tests/regression/man-lint.py
	@python3 tests/regression/man-brand.py
	@python3 scripts/man-examples.py docs/man # W58-S05

# BUG-0033 (W25-S04): no keys file's wait may be satisfied by the echo of the
# line typed just before it (tests/smoke/keyslint.py; sendkeys.py checks its
# own file too); the line that misled W24-S06 must be refused.
keys-lint:
	python3 tests/smoke/keyslint.py tests/smoke/keys/*.keys
	@if python3 tests/smoke/keyslint.py tests/regression/bug0033.keys > /dev/null; then \
		echo "KEYS LINT FAIL: BUG-0033's keys were not refused"; exit 1; fi
	@echo "KEYS LINT PASS (every wait is clear of its typed line's echo; BUG-0033's keys refused)"
	@python3 tests/regression/bug0222.py   # a wait's PANIC/FAIL check stays linear on long lines
	@python3 tests/regression/bug0232.py   # a line bash wraps at 80 columns is its echo
	@python3 tests/regression/bug0239.py   # cache-demo judges a warm run by its disk reads
	@sh tests/regression/bug0241.sh   # rdptestd's log lines whole from every thread
	@bash tests/regression/bug0290.sh   # the interop checks' kernel, with a part of /boot closed
	@python3 tests/regression/bug0259.py   # a script the Makefile runs by its path is executable in git

# Host-testable sources: everything in common/ except serial.c (port I/O),
# plus the pure modules of the loader and the nucleus.
UNIT_SRC := tests/unit/c/test_main.c $(wildcard tests/unit/c/test_*.c) \
	$(filter-out common/serial.c,$(COMMON_C)) \
	loader/manifest.c loader/memmap.c loader/palloc.c \
	loader/image.c loader/elf_load.c loader/vmsetup.c loader/efi/efimap.c loader/efi/gopmode.c loader/efi/edid.c loader/efi/textlog.c \
	nucleus/pmm.c nucleus/regions.c nucleus/go_stack.c nucleus/acpi.c nucleus/fbdesc.c nucleus/lattrace.c nucleus/irqroute.c nucleus/golog.c nucleus/nulog.c nucleus/drclean.c nucleus/smt.c nucleus/chacha.c nucleus/cgsched.c nucleus/slotbits.c
UNIT_SRC := $(sort $(UNIT_SRC))

$(BUILD)/unit_tests: $(UNIT_SRC) $(wildcard tests/unit/c/*.h loader/*.h loader/efi/*.h nucleus/*.h) $(COMMON_H) | $(BUILD)
	$(HOSTCC) -std=c11 -O0 -g -Wall -Wextra -Werror -fno-builtin \
		-fsanitize=address,undefined -Iinclude -Icommon -Iloader -Iloader/efi -Inucleus -Itests/unit/c \
		$(UNIT_SRC) -o $@

test-c: $(BUILD)/unit_tests
	$(BUILD)/unit_tests

test-go:
	cd tools && $(GO) vet ./... && $(GO) test ./...
	cd kernel && $(GO) vet ./... && $(GO) test ./...
	cd user/go && $(GO) vet ./...

# Every expect file must pass on the same boot: older ones guard old markers.
SMOKE_EXPECT := tests/smoke/expect/boot_to_loader.txt tests/smoke/expect/boot_to_nucleus.txt

smoke: $(BUILD)/disk.img
	@for e in $(SMOKE_EXPECT); do SMP=1 QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/disk.img $$e || exit 1; done   # the one-CPU boot

# Boot the Go kernel, type into its console (tests/smoke/keys/) and check its
# markers (tests/smoke/expect/boot_to_go.txt).
go-smoke: $(BUILD)/go.img $(BUILD)/data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/boot_to_go.txt 60 tests/smoke/keys/boot_to_go.keys

# The devices programs use (W11): /dev/fb0 drawn and its pixels read back
# (tests/smoke/expect/devices.screen), /dev/input/event0.
devices-smoke: $(BUILD)/go.img $(BUILD)/data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/devices.txt 60 tests/smoke/keys/devices.keys

# Doom typed into (W11-S05); skips until `make doom` ran.
doom-smoke:
	@if [ -f $(BUILD)/doom-root/doom ]; then $(MAKE) --no-print-directory doom-smoke-run; \
	else echo "DOOM SMOKE SKIP (make doom downloads and builds it)"; fi
# W22-S03: with an AC'97 that QEMU records; the menu's effects and a pistol
# shot in E1M1 must be in the file as separate sounds.
DOOM_WAV   := $(OUT)/doom-smoke.wav
DOOM_SOUND := -audiodev wav,id=snd0,path=$(DOOM_WAV) -device AC97,audiodev=snd0
doom-smoke-run: $(BUILD)/go-doom.img $(BUILD)/doom-data.img
	rm -f $(DOOM_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOOM_DRIVE) $(DOOM_SOUND)" tests/smoke/smoke.sh $(BUILD)/go-doom.img tests/smoke/expect/doom.txt 120 tests/smoke/keys/doom.keys
	python3 tests/smoke/checkwav.py $(DOOM_WAV) sounds 4

# Doom's own benchmark (W11-S06, RISKS R-07): -timedemo demo1 as fast as it
# goes (about 70 s in QEMU, so not part of make test); fails below 20 fps.
doom-bench: $(BUILD)/go-doom.img $(BUILD)/doom-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOOM_DRIVE) -audiodev none,id=snd0 -device AC97,audiodev=snd0" tests/smoke/smoke.sh $(BUILD)/go-doom.img tests/smoke/expect/doom-bench.txt 300 tests/smoke/keys/doom-bench.keys
	@python3 -c 'import re,sys; m=re.search(r"\(([0-9.]+) fps\)", open(sys.argv[1], errors="replace").read()); fps=float(m.group(1)) if m else 0; print("DOOM BENCH %.1f fps (timedemo demo1)" % fps); sys.exit(fps < 20)' $(OUT)/smoke-doom-bench.log

# Disk writes (W13-S03): a kernel argument (disktest=hdb) makes the Go kernel
# overwrite the end of a fresh blank scratch disk, flush and read it back;
# then tests/smoke/checkdisk.py checks the image file on the host, so the
# bytes are known to have reached the disk.
# kargs disktest=<disk>: hdb, or vda on virtio (W23-S04)
DISKTEST_DISK = $(if $(filter virtio,$(DISK_IF)),vda,$(if $(filter ahci,$(DISK_IF)),sda,$(if $(filter nvme,$(DISK_IF)),nvme0n1,$(if $(filter usb,$(DISK_IF)),uba,hdb))))
$(BUILD)/go-disktest-%.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar
	echo disktest=$* > $(BUILD)/kargs-disktest-$*.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar \
		-payload kargs=$(BUILD)/kargs-disktest-$*.txt >/dev/null
# 120 s, not 60 (W27-S04): on one CPU permtest's ext2 commits over USB
# mass storage take 65 s (AHCI 53 s); the markers are the assertion, this is
# only the hang guard.
disk-smoke: $(BUILD)/go-disktest-$(DISKTEST_DISK).img $(BUILD)/ext2.img $(BUILD)/user/permtest $(BUILD)/user/linktest $(call xp,tests/smoke/expect/disk.txt)
	rm -f $(OUT)/scratch.img && truncate -s 1M $(OUT)/scratch.img
	cp $(BUILD)/ext2.img $(OUT)/ext2-test.img   # E32.F01: a fresh copy each run, build/ext2.img unchanged
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/scratch.img,1) $(call data_drive,$(OUT)/ext2-test.img,2)" \
		tests/smoke/smoke.sh $(BUILD)/go-disktest-$(DISKTEST_DISK).img $(call xp,tests/smoke/expect/disk.txt) 120 tests/smoke/keys/disk.keys
	python3 tests/smoke/checkdisk.py $(OUT)/scratch.img 64
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/ext2-test.img >/dev/null \
		&& echo "EXT2 DISK PASS (e2fsck after permtest and linktest wrote to it)" \
		|| { echo "EXT2 DISK FAIL: e2fsck rejects $(OUT)/ext2-test.img"; exit 1; }

# Ported and multi-threaded programs (W12): threads (musl pthreads), more to come.
# Memory (W14-S01): on a 2 GiB guest, 1.5 GiB touched and checked, then a
# program killed for running out of memory, and the memory back afterwards.
# 480 s, not 300 (W21-S02): on four CPUs memtest's 1.5 GiB takes 63-84 s
# (56 s on one), and the run sat at the old limit; syslat's 500 us budget is
# the assertion, this is only the hang guard.
mem-smoke: $(BUILD)/go.img $(BUILD)/data.img
	MEM=2G QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/mem.txt 480 tests/smoke/keys/mem.keys
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory mem-smoke-cache; else echo "MEM CACHE SMOKE SKIP (make busybox)"; fi
# W33-S04: mem-smoke's second boot: a 1 GiB guest fills its page cache from
# a 900 MB file on an empty ext2 scratch disk, then memtest takes 700 MiB and
# memtest oom runs out, the cache giving way each time
# (tests/smoke/keys/mem-cache.keys, expect/mem-cache.txt); e2fsck after.
mem-smoke-cache: $(BUILD)/go-busybox.img scripts/mkext2.py
	rm -rf $(OUT)/mem-cache-empty && mkdir -p $(OUT)/mem-cache-empty
	python3 scripts/mkext2.py $(OUT)/mem-cache-empty MEMCACHE $(OUT)/mem-cache.img 1G >/dev/null
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(call virtio_drive,$(OUT)/mem-cache.img)" \
		tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/mem-cache.txt 480 tests/smoke/keys/mem-cache.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/mem-cache.img >/dev/null \
		&& echo "MEM CACHE DISK PASS (e2fsck after a 900 MB file and two memtests)" \
		|| { echo "MEM CACHE DISK FAIL: e2fsck rejects $(OUT)/mem-cache.img"; exit 1; }

# The M14 demo (W14-S08): start-up calls, file mappings, sockets, the mouse,
# and paint taking the screen (KD_GRAPHICS, K_OFF) and giving it back, also
# after a crash; pixels checked by tests/smoke/expect/desk.screen.
desk-smoke: $(BUILD)/go.img $(BUILD)/data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/desk.txt 120 tests/smoke/keys/desk.keys

ports-smoke: $(BUILD)/go.img $(BUILD)/data.img $(BUILD)/user/startup $(BUILD)/user/socktest $(BUILD)/user/socknames $(BUILD)/user/ptytest $(BUILD)/user/sessiontest $(BUILD)/user/nettest $(BUILD)/user/forkbench $(BUILD)/user/shmtest $(BUILD)/user/dynhello $(BUILD)/user/credtest $(BUILD)/user/permtest $(BUILD)/user/linktest $(BUILD)/user/waitstress $(BUILD)/user/spawntest $(BUILD)/user/proctest $(BUILD)/user/vdsotest $(BUILD)/user/randtest $(BUILD)/user/audittest $(BUILD)/user/auditctl $(BUILD)/user/captest $(BUILD)/user/seccomptest $(BUILD)/user/scload $(BUILD)/user/landlocktest $(BUILD)/user/sandboxer $(BUILD)/user/pledgetest $(BUILD)/user/aslrtest $(BUILD)/user/wxtest-needed $(BUILD)/user/mounttest $(BUILD)/user/nstest $(BUILD)/user/pidnstest $(BUILD)/user/cgtest $(BUILD)/user/cputest $(BUILD)/user/netnstest $(BUILD)/user/padtest $(BUILD)/user/xattrtest $(BUILD)/user/overlaytest $(BUILD)/user/usernstest $(BUILD)/user/flocktest $(BUILD)/user/rtpatterns $(BUILD)/user/rtmemory $(BUILD)/user/rtsystem $(BUILD)/user/burrowfetch $(BUILD)/user/alpinegaps $(BUILD)/user/alpinegaps2 $(BUILD)/user/touchtest $(BUILD)/user/futextest
	$(BUILD)/user/startup > $(OUT)/startup-linux.log  # W14-S03: Linux answers alike
	$(BUILD)/user/socktest > $(OUT)/socktest-linux.log  # W14-S06
	$(BUILD)/user/socknames > $(OUT)/socknames-linux.log  # W14-S07
	$(BUILD)/user/ptytest > $(OUT)/ptytest-linux.log  # W16-S03
	$(BUILD)/user/sessiontest > $(OUT)/sessiontest-linux.log  # W59-S02: who hears of a session's end, as on Linux
	$(BUILD)/user/nettest > $(OUT)/nettest-linux.log  # W17-S03
	$(BUILD)/user/forkbench > $(OUT)/forkbench-linux.log  # W18-S01
	$(BUILD)/user/shmtest > $(OUT)/shmtest-linux.log  # W18-S03
	LD_LIBRARY_PATH=$(BUILD)/user/lib $(BUILD)/user/dynhello > $(OUT)/dynhello-linux.log  # W18-S05
	$(BUILD)/user/linktest /tmp/linktest-linux$(TMP_TAG) > $(OUT)/linktest-linux.log  # W19-S05 (an absolute directory)
	$(BUILD)/user/waitstress 100 > $(OUT)/waitstress-linux.log  # W20-S01
	$(BUILD)/user/spawntest > $(OUT)/spawntest-linux.log  # BUG-0028: the host's Linux agrees
	$(BUILD)/user/proctest a b > $(OUT)/proctest-linux.log  # W23-S01: /proc reads alike
	$(BUILD)/user/vdsotest > $(OUT)/vdsotest-linux.log  # W25-S02: the host's vDSO passes too
	$(BUILD)/user/randtest > $(OUT)/randtest-linux.log  # W37-S01
	$(BUILD)/user/flocktest /tmp > $(OUT)/flocktest-linux.log  # W43-S02: Linux keeps flock locks alike
	$(BUILD)/user/rtpatterns /tmp > $(OUT)/rtpatterns-linux.log  # W44-S01: Linux reports the faults alike
	$(BUILD)/user/rtmemory > $(OUT)/rtmemory-linux.log  # W44-S03: membarrier, reservations, the double mapping, safepoints alike
	$(BUILD)/user/rtsystem > $(OUT)/rtsystem-linux.log  # W44-S04: the CPUs, caches, getcpu, cgroups and signals as runtimes read them
	$(BUILD)/user/burrowfetch --check > $(OUT)/burrowfetch-linux.log  # W51-S03: its fields as uname, sysinfo and sysconf say
	rm -rf /tmp/alpinegaps-linux$(TMP_TAG) && $(BUILD)/user/alpinegaps /tmp/alpinegaps-linux$(TMP_TAG) > $(OUT)/alpinegaps-linux.log  # W52-S02: the calls Alpine's programs need, as Linux answers (RWF_NOAPPEND skipped before 6.9)
	$(BUILD)/user/touchtest > $(OUT)/touchtest-linux.log  # W55-S02: first touches beside munmap, mprotect and fork, as on Linux
	$(BUILD)/user/futextest > $(OUT)/futextest-linux.log  # W55-S03: futex answers and errors, no wake lost, as on Linux
	$(BUILD)/user/alpinegaps2 > $(OUT)/alpinegaps2-linux.log  # W53-S01: mlock, VmLck, RLIMIT_MEMLOCK and the files W53's programs read, as Linux answers
	rm -rf /tmp/xattrtest-linux$(TMP_TAG) && $(BUILD)/user/xattrtest /tmp/xattrtest-linux$(TMP_TAG) > $(OUT)/xattrtest-linux.log  # W41-S02 (a tmpfs without user attributes says so and passes)
	unshare -rm $(BUILD)/user/overlaytest /tmp/overlaytest-linux$(TMP_TAG) > $(OUT)/overlaytest-linux.log  # W41-S03: an unprivileged overlay (userxattr), Linux 5.11+
	rm -rf /tmp/usernstest-linux$(TMP_TAG) && $(BUILD)/user/usernstest /tmp/usernstest-linux$(TMP_TAG) > $(OUT)/usernstest-linux.log  # W41-S08: the same cases as a user on Linux (as root it becomes uid 1000 first)
	@# W41-S04: mounttest's propagation cases need no real root: in a user namespace on any host (the W39 cases that do are checked above when root)
	rm -rf /var/tmp/mounttest-userns$(TMP_TAG) && unshare -rm --propagation private $(BUILD)/user/mounttest /var/tmp/mounttest-userns$(TMP_TAG) > $(OUT)/mounttest-userns.log; \
		for c in shared slave unbindable unshare; do grep -qx "mounttest: $$c ok" $(OUT)/mounttest-userns.log || { echo "MOUNTTEST USERNS FAIL: $$c"; exit 1; }; done; \
		rm -rf /var/tmp/mounttest-userns$(TMP_TAG)
	$(BUILD)/user/scload -profile initrd/etc/seccomp/docker-default.json -probe > $(OUT)/scload-linux.log  # W38-S02: the compiler and Linux agree
	$(BUILD)/user/aslrtest > $(OUT)/aslrtest-linux.log  # W38-S05: Linux randomizes alike
	$(BUILD)/user/wxtest $(BUILD)/user/wxtest-needed > $(OUT)/wxtest-linux.log  # W38-S05: no W^X there, its cases skipped
	rm -rf /tmp/landlocktest-linux$(TMP_TAG) && mkdir -p /tmp/landlocktest-linux$(TMP_TAG) && $(BUILD)/user/landlocktest /tmp/landlocktest-linux$(TMP_TAG) $(abspath $(BUILD)/user/sandboxer) > $(OUT)/landlocktest-linux.log 		|| { grep -q 'abi FAIL' $(OUT)/landlocktest-linux.log && echo "LANDLOCKTEST LINUX SKIP (no Landlock)"; }  # W38-S03; cases past the host's ABI are skipped
	@# W19-S03, S04: credtest and permtest need root on Linux (and a disk without nosuid for --exec)
	@# W38-S01: captest too, its set-user-id copy in /var/tmp (not nosuid on WSL)
	@# W39-S01: mounttest in a mount namespace of its own (unshare -m), in /var/tmp for its set-user-id copy; W39-S02: nstest too; W39-S03: pidnstest; W39-S04: cgtest (in the host's /sys/fs/cgroup/cgtest); W39-S05: cputest; W39-S06: netnstest in a network namespace of its own (unshare -n); W40-S03: padtest over uinput, with devtmpfs's nodes in a mount namespace of its own (WSL has no udev, and no joydev: PADTEST_NO_JS)
	@if [ "$$(id -u)" = 0 ]; then $(BUILD)/user/credtest --exec > $(OUT)/credtest-linux.log; \
		$(BUILD)/user/permtest /tmp/permtest-linux$(TMP_TAG) > $(OUT)/permtest-linux.log; \
		mkdir -p /var/tmp/captest$(TMP_TAG) && $(BUILD)/user/captest /var/tmp/captest$(TMP_TAG) > $(OUT)/captest-linux.log; \
		$(BUILD)/user/seccomptest > $(OUT)/seccomptest-linux.log; \
		rm -rf /var/tmp/mounttest$(TMP_TAG) && mkdir -p /var/tmp/mounttest$(TMP_TAG) && unshare -m --propagation private $(BUILD)/user/mounttest /var/tmp/mounttest$(TMP_TAG) > $(OUT)/mounttest-linux.log; \
		rm -rf /var/tmp/nstest$(TMP_TAG) && unshare -m --propagation private $(BUILD)/user/nstest /var/tmp/nstest$(TMP_TAG) > $(OUT)/nstest-linux.log; \
		unshare -m --propagation private $(BUILD)/user/pidnstest > $(OUT)/pidnstest-linux.log; \
		$(BUILD)/user/cgtest > $(OUT)/cgtest-linux.log; \
		$(BUILD)/user/cputest > $(OUT)/cputest-linux.log; \
		unshare -n $(BUILD)/user/netnstest > $(OUT)/netnstest-linux.log; \
		unshare -m sh -c '{ mount -t devtmpfs devtmpfs /dev 2>/dev/null || grep -q " /dev devtmpfs " /proc/self/mounts; } && env $$(test -d /sys/module/joydev || echo PADTEST_NO_JS=1) $(BUILD)/user/padtest' > $(OUT)/padtest-linux.log; \
	elif sudo -n true 2>/dev/null; then sudo -n $(BUILD)/user/credtest --exec > $(OUT)/credtest-linux.log; \
		sudo -n $(BUILD)/user/permtest /tmp/permtest-linux$(TMP_TAG) > $(OUT)/permtest-linux.log; \
		sudo -n mkdir -p /var/tmp/captest$(TMP_TAG) && sudo -n $(BUILD)/user/captest /var/tmp/captest$(TMP_TAG) > $(OUT)/captest-linux.log; \
		sudo -n $(BUILD)/user/seccomptest > $(OUT)/seccomptest-linux.log; \
		sudo -n rm -rf /var/tmp/mounttest$(TMP_TAG) && sudo -n mkdir -p /var/tmp/mounttest$(TMP_TAG) && sudo -n unshare -m --propagation private $(BUILD)/user/mounttest /var/tmp/mounttest$(TMP_TAG) > $(OUT)/mounttest-linux.log; \
		sudo -n rm -rf /var/tmp/nstest$(TMP_TAG) && sudo -n unshare -m --propagation private $(BUILD)/user/nstest /var/tmp/nstest$(TMP_TAG) > $(OUT)/nstest-linux.log; \
		sudo -n unshare -m --propagation private $(BUILD)/user/pidnstest > $(OUT)/pidnstest-linux.log; \
		sudo -n $(BUILD)/user/cgtest > $(OUT)/cgtest-linux.log; \
		sudo -n $(BUILD)/user/cputest > $(OUT)/cputest-linux.log; \
		sudo -n unshare -n $(BUILD)/user/netnstest > $(OUT)/netnstest-linux.log; \
		sudo -n unshare -m sh -c '{ mount -t devtmpfs devtmpfs /dev 2>/dev/null || grep -q " /dev devtmpfs " /proc/self/mounts; } && env $$(test -d /sys/module/joydev || echo PADTEST_NO_JS=1) $(BUILD)/user/padtest' > $(OUT)/padtest-linux.log; \
	else echo "CREDTEST PERMTEST CAPTEST SECCOMPTEST MOUNTTEST NSTEST PIDNSTEST CGTEST CPUTEST NETNSTEST PADTEST LINUX SKIP (need root or sudo -n)"; fi
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/ports.txt 180 tests/smoke/keys/ports.keys

# The X11 desktop (W16-S01): `make x11` fetches the X libraries, TinyX, dwm,
# st and dmenu once (scripts/x11.sh, sha256-pinned, ~/.cache/burrow-x11) and
# builds them static for musl into build/x11-root (bin/, fonts/, etc/fonts:
# the tree for /opt/x11; needs make ports). `make x11-census` runs the X
# programs against the host's Xvfb (xvfb, xdotool) and takes their census.
# Neither is in make test.
x11: | $(BUILD)
	scripts/x11.sh $(BUILD)/x11-root
x11-census: $(BUILD)/busybox
	tests/regression/x11-linux.sh $(BUILD) census
# W32-S01: `make xorg` adds Xorg 21.1 to the X tree (scripts/xorg.sh,
# pinned in ~/.cache/burrow-gtk; needs make x11 gcc python): the server
# with xf86-video-fbdev and xf86-input-evdev, xkbcomp and xkeyboard-config,
# etc/X11/xorg.conf; startx runs it in place of Xfbdev once it is there.
xorg: | $(BUILD)
	scripts/xorg.sh $(BUILD)/x11-root
# The X disk (W16-S02): build/x11-root as FAT32, label X11DATA, mounted at
# /opt/x11 (x11.env joins every program's environment). x11-smoke boots
# go-dev.img (busybox, for the shell that starts the server) with it. Doom in
# a window (W16-S05) joins the disk once `make doom` has unpacked the engine
# and the WAD: scripts/x11-doom.sh, /opt/x11/bin/doom, /opt/x11/share/doom.
X11_DRIVE := -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk
X11_DOOM := $(if $(wildcard $(BUILD)/doom-root/freedoom1.wad),$(BUILD)/x11-root/bin/doom)
X11_XORG := $(wildcard $(BUILD)/x11-root/bin/Xorg user/x11/xorg/xorg.conf)
$(BUILD)/x11-root/bin/doom: user/x11/doom/doomgeneric_x11.c user/doom/i_burrowsound.c scripts/x11-doom.sh scripts/doom-engine.sh $(BUILD)/doom-root/doom $(BUILD)/doom-root/freedoom1.wad $(BUILD)/x11-root/bin/Xfbdev
	scripts/x11-doom.sh $(BUILD)/x11-root $(BUILD)/doom-root/freedoom1.wad
# W56-S01: the Noto fonts (scripts/noto.sh; make x11 and make qt copy them,
# make fonts adds them to trees already built), and a disk with room for them
# and, with NOTO_CJK=1, Chinese, Japanese and Korean.
X11_NOTO := $(BUILD)/x11-root/fonts/noto/NotoColorEmoji.ttf
$(X11_NOTO): scripts/noto.sh scripts/noto.lock $(BUILD)/x11-root/bin/Xfbdev
	scripts/noto.sh $(dir $@) && touch $@
X11_DATA_SIZE ?= $(if $(filter 1,$(NOTO_CJK))$(wildcard $(BUILD)/x11-root/fonts/noto/NotoSansCJK-Regular.otf),160,128)
fonts:
	scripts/noto.sh $(if $(wildcard $(BUILD)/x11-root/bin),$(BUILD)/x11-root/fonts/noto) $(if $(wildcard $(BUILD)/qt-root/bin),$(BUILD)/qt-root/fonts)
$(BUILD)/x11-data.img: $(wildcard $(BUILD)/x11-root/share/man/mandoc.db) $(BUILD)/x11-root/bin/Xfbdev $(X11_NOTO) $(X11_DOOM) $(X11_XORG) user/x11/fonts.conf user/x11/noto.conf user/x11/x11.env user/x11/X user/x11/startx user/x11/xinitrc $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	cp user/x11/x11.env $(BUILD)/x11-root/x11.env
	cp user/x11/fonts.conf user/x11/noto.conf $(BUILD)/x11-root/etc/fonts/
	cp user/x11/startx $(BUILD)/x11-root/bin/startx && chmod 755 $(BUILD)/x11-root/bin/startx
	cp user/x11/X $(BUILD)/x11-root/bin/X && chmod 755 $(BUILD)/x11-root/bin/X
	cp user/x11/xinitrc $(BUILD)/x11-root/etc/xinitrc
	$(if $(wildcard $(BUILD)/x11-root/bin/Xorg),cp user/x11/xorg/xorg.conf $(BUILD)/x11-root/etc/X11/xorg.conf)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label x11data -size $(X11_DATA_SIZE) ../$(BUILD)/x11-root
x11-smoke:
	@if [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ] && [ -f $(BUILD)/doom-root/freedoom1.wad ]; then \
		$(MAKE) --no-print-directory x11-smoke-run; else echo "X11 SMOKE SKIP (make x11 xorg busybox ports doom)"; fi
# W32-S01: a second boot, user/x11/xi2test: XKB's keymap and XInput 2's
# devices, keys and a click through XInput 2 (tests/smoke/keys/xi2.keys).
x11-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/x11.txt 360 tests/smoke/keys/x11.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/xi2.txt 120 tests/smoke/keys/xi2.keys
# The desktop (W16-S06): run-dev's image and home disk with the X disk on
# the secondary channel (hdc): `run /opt/x11/bin/startx` at the console.
# desktop-smoke: two boots on a fresh test home (never $(HOME_IMG)): startx
# runs workbench/.xinitrc, two terminals, vi saves a file in one, Doom from
# dmenu, quit, the console back; the second boot finds the file and the
# session script untouched, then fsck.fat checks the disk.
X11_DRIVE_HDC := -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=2,media=disk
run-desktop: $(call run_img,go-dev) $(RUN_FW_DEP) $(HOME_IMG) $(BUILD)/x11-data.img
	$(QEMU) $(call run_common,go-dev) -m $(RUN_MEM) \
		$(call run_drive,$(HOME_IMG),1) $(call run_drive,$(BUILD)/x11-data.img,2) -serial mon:stdio -display $(DEV_DISPLAY)
desktop-smoke:
	@if [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ] && [ -f $(BUILD)/doom-root/freedoom1.wad ] && \
		[ -f $(BUILD)/net-root/bin/dropbear ] && command -v ssh >/dev/null; then \
		$(MAKE) --no-print-directory desktop-smoke-run; else echo "DESKTOP SMOKE SKIP (make x11 busybox ports doom net-ports, and an ssh client)"; fi
# W22-S06 (M22): the first boot with the tablet (a click by absolute
# position moves dwm's focus) and an AC'97 recording Doom's menu sounds.
# W24-S06 (M24): and the NETDATA disk on hdd with QEMU's user network: the
# host logs in over ssh while the desktop runs (tests/smoke/desktop-ssh.sh).
DESKTOP_WAV := $(OUT)/desktop-smoke.wav
DESKTOP_SOUND := -audiodev wav,id=snd0,path=$(DESKTOP_WAV) -device AC97,audiodev=snd0
desktop-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/net-data.img $(call xp,tests/smoke/expect/desktop-1.txt) $(call xp,tests/smoke/expect/desktop-2.txt)
	rm -f $(OUT)/home-desktop.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-desktop.img -label burrowhome -size 64 ../workbench
	rm -f $(DESKTOP_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-desktop.img,1) $(call data_drive,$(BUILD)/x11-data.img,2) $(call data_drive,$(BUILD)/net-data.img,3) $(TABLET_DEV) $(DESKTOP_SOUND)" \
		tests/smoke/desktop-ssh.sh $(BUILD) $(call xp,tests/smoke/expect/desktop-1.txt) tests/smoke/keys/desktop-1.keys 420
	python3 tests/smoke/checkwav.py $(DESKTOP_WAV) sounds 3
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-desktop.img,1) $(call data_drive,$(BUILD)/x11-data.img,2)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/desktop-2.txt) 90 tests/smoke/keys/desktop-2.keys
	@if command -v fsck.fat >/dev/null; then fsck.fat -n $(OUT)/home-desktop.img >/dev/null && echo "DESKTOP HOME PASS (fsck.fat after a desktop session)"; \
	else echo "DESKTOP HOME SKIP (no fsck.fat)"; fi
# How fast the desktop is (W16-S05): user/x11/xbench times the server's
# first frame, st, and Doom's timedemo in X against the fbdev one, all in
# one boot; tests/smoke/x11-budgets.py checks the numbers. Not in make test.
x11-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/x11-bench.txt 400 tests/smoke/keys/x11-bench.keys
	python3 tests/smoke/x11-budgets.py $(OUT)/smoke-x11-bench.log

# Qt (W15-S01): `make qt` fetches qtbase 6.12.0 and the DejaVu fonts once
# (scripts/qt.sh, sha256-pinned, ~/.cache/burrow-qt), builds Qt for the host
# and statically for Burrow with the ports' musl toolchain, then user/qt into
# build/qt-root (bin/, fonts/). The first build takes a long while; neither
# target is in make test. `make qt-census` runs the Qt programs under strace
# on the host and compares with tests/regression/census-qt.txt.
qt: | $(BUILD)
	scripts/qt.sh $(BUILD)/qt-root
qt-census:
	tests/regression/census-qt.sh $(BUILD)

# The Qt data disk (W15-S02): build/qt-root as FAT32, label QTDATA, the
# primary slave, mounted at /opt/qt (qt.env joins every program's
# environment). qt-smoke runs on go.img with it; it skips without make qt.
QT_DRIVE := -drive file=$(BUILD)/qt-data.img,format=raw,if=ide,index=1,media=disk
QT_NOTO := $(BUILD)/qt-root/fonts/NotoColorEmoji.ttf
$(QT_NOTO): scripts/noto.sh scripts/noto.lock $(BUILD)/qt-root/bin/qthello
	scripts/noto.sh $(dir $@) && touch $@
$(BUILD)/qt-data.img: $(BUILD)/qt-root/bin/qthello $(QT_NOTO) user/qt/qt.env $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	cp user/qt/qt.env $(BUILD)/qt-root/qt.env
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label qtdata -size 160 ../$(BUILD)/qt-root
# qt-bench (W15-S05; not in make test, like doom-bench): qtbench started by
# stopwatch on the Qt disk, and its numbers against the budgets in
# tests/smoke/qt-budgets.py (the first frame, a repaint, memory, idle wakes).
qt-bench: $(BUILD)/go.img $(BUILD)/qt-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(QT_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/qt-bench.txt 180 tests/smoke/keys/qt-bench.keys
	python3 tests/smoke/qt-budgets.py $(OUT)/smoke-qt-bench.log
qt-smoke:
	@if [ -f $(BUILD)/qt-root/bin/qthello ]; then $(MAKE) --no-print-directory qt-smoke-run; \
	else echo "QT SMOKE SKIP (make qt builds Qt)"; fi
qt-smoke-run: $(BUILD)/go.img $(BUILD)/qt-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(QT_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/qt.txt 120 tests/smoke/keys/qt.keys
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory qtpad-smoke; \
	else echo "QTPAD SMOKE SKIP (make busybox ports builds the workbench)"; fi
# qtpad on the workbench (W15-S06): go-dev.img with a fresh home disk on hdb
# and the Qt disk on the secondary channel (hdc); edit, save, build with tcc;
# a second boot finds the edit.
QT_DRIVE_HDC := -drive file=$(BUILD)/qt-data.img,format=raw,if=ide,index=2,media=disk
qtpad-smoke: $(BUILD)/go-dev.img $(BUILD)/qt-data.img
	rm -f $(OUT)/home-qtpad.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-qtpad.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="-drive file=$(OUT)/home-qtpad.img,format=raw,if=ide,index=1,media=disk $(QT_DRIVE_HDC)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/qtpad-1.txt 150 tests/smoke/keys/qtpad-1.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="-drive file=$(OUT)/home-qtpad.img,format=raw,if=ide,index=1,media=disk $(QT_DRIVE_HDC)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/qtpad-2.txt 120 tests/smoke/keys/qtpad-2.keys
	@if command -v fsck.fat >/dev/null; then fsck.fat -n $(OUT)/home-qtpad.img >/dev/null && echo "QTPAD HOME PASS (fsck.fat after qtpad saved)"; \
	else echo "QTPAD HOME SKIP (no fsck.fat)"; fi
# The Qt workbench in a QEMU window (W15-S06): run-dev's image and home disk,
# with the Qt disk at /opt/qt: run /opt/qt/bin/qtpad /home/hello.c
run-qt: $(call run_img,go-dev) $(RUN_FW_DEP) $(HOME_IMG) $(BUILD)/qt-data.img
	$(QEMU) $(call run_common,go-dev) -m $(RUN_MEM) \
		$(call run_drive,$(HOME_IMG),1) $(call run_drive,$(BUILD)/qt-data.img,2) -serial mon:stdio -display $(DEV_DISPLAY)

# Downloaded ports (W12-S04..S06): `make ports` fetches Lua, TinyCC and a
# musl C++ cross toolchain once (scripts/ports.sh, sha256-pinned) and builds
# build/ports-root, a tree like the target's (/bin/lua, /bin/cxxtest,
# /bin/tcc, a C library in /usr). It ships only on go-ports.img.
ports: | $(BUILD)
	scripts/ports.sh $(BUILD)/ports-root
$(BUILD)/initrd-ports.tar: $(BUILD)/initrd.tar $(BUILD)/ports-root/bin/lua
	rm -rf $(BUILD)/initrd-ports-root && cp -R $(BUILD)/initrd-root $(BUILD)/initrd-ports-root
	cp -R $(BUILD)/ports-root/. $(BUILD)/initrd-ports-root/
	python3 scripts/mkinitrd.py $(BUILD)/initrd-ports-root $@  # modes by content (W19-S04)
$(BUILD)/go-ports.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-ports.tar
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-ports.tar >/dev/null
ports-dl-smoke:
	@if [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory ports-dl-smoke-run; \
	else echo "PORTS SMOKE SKIP (make ports downloads and builds Lua, C++ and TinyCC)"; fi
ports-dl-smoke-run: $(BUILD)/go-ports.img $(BUILD)/data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-ports.img tests/smoke/expect/ports-dl.txt 90 tests/smoke/keys/ports-dl.keys

# The workbench (W13-S05): busybox (sh, vi), Lua and TinyCC on one image,
# and a home disk that persists. $(HOME_IMG) (repository root, git-ignored)
# is made once from workbench/ with the label BURROWHOME, which the kernel
# mounts at /home; make never rebuilds it: delete it to start again.
# Needs `make busybox ports` first.
HOME_IMG    ?= burrow-home.img
DEV_DISPLAY ?= gtk
$(HOME_IMG):
	cd kernel && $(GO) run ./cmd/mkfat -o $(abspath $@) -label burrowhome -size 64 ../workbench
$(BUILD)/initrd-dev.tar: $(BUILD)/initrd.tar $(BUILD)/busybox $(BUILD)/ports-root/bin/lua
	rm -rf $(BUILD)/initrd-dev-root && cp -R $(BUILD)/initrd-root $(BUILD)/initrd-dev-root
	cp $(BUILD)/busybox $(BUILD)/initrd-dev-root/bin/busybox
	cp -R $(BUILD)/ports-root/. $(BUILD)/initrd-dev-root/
	python3 scripts/mkinitrd.py $(BUILD)/initrd-dev-root $@  # modes by content (W19-S04)
GO_DEV_PAYLOADS = -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-dev.tar
$(BUILD)/go-dev.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-dev.tar
	$(MKIMAGE_GO) $(GO_DEV_PAYLOADS) >/dev/null
$(BUILD)/go-dev-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd-dev.tar
	$(call uefi_go_image,go-dev-uefi,$(GO_DEV_PAYLOADS))
run-dev: $(call run_img,go-dev) $(RUN_FW_DEP) $(HOME_IMG)
	$(QEMU) $(call run_common,go-dev) -m $(RUN_MEM) \
		$(call run_drive,$(HOME_IMG),1) -serial mon:stdio -display $(DEV_DISPLAY)

# A multi-user Unix (W19-S06): go-unix.img's kargs say "login", so the
# kernel runs /bin/login before the console; the root disk (scripts/mkroot.py:
# busybox, /etc with root and burrow, label BURROWROOT) takes the initrd's
# place at /. make unix-smoke types the M19 demo over two boots on a fresh
# copy, then checks the disk; make run-unix boots $(ROOT_IMG) (repository
# root, git-ignored, made once: delete it to start again).
ROOT_IMG ?= burrow-root.img
# W30-S02: every root has musl's loader in /lib (the ext2 root hides the
# initrd's), so dynamic programs built on Burrow run there
ROOT_LIB := $(BUILD)/root-lib/lib/ld-musl-x86_64.so.1
$(ROOT_LIB): $(BUILD)/initrd.tar
	mkdir -p $(dir $@) && cp $(BUILD)/initrd-root/lib/ld-musl-x86_64.so.1 $@
# W37-S04: auditctl on every ext2 root (the initrd's /bin is hidden under it)
ROOT_AUDITCTL := $(BUILD)/root-lib/bin/auditctl
$(ROOT_AUDITCTL): $(BUILD)/user/auditctl
	mkdir -p $(dir $@) && cp $< $@
# W37-S05: auditshipd too, built from user/go/root (not the initrd's /bin)
ROOT_AUDITSHIPD := $(BUILD)/root-lib/bin/auditshipd
$(ROOT_AUDITSHIPD): $(wildcard user/go/root/auditshipd/*.go) user/go/go.mod
	mkdir -p $(dir $@) && $(KB) kb_user user/go ./root/auditshipd $@
# W38-S06: svc, the service supervisor (kargs svc starts it), and its
# services' files in /etc/svc
ROOT_SVC := $(BUILD)/root-lib/bin/svc
ROOT_SVC_CONFS := $(patsubst user/go/root/svc/etc/%,$(BUILD)/root-lib/etc/svc/%,$(wildcard user/go/root/svc/etc/*.conf))
$(ROOT_SVC): $(wildcard user/go/root/svc/*.go) user/go/go.mod
	mkdir -p $(dir $@) && $(KB) kb_user user/go ./root/svc $@
$(BUILD)/root-lib/etc/svc/%.conf: user/go/root/svc/etc/%.conf
	mkdir -p $(dir $@) && cp $< $@
# W39-S07: jail, which runs a command in a jail of its own
ROOT_JAIL := $(BUILD)/root-lib/bin/jail
$(ROOT_JAIL): $(wildcard user/go/root/jail/*.go) user/go/go.mod
	mkdir -p $(dir $@) && $(KB) kb_user user/go ./root/jail $@
# W41-S01: burrow-oci, Burrow's OCI runtime (user/go/root/burrow-oci), on every ext2 root as /bin/burrow-oci
ROOT_BURROWOCI := $(BUILD)/root-lib/bin/burrow-oci
$(ROOT_BURROWOCI): $(wildcard user/go/root/burrow-oci/*.go user/go/root/burrow-oci/spec/*.go user/go/seccomp/*.go) user/go/go.mod
	mkdir -p $(dir $@) && $(KB) kb_user user/go ./root/burrow-oci $@
# W41-S08: newuidmap and newgidmap (shadow-utils 4.16, scripts/shadow.sh) on every ext2 root, set-user-id root
# W52-S03: burrow-oci-enter (user/oci-enter.c), how burrow-oci exec joins a container's user namespace
ROOT_OCIENTER := $(BUILD)/root-lib/bin/burrow-oci-enter
$(ROOT_OCIENTER): $(BUILD)/user/oci-enter
	mkdir -p $(dir $@) && cp $< $@
ROOT_NEWIDMAP := $(BUILD)/root-lib/bin/newuidmap $(BUILD)/root-lib/bin/newgidmap
$(BUILD)/shadow/newuidmap: scripts/shadow.sh
	bash scripts/shadow.sh $(BUILD)/shadow
$(BUILD)/shadow/newgidmap: $(BUILD)/shadow/newuidmap
$(BUILD)/root-lib/bin/new%map: $(BUILD)/shadow/new%map
	mkdir -p $(dir $@) && cp $< $@
# W46-S01: bash 5.3 static (scripts/bash.sh) on every ext2 root as /bin/bash,
# burrow's login shell (mkroot.py), with the terminfo entries its readline
# reads in /usr/share/terminfo; /bin/sh stays busybox ash
$(BUILD)/bash/bash: scripts/bash.sh
	bash scripts/bash.sh $(BUILD)/bash
ROOT_BASH := $(BUILD)/root-lib/bin/bash
$(ROOT_BASH): $(BUILD)/bash/bash
	mkdir -p $(dir $@) $(BUILD)/root-lib/usr/share && rm -rf $(BUILD)/root-lib/usr/share/terminfo && \
	  cp -r $(BUILD)/bash/terminfo $(BUILD)/root-lib/usr/share/terminfo && cp $< $@
bash: $(ROOT_BASH)
# W50-S01: IANA's zones in /usr/share/zoneinfo on every ext2 root
# (scripts/tzdata.sh; mkroot.py --tz links /etc/localtime, UTC unless
# named), and user/root's files: bin/tzset (root changes the zone),
# bin/ntp-hwclock (ntpd's -S script under svc, writing the PC's clock);
# W50-S02: root's crontab (logrotate daily), etc/logrotate.conf and .d
ROOT_ZONEINFO := $(BUILD)/root-lib/usr/share/zoneinfo/zone1970.tab
$(ROOT_ZONEINFO): scripts/tzdata.sh
	bash scripts/tzdata.sh $(BUILD)/root-lib/usr/share/zoneinfo
# W56-S01: musl's translated messages on every ext2 root (scripts/locales.py;
# /etc/profile sets LANG and MUSL_LOCPATH)
ROOT_LOCALES := $(BUILD)/root-lib/usr/share/i18n/locales/musl/pt_PT.UTF-8
$(ROOT_LOCALES): scripts/locales.py
	python3 scripts/locales.py $(dir $@)
# W56-S02: the console's keyboard layouts (scripts/keymaps.py, from X's) on
# every ext2 root; /etc/vconsole.conf names the one the boot loads
ROOT_KEYMAPS := $(BUILD)/root-lib/usr/share/keymaps/uk.bmap
$(ROOT_KEYMAPS): scripts/keymaps.py
	python3 scripts/keymaps.py $(dir $@) && touch $@
ROOT_SCRIPTS := $(patsubst user/root/%,$(BUILD)/root-lib/%,$(shell find user/root -type f))
$(ROOT_SCRIPTS): $(BUILD)/root-lib/%: user/root/%
	mkdir -p $(dir $@) && cp $< $@ && case $* in bin/*) chmod +x $@;; *) chmod 644 $@;; esac
# W50-S02: logrotate 3.22 static for musl (scripts/logrotate.sh) in /usr/sbin
ROOT_LOGROTATE := $(BUILD)/root-lib/usr/sbin/logrotate
$(ROOT_LOGROTATE): scripts/logrotate.sh
	bash scripts/logrotate.sh $@
# W50-S03: slock, set-user-id root in /usr/bin (mkroot.py) to read
# /etc/shadow, on roots made after make x11 built it
ROOT_SLOCK := $(if $(wildcard $(BUILD)/x11-root/bin/slock),$(BUILD)/root-lib/usr/bin/slock)
$(BUILD)/root-lib/usr/bin/slock: $(BUILD)/x11-root/bin/slock
	mkdir -p $(dir $@) && cp $< $@
# The zone of the sticks the user boots (make usb-all, usb-mine): England's,
# British Summer Time included (the user, 2026-12-15); the smokes' roots stay UTC
USB_TZ ?= Europe/London
ROOT_BURROWFETCH := $(BUILD)/root-lib/bin/burrowfetch # W51-S05: burrowfetch on every ext2 root
$(ROOT_BURROWFETCH): $(BUILD)/user/burrowfetch
	mkdir -p $(dir $@) && cp $< $@
ROOT_SOUND := $(BUILD)/root-lib/bin/rec $(BUILD)/root-lib/bin/tone $(BUILD)/root-lib/bin/cam $(BUILD)/root-lib/bin/drmtest # W60: a recorder, a test tone and a camera on every ext2 root; W61: a graphics test
$(ROOT_SOUND): $(BUILD)/root-lib/bin/%: $(BUILD)/user/%
	mkdir -p $(dir $@) && cp $< $@
ROOT_OSRELEASE := $(BUILD)/root-lib/etc/os-release # W48-S04: /etc/os-release on every ext2 root
$(ROOT_OSRELEASE): $(BUILD)/os-release
	mkdir -p $(dir $@) && cp $< $@
# W46-S01: make bash-census runs tests/bash/census.sh and tests/bash/pty.py
# with that bash under the host's strace (tests/regression/census-bash.sh;
# kernel/proc's TestCensusBash). make bash-smoke (in make test): burrow logs
# in to bash on go-unix.img (a fresh ext2 root, the X disk, BASHTESTS of
# tests/bash at /mnt): census.sh's lines as the host's (tests/go/compare.py
# -prefix bx), job control, Tab completion, history and <(...) on the
# console, the same in st under dwm (tests/smoke/keys/bash.keys); e2fsck.
bash-census: $(BUILD)/bash/bash
	tests/regression/census-bash.sh $(BUILD)
BASH_TESTS := tests/bash/census.sh
$(BUILD)/bash-tests.img: $(BASH_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/bash-tests && mkdir -p $(BUILD)/bash-tests && cp $(BASH_TESTS) $(BUILD)/bash-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label bashtests -size 40 ../$(BUILD)/bash-tests
BASH_DRIVES = $(call virtio_drive,$(OUT)/bash-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/bash-tests.img)
bash-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory bash-smoke-run; else echo "BASH SMOKE SKIP (make busybox x11 xorg)"; fi
bash-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/bash-tests.img tests/go/compare.py
	cp $(ROOT_TEST) $(OUT)/bash-root.img
	w=$$(mktemp -d) && $(BUILD)/bash/bash tests/bash/census.sh $$w/census < /dev/null > $(OUT)/bash-census-host.txt 2>&1; rm -rf $$w
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(BASH_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/bash.txt 400 tests/smoke/keys/bash.keys
	python3 tests/go/compare.py -prefix bx -label BASH $(OUT)/bash-census-host.txt $(OUT)/smoke-bash.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/bash-root.img >/dev/null \
		&& echo "BASH DISK PASS (e2fsck after bash)" \
		|| { echo "BASH SMOKE FAIL: e2fsck rejects $(OUT)/bash-root.img"; exit 1; }
# W58-S01: the manual (tests/smoke/keys/man.keys): burrow reads man 2 pledge
# in less on the console and in st, pipes a page, asks apropos and whatis,
# and root indexes a page of its own; e2fsck
MAN_DRIVES = $(call virtio_drive,$(OUT)/man-root.img) $(call virtio_drive,$(BUILD)/x11-data.img)
man-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory man-smoke-run; else echo "MAN SMOKE SKIP (make busybox x11 xorg)"; fi
man-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img
	cp $(ROOT_TEST) $(OUT)/man-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(MAN_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/man.txt 400 tests/smoke/keys/man.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/man-root.img >/dev/null \
		&& echo "MAN DISK PASS (e2fsck after the manual)" \
		|| { echo "MAN SMOKE FAIL: e2fsck rejects $(OUT)/man-root.img"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /var/log/audit/audit.log" $(OUT)/man-root.img 2>/dev/null \
		| grep -q '"type":"power"' && echo "MAN POWER PASS (BUG-0309: the console's poweroff is in the audit log)" \
		|| { echo "MAN SMOKE FAIL: no power record in $(OUT)/man-root.img's audit log"; exit 1; }
# W58-S08, M58: ask Burrow. A word looked up with apropos, man 2 pledge read
# in st, its example cut out, built with Burrow's gcc and killed where the
# page says; the audit log names the promise it lacked.
MAN_DEMO_DRIVES = $(call virtio_drive,$(OUT)/man-demo-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img)
man-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/gcc-root/share/man/mandoc.db ]; then \
		$(MAKE) --no-print-directory man-demo-smoke-run; else echo "MAN DEMO SKIP (make busybox x11 xorg gcc man-pages)"; fi
man-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gcc-data.img
	cp $(ROOT_TEST) $(OUT)/man-demo-root.img
	MEM=2G QEMU="$(QEMU)" QEMU_EXTRA="$(MAN_DEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/man-demo.txt 400 tests/smoke/keys/man-demo.keys
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /var/log/audit/audit.log" $(OUT)/man-demo-root.img 2>/dev/null \
		| grep '"type":"pledge"' | grep -q rpath && echo "MAN DEMO PASS (the audit log says which promise was lacking)" \
		|| { echo "MAN DEMO FAIL: no pledge record in $(OUT)/man-demo-root.img's audit log"; exit 1; }
# W46-S02: bash's own tests. scripts/bash-suite.sh copies bash's tests/ and
# its helpers (recho, zecho, printenv, xcase) from bash's build tree into
# BASH_SUITE_TREE and makes the ext2 BASHSUITE disk of it; tests/bash/
# run-tests.sh runs every run-* script one at a time, busybox the shell and
# the tools on both sides: `make bash-host-tests` on the host, on a pty of
# its own (tests/bash/onpty.py) as Burrow's run is on the console (the outputs
# in build/bash-tests-host, ~2 min), `make bash-tests` as burrow on
# go-unix.img (a fresh ext2 root, BASHSUITE at /mnt), the outputs read back
# with debugfs and compared script by script by tests/bash/compare.py
# against tests/bash/skips.txt. It always boots four CPUs: on one,
# trap3.sub's pipeline interleaves its xtrace writes (three per line in
# musl's bash) and ifs-posix runs past its limit; bash-smoke covers one CPU.
BASH_SUITE_TREE ?= $(HOME)/.cache/burrow-dev/bash-suite
BASH_SUITE_LIMIT_S ?= 300
$(BUILD)/bash-suite.img: scripts/bash-suite.sh tests/bash/run-tests.sh $(BUILD)/bash/bash scripts/mkext2.py
	scripts/bash-suite.sh $(BASH_SUITE_TREE) $@ 64M
bash-host-tests: $(BUILD)/bash-suite.img $(BUILD)/busybox
	mkdir -p $(GIT_BB_DIR) && cp -f $(BUILD)/busybox $(GIT_BB_DIR)/ && \
		for a in $$($(BUILD)/busybox --list); do [ $$a = busybox ] || ln -sf busybox $(GIT_BB_DIR)/$$a; done
	python3 tests/bash/onpty.py env PATH=$(GIT_BB_DIR) sh $(BASH_SUITE_TREE)/run-tests.sh $(BASH_SUITE_TREE)/tests $(BASH_SUITE_TREE)/helpers \
		$(abspath $(BUILD)/bash/bash) $(HOME)/.cache/burrow-dev/bt-host $(BASH_SUITE_LIMIT_S) > $(BUILD)/bash-tests-host.log 2>&1
	rm -rf $(BUILD)/bash-tests-host && cp -r $(HOME)/.cache/burrow-dev/bt-host/out $(BUILD)/bash-tests-host
	tail -1 $(BUILD)/bash-tests-host.log
BASH_SUITE_DRIVES = $(call virtio_drive,$(OUT)/bash-suite-root.img) $(call virtio_drive,$(BUILD)/bash-suite.img)
bash-tests:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory bash-tests-run; \
		else echo "BASH TESTS SKIP (make busybox)"; fi
bash-tests-run: $(BUILD)/go-unix.img $(BUILD)/busybox scripts/mkroot.py $(ROOT_LIB) $(ROOT_BASH) $(MAN_PROGRAMS) $(BUILD)/bash-suite.img tests/bash/compare.py tests/bash/skips.txt
	@[ -d $(BUILD)/bash-tests-host ] || $(MAKE) --no-print-directory bash-host-tests
	rm -f $(OUT)/bash-suite-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/bash-suite-root.img 256M
	MEM=$(GO_MEM) SMP=4 QEMU="$(QEMU)" QEMU_EXTRA="$(BASH_SUITE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/bash-tests.txt 3600 tests/smoke/keys/bash-tests.keys
	rm -rf $(OUT)/bash-tests-burrow && mkdir -p $(OUT)/bash-tests-burrow && \
		PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'rdump /home/burrow/bt/out $(OUT)/bash-tests-burrow' $(OUT)/bash-suite-root.img >/dev/null 2>&1
	python3 tests/bash/compare.py $(BUILD)/bash-tests-host $(OUT)/bash-tests-burrow/out tests/bash/skips.txt
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/bash-suite-root.img >/dev/null \
		&& echo "BASH TESTS DISK PASS (e2fsck after bash's tests)" \
		|| { echo "BASH TESTS FAIL: e2fsck rejects $(OUT)/bash-suite-root.img"; exit 1; }
ROOT_SRC = $(BUILD)/busybox scripts/mkroot.py scripts/manpages.py $(ROOT_MAN) $(MAN_PROGRAMS) $(MAN_PAGES) $(wildcard initrd/etc/*) $(wildcard initrd/etc/audit/*) $(ROOT_LIB) $(ROOT_AUDITCTL) $(ROOT_AUDITSHIPD) $(ROOT_SVC) $(ROOT_SVC_CONFS) $(ROOT_JAIL) $(ROOT_BURROWOCI) $(ROOT_OCIENTER) $(ROOT_NEWIDMAP) $(ROOT_BASH) $(ROOT_OSRELEASE) $(ROOT_ZONEINFO) $(ROOT_LOCALES) $(ROOT_KEYMAPS) $(ROOT_SCRIPTS) $(ROOT_LOGROTATE) $(ROOT_SLOCK) $(ROOT_BURROWFETCH) $(ROOT_SOUND)
# W25-S05: the set-user-id X server when the X disk is built
ROOT_XSERVER := $(wildcard $(BUILD)/x11-root/bin/Xorg)
# W58-S01: man, less and the manual on every ext2 root: mandoc and less
# (scripts/man.sh, over bash's ncurses) with their own pages, Burrow's pages
# from docs/man, and their database (scripts/manpages.py, from mkroot.py)
ROOT_MAN := $(BUILD)/man/bin/mandoc
$(ROOT_MAN): scripts/man.sh user/mandoc/burrow-pledge.h $(BUILD)/bash/bash
	bash scripts/man.sh $(BUILD)/man
man: $(ROOT_MAN) $(MAN_PROGRAMS)
# W58-S07: the programs' own pages (scripts/man-brand.py): the root's into
# build/man/programs; `make man-pages`, after the ports, also each program
# disk's into its tree (build/<disk>-root/share/man)
MAN_BRAND = scripts/man-brand.py scripts/man_made.py scripts/man_sources.py scripts/manpages.py
MAN_PROGRAMS := $(BUILD)/man/programs/mandoc.db
$(MAN_PROGRAMS): $(MAN_BRAND) $(ROOT_MAN) $(BUILD)/busybox $(ROOT_LOGROTATE) $(ROOT_SLOCK) $(ROOT_NEWIDMAP)
	python3 scripts/man-brand.py --build $(BUILD) root
man-pages: $(MAN_BRAND) $(ROOT_MAN) $(BUILD)/busybox
	python3 scripts/man-brand.py --build $(BUILD)
MAN_PAGES := $(shell find docs/man -name '*.[1-8]')
MKROOT = python3 scripts/mkroot.py $(if $(ROOT_XSERVER),--xserver $(ROOT_XSERVER)) --extra $(BUILD)/root-lib --man $(BUILD)/man
GO_UNIX_PAYLOADS = -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-unix.txt
$(BUILD)/kargs-unix.txt: | $(BUILD)
	echo login > $@
$(BUILD)/go-unix.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/kargs-unix.txt
	$(MKIMAGE_GO) $(GO_UNIX_PAYLOADS) >/dev/null
$(BUILD)/go-unix-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd.tar $(BUILD)/kargs-unix.txt
	$(call uefi_go_image,go-unix-uefi,$(GO_UNIX_PAYLOADS))
# W51-S05: go-unix-uefi.img asking for the monitor's own size, for
# qol-demo-smoke.
$(BUILD)/go-unix-native-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd.tar $(BUILD)/kargs-unix.txt
	$(call uefi_go_image,go-unix-native-uefi,$(GO_UNIX_PAYLOADS),,native)
$(ROOT_TEST): $(ROOT_SRC) $(ROOT_XSERVER)
	$(MKROOT) $(BUILD)/busybox initrd/etc $@
# W29-S06: a new root has room for a venv with pip (the test roots keep 64M)
ROOT_SIZE ?= 256M
$(ROOT_IMG):
	ROOT_FS=$(KEPT_FS) $(MKROOT) $(BUILD)/busybox initrd/etc $(abspath $@) $(ROOT_SIZE)
UNIX_DRIVE = $(call data_drive,$(OUT)/unix-test.img,1)

# W37-S04: the audit log on the ext2 root (tests/smoke/audit-store.sh):
# go-unix.img's kernel with audit=halt and a small rotation size, two
# boots of a test root: the log append-only even for root, rotated,
# checked by auditverify on Burrow and on the host, three tampered copies
# refused at the right line, then a full disk that halts the machine
$(BUILD)/kargs-audit.txt: | $(BUILD)
	echo login audit=halt audit_size=32768 > $@
$(BUILD)/go-audit.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/kargs-audit.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-audit.txt >/dev/null
audit-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory audit-smoke-run; 	else echo "AUDIT SMOKE SKIP (make busybox builds what the root disk needs)"; fi
audit-smoke-run: $(BUILD)/go-audit.img $(ROOT_TEST) $(BUILD)/auditverify $(call xp,tests/smoke/expect/audit-1.txt) $(call xp,tests/smoke/expect/audit-2.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" sh tests/smoke/audit-store.sh $(BUILD)/go-audit.img $(ROOT_TEST) $(BUILD)/auditverify $(OUT) "$(call data_drive,$(OUT)/audit-test.img,1)"
# W37-S05: auditshipd ships the log over TLS to tests/smoke/audit-collector.py
# on the host (tests/smoke/audit-ship.sh): the clock set by busybox ntpd
# first, a cut connection resent, anchors, a restart from the cursor;
# audit-ship-check.py holds the copy against the disk's log
audit-ship-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory audit-ship-smoke-run; \
	else echo "AUDIT SHIP SMOKE SKIP (make busybox builds what the root disk needs)"; fi
audit-ship-smoke-run: $(BUILD)/go-audit.img $(ROOT_TEST) $(BUILD)/auditverify $(call xp,tests/smoke/expect/audit-ship.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" sh tests/smoke/audit-ship.sh $(BUILD)/go-audit.img $(ROOT_TEST) $(BUILD)/auditverify $(OUT) "$(call data_drive,$(OUT)/audit-ship.img,1)"
# W37-S07 (M37): the demo (tests/smoke/audit-demo.sh): PCI DSS 10.2.1's
# items and the STIG's on go-unix.img, a restart, the log shipped over TLS;
# tests/smoke/audit-check.py wants each item's record in the collector's
# verified, sealed copy
audit-demo-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory audit-demo-smoke-run; 	else echo "AUDIT DEMO SMOKE SKIP (make busybox builds what the root disk needs)"; fi
audit-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/auditverify $(call xp,tests/smoke/expect/audit-demo.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" sh tests/smoke/audit-demo.sh $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/auditverify $(OUT) "$(call data_drive,$(OUT)/audit-demo.img,1)"
# W37-S07: what audit costs: user/lat with no rule, audit off, a recorded
# getpid and the STIG's rules in one boot vs tests/smoke/audit-budgets.py
audit-bench: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/audit-bench.txt 300 tests/smoke/keys/audit-bench.keys
	python3 tests/smoke/audit-budgets.py $(OUT)/smoke-audit-bench.log
unix-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory unix-smoke-run; \
	else echo "UNIX SMOKE SKIP (make busybox builds what the root disk needs)"; fi
unix-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/auditverify $(call xp,tests/smoke/expect/unix-1.txt) $(call xp,tests/smoke/expect/unix-2.txt)
	cp $(ROOT_TEST) $(OUT)/unix-test.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(UNIX_DRIVE) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img $(call xp,tests/smoke/expect/unix-1.txt) 120 tests/smoke/keys/unix-1.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(UNIX_DRIVE)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img $(call xp,tests/smoke/expect/unix-2.txt) 90 tests/smoke/keys/unix-2.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/unix-test.img >/dev/null \
		&& echo "UNIX DISK PASS (e2fsck after two boots of logins, su, adduser, passwd)" \
		|| { echo "UNIX DISK FAIL: e2fsck rejects build/unix-test.img"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /etc/passwd" $(OUT)/unix-test.img 2>/dev/null | grep -q '^alice:x:1001:1001:' \
		&& echo "UNIX ACCOUNTS PASS (alice, added on Burrow, is in /etc/passwd)" \
		|| { echo "UNIX ACCOUNTS FAIL: no alice in /etc/passwd"; exit 1; }
	@tests/smoke/bootlog-check.sh $(OUT)/unix-test.img 2   # W51-S03: two boots' logs, each whole
	@! grep -aqE 'alicepw|Password: (burrow|root)' $(OUT)/smoke-unix-1.log $(OUT)/smoke-unix-2.log \
		&& echo "UNIX ECHO PASS (no password reached the screen)" \
		|| { echo "UNIX ECHO FAIL: a password was echoed"; exit 1; }
	@rm -rf $(OUT)/unix-audit && mkdir -p $(OUT)/unix-audit && \
		PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "rdump /var/log/audit $(OUT)/unix-audit" $(OUT)/unix-test.img >/dev/null 2>&1; \
		python3 tests/smoke/unix-audit-check.py $(abspath $(BUILD)/auditverify) $(OUT)/unix-audit/audit
# W24-S06 (M24): with the NETDATA disk (/opt/net) and the X disk
# (/opt/x11) when they are built, and host port $(RUN_SSH_FWD) forwarded to
# Burrow's 22: as root, /opt/net/bin/dropbear -R, then from the host
# ssh -p $(RUN_SSH_FWD) burrow@localhost (docs/06-guides/UNIX.md).
RUN_SSH_FWD ?= 2222
# W56-S06: and to its remote desktop, once root turns that on (REMOTE_DESKTOP.md)
RUN_RDP_FWD ?= 3390
UNIX_NET_IMG := $(if $(wildcard $(BUILD)/net-root/bin/curl),$(BUILD)/net-data.img)
UNIX_X11_IMG := $(if $(wildcard $(BUILD)/x11-root/bin/Xorg),$(BUILD)/x11-data.img)
# W29-S06: the PYDATA disk (/opt/python, python3 in a login's PATH) when
# make python has built it; on virtio-blk even with RUN_DISK_IF=ide, whose
# four slots the boot, root, net and X disks fill.
UNIX_PY_IMG := $(if $(wildcard $(BUILD)/python-root/bin/python3),$(BUILD)/python-data.img)
UNIX_PY_IF = $(if $(filter ide,$(RUN_DISK_IF)),virtio,$(RUN_DISK_IF))
# W30-S06: the GCCDATA disk (/opt/gcc, gcc and make in a login's PATH) and
# the PYDYN disk (/opt/pydyn, the dynamic python3) when they are built, on
# virtio-blk like PYDATA.
UNIX_GCC_IMG := $(if $(wildcard $(BUILD)/gcc-root/bin/gcc),$(BUILD)/gcc-data.img)
UNIX_PYDYN_IMG := $(if $(wildcard $(BUILD)/pydyn-root/bin/python3),$(BUILD)/pydyn-data.img)
# W32-S06: the GTKDATA disk (/opt/gtk: gedit, the widget factory) and the
# Qt disk (/opt/qt: qtpad, qtdemo over xcb in X) when they are built.
UNIX_GTK_IMG := $(if $(wildcard $(BUILD)/gtk-root/bin/gedit),$(BUILD)/gtk-data.img)
UNIX_QT_IMG := $(if $(wildcard $(BUILD)/qt-root/bin/qtpad),$(BUILD)/qt-data.img)
# W34-S07: the DEVDATA disk (/opt/dev: git, nvim, tmux, fzf, rg, fd, less)
# when make git has built it.
UNIX_DEV_IMG := $(if $(wildcard $(BUILD)/dev-root/bin/git),$(BUILD)/dev-data.img)
# W45-S09: the JAVADATA disk (/opt/java: the JDK, Maven) when make java built it.
UNIX_JAVA_IMG := $(if $(wildcard $(BUILD)/java-root/jdk/bin/java),$(BUILD)/java-data.img)
# W48-S10: the DOTNETDATA disk (/opt/dotnet: the .NET SDK, PowerShell) when make dotnet built it.
UNIX_DOTNET_IMG := $(if $(wildcard $(BUILD)/dotnet-root/dotnet),$(BUILD)/dotnet-data.img)
# W49-S04: the EMUDATA disk (/opt/emu: SDL, the emulators, FreeRDP) when make rdp built it.
UNIX_EMU_IMG := $(if $(wildcard $(BUILD)/emu-root/bin/xfreerdp),$(BUILD)/emu-data.img)
run-unix: $(call run_img,go-unix) $(RUN_FW_DEP) $(ROOT_IMG) $(UNIX_NET_IMG) $(UNIX_X11_IMG) $(UNIX_PY_IMG) $(UNIX_GCC_IMG) $(UNIX_PYDYN_IMG) $(UNIX_GTK_IMG) $(UNIX_QT_IMG) $(UNIX_DEV_IMG) $(UNIX_JAVA_IMG) $(UNIX_DOTNET_IMG) $(UNIX_EMU_IMG)
	$(QEMU) $(filter-out $(RUN_NIC),$(call run_common,go-unix)) -m $(RUN_MEM) \
		$(call run_drive,$(ROOT_IMG),1) $(if $(UNIX_NET_IMG),$(call run_drive,$(UNIX_NET_IMG),2)) \
		$(if $(UNIX_X11_IMG),$(call run_drive,$(UNIX_X11_IMG),3)) \
		$(if $(UNIX_PY_IMG),$(call drive_on,$(UNIX_PY_IMG),4,$(UNIX_PY_IF))) \
		$(if $(UNIX_GCC_IMG),$(call drive_on,$(UNIX_GCC_IMG),5,$(UNIX_PY_IF))) \
		$(if $(UNIX_PYDYN_IMG),$(call drive_on,$(UNIX_PYDYN_IMG),6,$(UNIX_PY_IF))) \
		$(if $(UNIX_GTK_IMG),$(call drive_on,$(UNIX_GTK_IMG),7,$(UNIX_PY_IF))) \
		$(if $(UNIX_QT_IMG),$(call drive_on,$(UNIX_QT_IMG),8,$(UNIX_PY_IF))) \
		$(if $(UNIX_DEV_IMG),$(call drive_on,$(UNIX_DEV_IMG),9,$(UNIX_PY_IF))) \
		$(if $(UNIX_JAVA_IMG),$(call drive_on,$(UNIX_JAVA_IMG),10,$(UNIX_PY_IF))) \
		$(if $(UNIX_DOTNET_IMG),$(call drive_on,$(UNIX_DOTNET_IMG),11,$(UNIX_PY_IF))) \
		$(if $(UNIX_EMU_IMG),$(call drive_on,$(UNIX_EMU_IMG),12,$(UNIX_PY_IF))) \
		-nic user,model=$(NIC_MODEL),hostfwd=tcp:127.0.0.1:$(RUN_SSH_FWD)-:22,hostfwd=tcp:127.0.0.1:$(RUN_RDP_FWD)-:3389 -serial mon:stdio -display $(DEV_DISPLAY)

# A USB stick (W26-S05): go-unix-uefi.img's boot partition with a fresh root
# (scripts/mkroot.py, with the set-user-id X server when the X disk is
# built) and the NETDATA and X disks when they are built, as partitions of
# one GPT disk (mkimage -gpt ... -part); the kernel mounts the boot disk's
# partitions by label (kernel/cmd/kernel/bootparts.go). Write it with dd or
# Rufus's DD mode (docs/06-guides/REAL_HARDWARE.md); make run-usb boots it.
USB_IMG := $(BUILD)/burrow-usb.img
$(BUILD)/usb-root.img: $(ROOT_SRC) $(ROOT_XSERVER)
	ROOT_FS=$(KEPT_FS) $(MKROOT) $(BUILD)/busybox initrd/etc $@
$(USB_IMG): $(BUILD)/go-unix-uefi.img $(BUILD)/usb-root.img $(UNIX_NET_IMG) $(UNIX_X11_IMG)
	$(BUILD)/mkimage -gpt $(BUILD)/esp/go-unix-uefi.fat -part "Burrow root=$(BUILD)/usb-root.img" \
		$(if $(UNIX_NET_IMG),-part "Burrow net=$(UNIX_NET_IMG)") $(if $(UNIX_X11_IMG),-part "Burrow X11=$(UNIX_X11_IMG)") -o $@ >/dev/null
	@echo "wrote $@ ($$(du -m $@ | cut -f1) MiB): the boot partition, the root$(if $(UNIX_NET_IMG),$(comma) NETDATA)$(if $(UNIX_X11_IMG),$(comma) X11DATA)"
uefi-usb: $(USB_IMG)
run-usb: $(USB_IMG) $(BUILD)/run-ovmf-vars.fd
	$(QEMU) -drive if=pflash,format=raw,unit=0,readonly=on,file=$(OVMF_CODE) -drive if=pflash,format=raw,unit=1,file=$(BUILD)/run-ovmf-vars.fd \
		$(subst $(BUILD)/disk.img,$(USB_IMG),$(filter-out $(RUN_NIC),$(QEMU_COMMON))) -m $(RUN_MEM) \
		-nic user,model=$(NIC_MODEL),hostfwd=tcp:127.0.0.1:$(RUN_SSH_FWD)-:22 -serial mon:stdio -display $(DEV_DISPLAY)
$(BUILD)/run-ovmf-vars.fd: | $(BUILD)
	cp "$(OVMF_VARS)" $@

# The all-programs stick (after W29), for trying a real PC: burrow-usb.img's
# boot partition and root, which also holds the initrd's programs and
# libraries, Doom with its WAD (/opt/doom; freedoom runs it), and the ports
# (lua, tcc with its /usr sysroot, kilo, cxxtest), with the NETDATA, X11DATA,
# PYDATA and QTDATA disks as partitions. Logs in to root/root or
# burrow/burrow; startx, python3, qtpad, netsurf and Doom in X from dmenu.
USB_ALL_IMG := $(BUILD)/burrow-all-usb.img
USB_ALL_ROOT_SIZE ?= 512M
USB_ALL_DEPS := $(BUILD)/initrd.tar $(BUILD)/doom-root/doom $(BUILD)/doom-root/freedoom1.wad $(BUILD)/ports-root/bin/lua \
	$(BUILD)/net-data.img $(BUILD)/x11-data.img $(BUILD)/python-data.img $(BUILD)/qt-data.img
$(BUILD)/usb-all-root.img: $(ROOT_SRC) $(ROOT_XSERVER) $(USB_ALL_DEPS)
	rm -rf $(BUILD)/usb-all-extra && mkdir -p $(BUILD)/usb-all-extra/bin $(BUILD)/usb-all-extra/opt/doom
	cp -R $(BUILD)/initrd-root/bin $(BUILD)/initrd-root/lib $(BUILD)/usb-all-extra/
	cp $(BUILD)/doom-root/doom $(BUILD)/usb-all-extra/bin/doom
	cp $(BUILD)/doom-root/freedoom1.wad $(BUILD)/usb-all-extra/opt/doom/
	printf '#!/bin/sh\nexec /bin/doom -iwad /opt/doom/freedoom1.wad "$$@"\n' > $(BUILD)/usb-all-extra/bin/freedoom
	ROOT_FS=$(KEPT_FS) $(MKROOT) --tz $(USB_TZ) --extra $(BUILD)/usb-all-extra --extra $(BUILD)/ports-root $(BUILD)/busybox initrd/etc $@ $(USB_ALL_ROOT_SIZE)
# W30: the GCCDATA and PYDYN disks too when make gcc python-dyn built them
# (gcc, g++ and make at /opt/gcc, the dynamic python3 at /opt/pydyn; the
# stick grows to about 1.9 GiB).
USB_ALL_GCC := $(if $(wildcard $(BUILD)/gcc-root/bin/gcc),$(BUILD)/gcc-data.img)
USB_ALL_PYDYN := $(if $(wildcard $(BUILD)/pydyn-root/bin/python3),$(BUILD)/pydyn-data.img)
# W31: the NODEDATA disk too when make node built it (node, npm and npx at
# /opt/node; about 2.2 GiB in all).
USB_ALL_NODE := $(if $(wildcard $(BUILD)/node-root/bin/node),$(BUILD)/node-data.img)
# W33: the GTKDATA disk too when make gtk built it (gedit, the widget factory
# and gtk3-demo at /opt/gtk, in a login's PATH).
USB_ALL_GTK := $(if $(wildcard $(BUILD)/gtk-root/bin/gedit),$(BUILD)/gtk-data.img)
# W34-S07: the DEVDATA disk too when make git built it (git, nvim, tmux,
# fzf, rg, fd and less at /opt/dev, first in a login's PATH).
USB_ALL_DEV := $(if $(wildcard $(BUILD)/dev-root/bin/git),$(BUILD)/dev-data.img)
# W45-S09: the JAVADATA disk too when make java built it (the JDK and Maven
# at /opt/java, in a login's PATH).
USB_ALL_JAVA := $(if $(wildcard $(BUILD)/java-root/jdk/bin/java),$(BUILD)/java-data.img)
# W48-S10: the DOTNETDATA disk too when make dotnet built it (the .NET SDK
# and PowerShell at /opt/dotnet, in a login's PATH).
USB_ALL_DOTNET := $(if $(wildcard $(BUILD)/dotnet-root/dotnet),$(BUILD)/dotnet-data.img)
# W49-S04: the EMUDATA disk too when make rdp built it (SDL, the emulators
# and FreeRDP at /opt/emu, in a login's PATH; free content only).
USB_ALL_EMU := $(if $(wildcard $(BUILD)/emu-root/bin/xfreerdp),$(BUILD)/emu-data.img)
# W54-S06: the RUSTDATA disk too when make rust built it (rustc and cargo at
# /opt/rust, in a login's PATH; it links with GCCDATA's gcc).
USB_ALL_RUST := $(if $(wildcard $(BUILD)/rust-root/bin/cargo),$(BUILD)/rust-data.img)
# W36-S04: the stick's own boot partition asks for its address by DHCP (a
# real PC's network; the root's net.conf may say otherwise, W59-S03; QEMU's
# user network answers too, and without an answer the fixed addresses are
# the fallback).
# USB_KARGS adds words (W61-S11: USB_KARGS=off=i915.screen; man 7 kargs).
USB_KARGS ?=
$(BUILD)/kargs-all.txt: FORCE | $(BUILD)
	@echo login net=dhcp $(USB_KARGS) | cmp -s - $@ || echo login net=dhcp $(USB_KARGS) > $@
$(BUILD)/go-all-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd.tar $(BUILD)/kargs-all.txt
	$(call uefi_go_image,go-all-uefi,-payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-all.txt,,$(VIDEO_STICK))
# W42-S07: the stick's partitions after its boot partition, also the tether
# demo's (the same stick with a boot partition asking for RNDIS)
USB_ALL_PARTS = -part "Burrow root=$(BUILD)/usb-all-root.img" \
	-part "Burrow net=$(BUILD)/net-data.img" -part "Burrow X11=$(BUILD)/x11-data.img" \
	-part "Burrow Python=$(BUILD)/python-data.img" -part "Burrow Qt=$(BUILD)/qt-data.img" \
	$(if $(USB_ALL_GCC),-part "Burrow GCC=$(USB_ALL_GCC)") $(if $(USB_ALL_PYDYN),-part "Burrow pydyn=$(USB_ALL_PYDYN)") \
	$(if $(USB_ALL_NODE),-part "Burrow Node=$(USB_ALL_NODE)") $(if $(USB_ALL_GTK),-part "Burrow GTK=$(USB_ALL_GTK)") \
	$(if $(USB_ALL_DEV),-part "Burrow dev=$(USB_ALL_DEV)") $(if $(USB_ALL_JAVA),-part "Burrow Java=$(USB_ALL_JAVA)") \
	$(if $(USB_ALL_DOTNET),-part "Burrow .NET=$(USB_ALL_DOTNET)") $(if $(USB_ALL_EMU),-part "Burrow emu=$(USB_ALL_EMU)") $(if $(USB_ALL_RUST),-part "Burrow Rust=$(USB_ALL_RUST)")
$(USB_ALL_IMG): $(BUILD)/go-all-uefi.img $(BUILD)/usb-all-root.img $(USB_ALL_GCC) $(USB_ALL_PYDYN) $(USB_ALL_NODE) $(USB_ALL_GTK) $(USB_ALL_DEV) $(USB_ALL_JAVA) $(USB_ALL_DOTNET) $(USB_ALL_EMU) $(USB_ALL_RUST)
	$(BUILD)/mkimage -gpt $(BUILD)/esp/go-all-uefi.fat $(USB_ALL_PARTS) -o $@ >/dev/null
	@echo "wrote $@ ($$(du -m $@ | cut -f1) MiB): boot, root with every program, NETDATA, X11DATA, PYDATA, QTDATA$(if $(USB_ALL_GCC), GCCDATA)$(if $(USB_ALL_PYDYN), PYDYN)$(if $(USB_ALL_NODE), NODEDATA)$(if $(USB_ALL_GTK), GTKDATA)$(if $(USB_ALL_DEV), DEVDATA)$(if $(USB_ALL_JAVA), JAVADATA)$(if $(USB_ALL_DOTNET), DOTNETDATA)$(if $(USB_ALL_EMU), EMUDATA)$(if $(USB_ALL_RUST), RUSTDATA)"
usb-all: $(USB_ALL_IMG)
# W40-S10: the owner's own stick (make usb-mine; never published, never in
# make test): burrow-all-usb.img's partitions, a root made with --player
# (burrow in video and input, so SDL on the console and pads work for it),
# the EMUDATA disk when make sdl built it, and the USERROMS disk of the
# user's own ROMs, games and CMOS (USER_ROMS), where nvr/, whd/ and hdf/ (hard-disk images: ClassicWB) belong to
# burrow so 86Box's BIOS setup and the games' saves last. It holds ROMs and
# games Burrow may not give away: it is the owner's alone.
USB_MINE_IMG := $(BUILD)/burrow-mine-usb.img
# (unless burrow-all-usb.img's partitions already have it, W49-S04: one
# EMUDATA label only)
USB_MINE_EMU := $(if $(USB_ALL_EMU),,$(if $(wildcard $(BUILD)/emu-root/bin/sdltest),$(BUILD)/emu-data.img))
# The owner's stick also has the Go toolchain (W43) and podman (W41) when built
USB_MINE_GO := $(if $(wildcard $(BUILD)/go-root/bin/go),$(BUILD)/go-data.img)
USB_MINE_POD := $(if $(wildcard $(BUILD)/pod-root/bin/podman),$(BUILD)/pod-data.img)
$(BUILD)/usb-mine-root.img: $(BUILD)/usb-all-root.img
	ROOT_FS=$(KEPT_FS) $(MKROOT) --tz $(USB_TZ) --player --extra $(BUILD)/usb-all-extra --extra $(BUILD)/ports-root $(BUILD)/busybox initrd/etc $@ $(USB_ALL_ROOT_SIZE)
$(BUILD)/user-roms-mine.img: $(BUILD)/user-roms.img
	cp $< $@
	mkdir -p $(USER_ROMS)/nvr $(USER_ROMS)/whd $(USER_ROMS)/hdf
	cd $(USER_ROMS) && find nvr whd hdf -print | sed 's|.*|sif "/&" uid 1000\nsif "/&" gid 1000|' > $(abspath $(BUILD))/user-roms-mine.debugfs
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -w -f $(BUILD)/user-roms-mine.debugfs $@ > /dev/null
$(USB_MINE_IMG): $(BUILD)/go-all-uefi.img $(BUILD)/usb-mine-root.img $(BUILD)/user-roms-mine.img $(USB_ALL_GCC) $(USB_ALL_PYDYN) $(USB_ALL_NODE) $(USB_ALL_GTK) $(USB_ALL_DEV) $(USB_ALL_JAVA) $(USB_ALL_DOTNET) $(USB_ALL_RUST) $(USB_MINE_EMU) $(USB_MINE_GO) $(USB_MINE_POD)
	$(BUILD)/mkimage -gpt $(BUILD)/esp/go-all-uefi.fat $(subst usb-all-root.img,usb-mine-root.img,$(USB_ALL_PARTS)) \
		$(if $(USB_MINE_EMU),-part "Burrow emu=$(USB_MINE_EMU)") $(if $(USB_MINE_GO),-part "Burrow Go=$(USB_MINE_GO)") \
		$(if $(USB_MINE_POD),-part "Burrow podman=$(USB_MINE_POD)") -part "Burrow ROMs=$(BUILD)/user-roms-mine.img" -o $@ >/dev/null
	@echo "wrote $@ ($$(du -m $@ | cut -f1) MiB): burrow-all-usb.img's partitions$(if $(USB_MINE_EMU)$(USB_ALL_EMU), and EMUDATA), and USERROMS with your own ROMs and games: yours alone, never publish it"
usb-mine: $(USB_MINE_IMG)
# make usb-all-smoke: the stick booted the way usb-desktop-smoke boots the
# M27 one (OVMF, q35 with no PS/2 controller, usb-storage alone, a USB
# keyboard), every program found and four of them run (not in make test).
usb-all-smoke: $(USB_ALL_IMG)
	cp $(USB_ALL_IMG) $(OUT)/usb-all-test.img
	ROOT_FS=$(KEPT_FS) SMOKE_NAME=usb-all MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(USB_HID) $(STICK_EDID)" \
		tests/smoke/smoke.sh $(OUT)/usb-all-test.img tests/smoke/expect/usb-all.txt 600 tests/smoke/keys/usb-all.keys
	@if [ -n "$(USB_ALL_GCC)" ] && [ -n "$(USB_ALL_PYDYN)" ]; then \
		cp $(USB_ALL_IMG) $(OUT)/usb-all-test.img && \
		ROOT_FS=$(KEPT_FS) SMOKE_NAME=usb-all-gcc MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GCC_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(USB_HID) $(STICK_EDID)" \
		tests/smoke/smoke.sh $(OUT)/usb-all-test.img tests/smoke/expect/usb-all-gcc.txt 600 tests/smoke/keys/usb-all-gcc.keys; \
	else echo "USB ALL GCC SKIP (make gcc python-dyn puts the compiler on the stick)"; fi
	@if [ -n "$(USB_ALL_NODE)" ]; then \
		cp $(USB_ALL_IMG) $(OUT)/usb-all-test.img && \
		ROOT_FS=$(KEPT_FS) SMOKE_NAME=usb-all-node MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GCC_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(USB_HID) $(STICK_EDID)" \
		tests/smoke/smoke.sh $(OUT)/usb-all-test.img tests/smoke/expect/usb-all-node.txt 600 tests/smoke/keys/usb-all-node.keys; \
	else echo "USB ALL NODE SKIP (make node puts Node on the stick)"; fi
	@if [ -n "$(USB_ALL_GCC)" ] && [ -n "$(USB_ALL_RUST)" ]; then \
		cp $(USB_ALL_IMG) $(OUT)/usb-all-test.img && \
		ROOT_FS=$(KEPT_FS) SMOKE_NAME=usb-all-rust MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GCC_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(USB_HID) $(STICK_EDID)" \
		tests/smoke/smoke.sh $(OUT)/usb-all-test.img tests/smoke/expect/usb-all-rust.txt 600 tests/smoke/keys/usb-all-rust.keys; \
	else echo "USB ALL RUST SKIP (make gcc rust puts Rust on the stick)"; fi
run-usb-all: $(USB_ALL_IMG) $(BUILD)/run-ovmf-vars.fd
	$(QEMU) -drive if=pflash,format=raw,unit=0,readonly=on,file=$(OVMF_CODE) -drive if=pflash,format=raw,unit=1,file=$(BUILD)/run-ovmf-vars.fd \
		$(subst $(BUILD)/disk.img,$(USB_ALL_IMG),$(filter-out $(RUN_NIC),$(QEMU_COMMON))) -m $(RUN_MEM) \
		-nic user,model=$(NIC_MODEL),hostfwd=tcp:127.0.0.1:$(RUN_SSH_FWD)-:22 -serial mon:stdio -display $(DEV_DISPLAY)

# The network from busybox (W17-S04): tests/smoke/net-smoke.sh serves two
# files from the host (python3 -m http.server on a free port) and boots
# go-dev.img on QEMU's user network; busybox wget fetches them by name and
# by address, ping reaches the gateway. Then servers inside Burrow (S05):
# tests/smoke/net-serve.sh forwards two host ports (hostfwd) to busybox
# httpd and goserve on a fresh test home, and tests/smoke/fetch.py fetches
# through them, many short connections and a restart. No internet needed.
net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory net-smoke-run; 	else echo "NET SMOKE SKIP (make busybox ports builds what it needs)"; fi
net-smoke-run: $(BUILD)/go-dev.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev.img net 120
	rm -f $(OUT)/home-net.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-net.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/net-serve.sh $(BUILD) $(BUILD)/go-dev.img $(OUT)/home-net.img 240

# What fork costs (W18-S06, not in make test): forkbench on go.img against
# tests/smoke/mem-budgets.py (a small fork, a 64 MiB one, a waiting child).
mem-bench: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/mem-bench.txt 120 tests/smoke/keys/mem-bench.keys
	python3 tests/smoke/mem-budgets.py $(OUT)/smoke-mem-bench.log
# The framebuffer from a program (W21-S04, not in make test): fbbench's fill
# and scroll times through /dev/fb0. A baseline only: TCG ignores the WC type.
fb-bench: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/fb-bench.txt 120 tests/smoke/keys/fb-bench.keys
	@grep -a 'fbbench:' $(OUT)/smoke-fb-bench.log
# What a round trip costs (W25-S01, not in make test): user/lat on go.img
# (getpid, a clock read, pipe, futex, socketpair and loopback TCP
# ping-pongs; through /dev/lattrace the nucleus's steps of getpid's) against
# tests/smoke/lat-budgets.py; lat-linux runs the same program on the host.
lat-bench: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/lat-bench.txt 180 tests/smoke/keys/lat-bench.keys
	python3 tests/smoke/lat-budgets.py $(OUT)/smoke-lat-bench.log
lat-linux: $(BUILD)/user/lat
	$(BUILD)/user/lat
# What a page fault costs (W36-S01, BUG-0104; not in make test): user/faultbench
# on the host's Linux, then on go.img (first touches for writing and reading,
# copy-on-write breaks after a fork, fresh and reused fills; through
# /dev/lattrace the nucleus's steps of a first touch) against
# tests/smoke/fault-budgets.py, budgets per ACCEL.
fault-bench: $(BUILD)/go.img $(BUILD)/user/faultbench
	$(BUILD)/user/faultbench > $(OUT)/fault-bench-host.txt
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/fault-bench.txt 300 tests/smoke/keys/fault-bench.keys
	python3 tests/smoke/fault-budgets.py $(ACCEL) $(SMP) $(OUT)/smoke-fault-bench.log $(OUT)/fault-bench-host.txt
# Four CPUs against one (W20-S08, not in make test): cpubench (C, pthreads)
# and gocpubench (Go) on go.img booted on one CPU, then on four;
# tests/smoke/smp-budgets.py wants each at least 2.5 times faster on four.
smp-bench: $(BUILD)/go.img
	SMP=1 MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/smp-bench-1.txt 240 tests/smoke/keys/smp-bench.keys
	SMP=4 MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/smp-bench-4.txt 240 tests/smoke/keys/smp-bench.keys
	python3 tests/smoke/smp-budgets.py $(OUT)/smoke-smp-bench-1.log $(OUT)/smoke-smp-bench-4.log
# How fast the network is (W17-S06, not in make test): a 10 MB download
# from the host with gofetch and short connections to busybox httpd,
# against the budgets in tests/smoke/net-budgets.py; on the e1000, virtio-net
# and (W28-S05) the e1000e.
net-bench: $(BUILD)/go-dev.img $(BUILD)/go-dev-rndis.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=e1000 tests/smoke/net-bench.sh $(BUILD) $(BUILD)/go-dev.img 240
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=virtio-net-pci tests/smoke/net-bench.sh $(BUILD) $(BUILD)/go-dev.img 240
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=e1000e tests/smoke/net-bench.sh $(BUILD) $(BUILD)/go-dev.img 240
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI)" NIC_MODEL=usb-net tests/smoke/net-bench.sh $(BUILD) $(BUILD)/go-dev-rndis.img 240
# The workbench on the network (W17-S06): run-dev's image and home disk,
# QEMU's user network (the host is 10.0.2.2, DNS 10.0.2.3, the internet
# beyond if the host has it) and the host's port 8080 forwarded to 8080 in
# Burrow: `httpd -p 8080 -h /home` there, then http://localhost:8080 here.
RUN_NET_FWD ?= 8080
run-net: $(call run_img,go-dev) $(RUN_FW_DEP) $(HOME_IMG)
	$(QEMU) $(filter-out $(RUN_NIC),$(call run_common,go-dev)) -m $(RUN_MEM) \
		$(call run_drive,$(HOME_IMG),1) \
		-nic user,model=$(NIC_MODEL),hostfwd=tcp:127.0.0.1:$(RUN_NET_FWD)-:8080 -serial mon:stdio -display $(DEV_DISPLAY)

# Two boots on a fresh test home (never $(HOME_IMG)): edit with vi, compile
# with tcc, write and rename a Lua script; power off; boot again and find
# all of it; then fsck.fat checks the disk. Skips without busybox and ports.
dev-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory dev-smoke-run; \
	else echo "DEV SMOKE SKIP (make busybox ports builds what the workbench needs)"; fi
dev-smoke-run: $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/dev-1.txt) $(call xp,tests/smoke/expect/dev-2.txt) $(call xp,tests/smoke/expect/dev-ext2-1.txt) $(call xp,tests/smoke/expect/dev-ext2-2.txt)
	rm -f $(OUT)/home-test.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-test.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-test.img,1) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/dev-1.txt) 240 tests/smoke/keys/dev-1.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-test.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/dev-2.txt) 180 tests/smoke/keys/dev-2.keys
	@if command -v fsck.fat >/dev/null; then fsck.fat -n $(OUT)/home-test.img >/dev/null && echo "HOME DISK PASS (fsck.fat after two boots)"; \
	else echo "HOME DISK SKIP (no fsck.fat)"; fi
	@if command -v mdir >/dev/null; then mdir -i $(OUT)/home-test.img ::hello.c | grep -q 2030-01-02 \
		&& echo "HOME DATES PASS (a file saved on Burrow carries the RTC's date)" \
		|| { echo "HOME DATES FAIL: hello.c is not dated 2030-01-02"; exit 1; }; \
	else echo "HOME DATES SKIP (no mtools)"; fi
	# BUG-0108: 240 and 180 s hang guards (120 and 90 before): on one CPU on a
	# loaded host dev-1 reached its power-off at exactly 120 s.
	# W19-S02: the same two boots on an ext2 home (mke2fs -d of workbench/),
	# then e2fsck and debugfs check what the kernel wrote.
	rm -f $(OUT)/home-ext2.img
	$(MKE2FS) -q -F -t $(ROOT_FS) -L BURROWHOME -E root_owner=0:0 -d workbench $(OUT)/home-ext2.img 64M
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-ext2.img,1) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/dev-ext2-1.txt) 240 tests/smoke/keys/dev-1.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/home-ext2.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img $(call xp,tests/smoke/expect/dev-ext2-2.txt) 180 tests/smoke/keys/dev-2.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/home-ext2.img >/dev/null && echo "EXT2 HOME PASS (e2fsck after two boots)"
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "stat /hello.c" $(OUT)/home-ext2.img 2>/dev/null | grep -q "mtime:.*2030" \
		&& echo "EXT2 HOME DATES PASS (hello.c carries the RTC's date)" \
		|| { echo "EXT2 HOME DATES FAIL: hello.c is not dated 2030"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "ea_list /xattr-big" $(OUT)/home-ext2.img 2>/dev/null | grep -q 'user.note (3) = "big"' \
		&& echo "EXT2 HOME XATTRS PASS (debugfs reads the attributes Burrow kept)" \
		|| { echo "EXT2 HOME XATTRS FAIL: debugfs finds no user.note on /xattr-big"; exit 1; }

# busybox sh typed into the console (W10-S08); skips until `make busybox` ran.
# W14-S04: a fixed wall clock, so a smoke test can check the date Burrow reads from the RTC.
FIXED_RTC := -rtc base=2030-01-02T03:04:05
busybox-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory busybox-smoke-run; \
	else echo "BUSYBOX SMOKE SKIP (make busybox downloads and builds it)"; fi
busybox-smoke-run: $(BUILD)/go-busybox.img $(BUILD)/data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE) $(FIXED_RTC)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/busybox.txt 90 tests/smoke/keys/busybox.keys

# W51-S01: the screen console's history on go-busybox.img: 300 lines
# printed, Shift+PageUp and Shift+PageDown, a typed key back to the bottom,
# checked by pixel (skips without make busybox).
scrollback-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory scrollback-smoke-run; \
	else echo "SCROLLBACK SMOKE SKIP (make busybox downloads and builds it)"; fi
scrollback-smoke-run: $(BUILD)/go-busybox.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/scrollback.txt 90 tests/smoke/keys/scrollback.keys

# W56-S03: two exFAT cards on USB (cmd/mkexfat makes them; the first a
# sparse 6 GiB with a film past 4 GiB), read and changed by busybox on
# go-busybox.img (tests/smoke/keys/exfat.keys), then read back by the host
# and judged by fsck.exfat where there is one.
EXFAT_CARD = $(OUT)/exfat-card
EXFAT_DRIVES = -device qemu-xhci,id=xhci \
	-drive file=$(EXFAT_CARD)1.img,format=raw,if=none,id=card1 -device usb-storage,bus=xhci.0,port=1,drive=card1 \
	-drive file=$(EXFAT_CARD)2.img,format=raw,if=none,id=card2 -device usb-storage,bus=xhci.0,port=2,drive=card2,id=stick2 \
	-drive file=$(EXFAT_CARD)3.img,format=raw,if=none,id=card3
$(BUILD)/mkexfat: $(wildcard kernel/fs/exfat/*.go kernel/cmd/mkexfat/*.go) | $(BUILD)
	cd kernel && $(GO) build -o ../$@ ./cmd/mkexfat
# W56-S04: NTFS volumes on USB, unpacked from the package's own test volume:
# the same on two disks, the second larger, and one locked with BitLocker.
# go-busybox.img reads them and they must come back byte for byte.
NTFS_DISK = $(OUT)/ntfs-disk
NTFS_DRIVES = -device qemu-xhci,id=xhci \
	-drive file=$(NTFS_DISK)1.img,format=raw,if=none,id=disk1 -device usb-storage,bus=xhci.0,port=1,drive=disk1 \
	-drive file=$(NTFS_DISK)2.img,format=raw,if=none,id=disk2 -device usb-storage,bus=xhci.0,port=2,drive=disk2 \
	-drive file=$(NTFS_DISK)3.img,format=raw,if=none,id=disk3 -device usb-storage,bus=xhci.0,port=3,drive=disk3
ntfs-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory ntfs-smoke-run; \
	else echo "NTFS SMOKE SKIP (make busybox downloads and builds it)"; fi
ntfs-smoke-run: $(BUILD)/go-busybox.img
	tests/ntfs/disks.sh make $(NTFS_DISK)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NTFS_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/ntfs.txt 180 tests/smoke/keys/ntfs.keys
	tests/ntfs/disks.sh check $(NTFS_DISK)
# W57-S01: Linux's disks on USB: ext4 in a partition, ext3, and an ext4
# volume whose journal must be replayed. go-busybox.img reads them.
EXT4_DISK = $(OUT)/ext4-disk
EXT4_DRIVES = -device qemu-xhci,id=xhci \
	-drive file=$(EXT4_DISK)1.img,format=raw,if=none,id=disk1 -device usb-storage,bus=xhci.0,port=1,drive=disk1 \
	-drive file=$(EXT4_DISK)2.img,format=raw,if=none,id=disk2 -device usb-storage,bus=xhci.0,port=2,drive=disk2 \
	-drive file=$(EXT4_DISK)3.img,format=raw,if=none,id=disk3 -device usb-storage,bus=xhci.0,port=3,drive=disk3
ext4-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory ext4-smoke-run; \
	else echo "EXT4 SMOKE SKIP (make busybox downloads and builds it)"; fi
ext4-smoke-run: $(BUILD)/go-busybox.img
	tests/ext4/disks.sh make $(EXT4_DISK)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(EXT4_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/ext4.txt 180 tests/smoke/keys/ext4.keys
	tests/ext4/disks.sh check $(EXT4_DISK)
# W57-S06: the power goes 12 times while Burrow works on an ext4 volume, on
# disks that lose what was not flushed (tests/powercut).
powercut-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory powercut-smoke-run; \
	else echo "POWERCUT SMOKE SKIP (make busybox downloads and builds it)"; fi
powercut-smoke-run: $(BUILD)/go-busybox.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" python3 -I tests/powercut/powercut.py $(BUILD)/go-busybox.img $(OUT)
# W57-S07: Burrow itself on ext4: accounts and logins, a home edited in two
# boots, GCC compiling, podman's layers and containers. (smoke.sh reads
# "ext4 volume" where the expect files name BURROWROOT's or BURROWHOME's.)
ext4-root-smoke:
	$(MAKE) --no-print-directory ROOT_FS=ext4 unix-smoke dev-smoke gcc-smoke pod-smoke
# W57-S08, M57: a Linux disk, and a pulled plug (tests/ext4demo/demo.py).
$(BUILD)/ext4demo.img: tests/ext4demo/day.sh $(wildcard $(GCC_LUA_TGZ) kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	mkdir -p $(BUILD)/ext4demo && cp tests/ext4demo/day.sh $(GCC_LUA_TGZ) $(BUILD)/ext4demo/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label ext4demo -size 40 ../$(BUILD)/ext4demo
ext4-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && [ -f $(GCC_LUA_TGZ) ]; then $(MAKE) --no-print-directory ext4-demo-smoke-run; \
	else echo "EXT4 DEMO SMOKE SKIP (make busybox ports gcc builds what it needs)"; fi
ext4-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/ext4demo.img $(wildcard tests/ext4demo/*.py tests/powercut/*.py)
	ROOT_FS=ext4 $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/ext4-demo-root.img 256M
	MEM=$(GCC_MEM) QEMU="$(QEMU)" python3 -I tests/ext4demo/demo.py $(BUILD)/go-unix.img $(OUT)/ext4-demo-root.img $(OUT) "$(EXT4_DEMO_SEED)" $(BUILD)/gcc-data.img $(BUILD)/ext4demo.img
exfat-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory exfat-smoke-run; \
	else echo "EXFAT SMOKE SKIP (make busybox downloads and builds it)"; fi
exfat-smoke-run: $(BUILD)/go-busybox.img $(BUILD)/mkexfat
	tests/exfat/cards.sh $(BUILD)/mkexfat $(EXFAT_CARD)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(EXFAT_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/exfat.txt 180 tests/smoke/keys/exfat.keys
	tests/exfat/check.sh $(BUILD)/mkexfat $(EXFAT_CARD)
	rm -f $(EXFAT_CARD)1.img $(EXFAT_CARD)2.img $(EXFAT_CARD)3.img

# /proc (W23-S01): busybox's process tools typed on go-busybox.img: ps,
# free, uptime, pidof and pkill on a spinning program (skips without make
# busybox).
proc-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory proc-smoke-run; \
	else echo "PROC SMOKE SKIP (make busybox downloads and builds it)"; fi
proc-smoke-run: $(BUILD)/go-busybox.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/proc.txt 90 tests/smoke/keys/proc.keys

# The network ports (W24-S01): `make net-ports` fetches mbedTLS, curl and a
# CA bundle once (scripts/net-ports.sh, sha256-pinned, ~/.cache/burrow-net)
# and builds them static for musl into build/net-root (needs make ports for
# the cross toolchain): the NETDATA disk, mounted at /opt/net, net.env
# joining every program's environment. `make net-census` takes curl's and
# busybox wget's system calls over TLS on the host. tls-smoke: busybox wget
# (its own TLS) and curl (mbedTLS) fetch from the host's TLS server on
# go-dev.img; curl checks the test CA, refuses another name and an unknown
# CA (skips without make busybox ports net-ports).
net-ports: | $(BUILD)
	scripts/net-ports.sh $(BUILD)/net-root
net-census: $(BUILD)/busybox
	tests/regression/census-net.sh $(BUILD)
NET_DRIVE := -drive file=$(BUILD)/net-data.img,format=raw,if=ide,index=1,media=disk
$(BUILD)/net-data.img: $(wildcard $(BUILD)/net-root/share/man/mandoc.db) $(BUILD)/net-root/bin/curl $(wildcard $(BUILD)/net-root/bin/netsurf $(BUILD)/net-root/bin/wireguard-go) user/net/net.env user/net/wg-quick $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	cp user/net/net.env $(BUILD)/net-root/net.env
	cp user/net/wg-quick $(BUILD)/net-root/bin/wg-quick
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label netdata -size 64 ../$(BUILD)/net-root
# W56-S05: a WireGuard tunnel to a peer on the host (tests/wg/peer, in a
# process of its own, no root): a split and a full one, wg-quick up and
# down, IPv4 and IPv6, DNS, speed; the card's traffic is kept and checked
# for anything in the clear (tests/wg/clear.py). Skips without make
# net-ports busybox, and where the peer's modules cannot be fetched.
wireguard-smoke:
	@if [ -f $(BUILD)/net-root/bin/wireguard-go ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory wireguard-smoke-run; \
	else echo "WIREGUARD SMOKE SKIP (make busybox ports net-ports builds what it needs)"; fi
$(BUILD)/wgpeer: $(wildcard tests/wg/peer/*)
	cd tests/wg/peer && CGO_ENABLED=0 $(GO) build -trimpath -o ../../../$@ .
wireguard-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/wgpeer tests/wg/session.sh $(call xp,tests/smoke/expect/wireguard.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" GO="$(GO)" tests/smoke/wireguard-smoke.sh $(BUILD) $(BUILD)/go-unix.img $(ROOT_TEST)

tls-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ] && [ -f $(BUILD)/net-root/bin/curl ]; then $(MAKE) --no-print-directory tls-smoke-run; \
	else echo "TLS SMOKE SKIP (make busybox ports net-ports builds what it needs)"; fi
tls-smoke-run: $(BUILD)/go-dev.img $(BUILD)/net-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NET_DRIVE)" tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev.img tls 120

# Python (W29-S01): `make python` fetches CPython 3.14, SQLite and zlib once
# (scripts/python.sh, sha256-pinned, ~/.cache/burrow-python), builds a build
# Python for the host and then CPython static for musl with every module in
# one python3 (needs make ports for the cross toolchain) into
# build/python-root: the PYDATA disk, mounted at /opt/python, python.env
# joining every program's environment. `make python-census` runs
# tests/py/census.py on the host under strace (kernel/proc's
# TestCensusPython checks each call is served).
python: | $(BUILD)
	scripts/python.sh $(BUILD)/python-root
# W30-S01: make gcc fetches (once, pinned, ~/.cache/burrow-gcc) binutils,
# GCC 14 with GMP, MPFR and MPC, and GNU make, and builds a cross GCC 14 and
# then the native toolchain, static for musl, into build/gcc-root: the
# GCCDATA disk (ext2: links and modes; scripts/mkext2.py), mounted at
# /opt/gcc with musl in /opt/gcc/sysroot (needs make ports). `make
# gcc-census` runs tests/gcc/list.sh on the host under strace (kernel/proc's
# TestCensusGcc checks each call is served).
gcc: | $(BUILD)
	scripts/gcc.sh $(BUILD)/gcc-root
gcc-census:
	tests/regression/census-gcc.sh $(BUILD)
GCC_DATA_SIZE ?= 512M
$(BUILD)/gcc-data.img: $(wildcard $(BUILD)/gcc-root/share/man/mandoc.db) $(BUILD)/gcc-root/bin/gcc user/gcc/gcc.env scripts/mkext2.py
	cp user/gcc/gcc.env $(BUILD)/gcc-root/gcc.env
	python3 scripts/mkext2.py $$(realpath $(BUILD)/gcc-root) GCCDATA $@ $(GCC_DATA_SIZE)
# W31-S01: make node fetches (once, pinned, ~/.cache/burrow-node) Node 24 LTS
# and builds it static for musl with W30's cross GCC (make gcc first) into
# build/node-root: the NODEDATA disk (ext2: npm's tree has links and modes),
# mounted at /opt/node. `make node-census` runs tests/node/census.js on the
# host under strace, jitless and with the JIT (kernel/proc's TestCensusNode
# checks each call is served).
node: | $(BUILD)
	scripts/node.sh $(BUILD)/node-root
# W34-S01: make git fetches (once, pinned, ~/.cache/burrow-dev) git 2.56 and
# builds it static for musl with the ports' cross toolchain, HTTPS through the
# net ports' libcurl over mbedTLS (make ports net-ports first), into
# build/dev-root: the DEVDATA disk (ext2: git's helpers are links), mounted at
# /opt/dev, first in a login's PATH. `make git-census` runs tests/git/list.sh
# on the host under strace (kernel/proc's TestCensusGit checks each call is
# served).
git: | $(BUILD)
	scripts/git.sh $(BUILD)/dev-root
git-census:
	tests/regression/census-git.sh $(BUILD)
# W34-S03: make nvim fetches (once, pinned, ~/.cache/burrow-dev) Neovim 0.12
# with its bundled dependencies and builds it with the ports' musl toolchain
# into the same build/dev-root: bin/nvim on musl's loader (it dlopens the
# tree-sitter parsers in lib/nvim/parser), its runtime in share/nvim (make
# ports first; cmake and ninja on the host). `make nvim-census` runs
# tests/nvim/census.lua headless and tests/nvim/pty.py (the terminal
# interface on a pty) under strace (kernel/proc's TestCensusNvim).
nvim: | $(BUILD)
	scripts/nvim.sh $(BUILD)/dev-root
nvim-census:
	tests/regression/census-nvim.sh $(BUILD)
# W34-S06: make tmux builds tmux 3.5a static for musl over libevent and
# ncurses, with terminfo entries in share/terminfo (scripts/tmux.sh); make
# fzf builds fzf 0.67 with the host's Go (scripts/fzf.sh); make rust-tools
# builds ripgrep 16 and fd 10.5 with rustup's stable Rust for musl
# (scripts/rust-tools.sh); all into build/dev-root, the DEVDATA disk, after
# make git (which empties bin/). make tmux-census drives tmux and fzf on
# ptys (tests/tmux/pty.py) and rg and fd on a tree (tests/tmux/search.sh)
# under strace (kernel/proc's TestCensusTmux).
tmux: | $(BUILD)
	scripts/tmux.sh $(BUILD)/dev-root
fzf: | $(BUILD)
	scripts/fzf.sh $(BUILD)/dev-root
rust-tools: | $(BUILD)
	scripts/rust-tools.sh $(BUILD)/dev-root
tmux-census:
	tests/regression/census-tmux.sh $(BUILD)
# W34-S06: make tmux-smoke (in make test) boots go-unix.img on a fresh ext2
# root with DEVDATA, the X disk and TMUXTESTS (tests/tmux at /mnt): rg and
# fd's checks, tmux split and detached on the console, attached again from
# st under dwm, fzf picking from rg's list into Neovim
# (tests/smoke/keys/tmux.keys; pixels in tests/smoke/expect/tmux.screen);
# e2fsck after.
TMUX_TESTS := tests/tmux/search.sh
$(BUILD)/tmux-tests.img: $(TMUX_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/tmux-tests && mkdir -p $(BUILD)/tmux-tests && cp $(TMUX_TESTS) $(BUILD)/tmux-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label tmuxtests -size 40 ../$(BUILD)/tmux-tests
TMUX_DRIVES = $(call virtio_drive,$(OUT)/tmux-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/tmux-tests.img)
tmux-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/tmux ] && [ -x $(BUILD)/dev-root/bin/rg ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory tmux-smoke-run; else echo "TMUX SMOKE SKIP (make busybox x11 xorg git nvim tmux fzf rust-tools)"; fi
tmux-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/x11-data.img $(BUILD)/tmux-tests.img
	cp $(ROOT_TEST) $(OUT)/tmux-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(TMUX_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/tmux.txt 400 tests/smoke/keys/tmux.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/tmux-root.img >/dev/null \
		&& echo "TMUX DISK PASS (e2fsck after tmux)" \
		|| { echo "TMUX SMOKE FAIL: e2fsck rejects $(OUT)/tmux-root.img"; exit 1; }
# W35-S04: make strace builds strace 7.3 static for musl onto the DEVDATA
# tree (scripts/strace.sh; after make git, which empties bin/). make
# strace-census runs strace on the host, itself under the host's strace,
# tracing tests/strace/fixed three ways and through tests/strace/check.sh
# (tests/regression/census-strace.sh; kernel/proc's TestCensusStrace).
strace: | $(BUILD)
	scripts/strace.sh $(BUILD)/dev-root
# W51-S04: make btop builds btop 1.4.8 static for musl with W30's cross GCC
# onto the DEVDATA tree (scripts/btop.sh; after make git), its themes in
# share/btop. make btop-census runs it on a pty on the host under strace,
# a busy loop killed from it (tests/regression/census-btop.sh,
# tests/btop/pty.py; kernel/proc's TestCensusBtop).
btop: | $(BUILD)
	scripts/btop.sh $(BUILD)/dev-root
btop-census:
	tests/regression/census-btop.sh $(BUILD)
# make btop-smoke (in make test): burrow on go-unix.img (a fresh ext2 root,
# DEVDATA, the X disk) runs btop on the console in tty mode and in st under
# dwm; each time a busy loop is killed from btop and the shell finds it gone
# (tests/smoke/keys/btop.keys, expect/btop.txt and .screen); e2fsck.
BTOP_DRIVES = $(call virtio_drive,$(OUT)/btop-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/x11-data.img)
# W51-S05 (M51): the quality-of-life demo (tests/smoke/keys/qol-demo.keys):
# go-unix-native-uefi.img under OVMF on q35 at the 1600x900 QEMU's EDID
# names, a fresh ext2 root with DEVDATA and the X disk: burrowfetch,
# scrollback, btop on the console and in st, Doom from st holding the
# keyboard, a restart by root and the first boot's log read after it;
# e2fsck, and both boots' logs checked from the host.
QOL_DRIVES = $(call virtio_drive,$(OUT)/qol-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/x11-data.img)
qol-demo-smoke:
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "QOL DEMO SKIP (no $(OVMF_CODE): apt install ovmf)"; \
	elif [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/btop ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/x11-root/bin/doom ]; then \
		$(MAKE) --no-print-directory qol-demo-smoke-run; else echo "QOL DEMO SKIP (make busybox x11 xorg doom git btop)"; fi
# BUG-0240: under KVM the guest's CPU is the host's, and btop's cpu box shows
# its model name, which qol-demo.screen's (1400,183) lands on: the name of the
# host where the check was made, so any host shows the same screen
QOL_CPU = $(if $(filter host,$(QEMU_CPU)),host$(comma)model-id=AMD Ryzen 7 3700X 8-Core Processor,$(QEMU_CPU))
qol-demo-smoke-run: $(BUILD)/go-unix-native-uefi.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/x11-data.img
	cp $(ROOT_TEST) $(OUT)/qol-root.img
	ALLOW_REBOOT=1 SMOKE_NAME=qol-demo MACHINE=q35 MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_CPU="$(QOL_CPU)" \
		QEMU_EXTRA="-vga none -device VGA,edid=on,xres=1600,yres=900 $(QOL_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix-native-uefi.img tests/smoke/expect/qol-demo.txt 900 tests/smoke/keys/qol-demo.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/qol-root.img >/dev/null \
		&& echo "QOL DISK PASS (e2fsck after two boots)" \
		|| { echo "QOL DEMO FAIL: e2fsck rejects $(OUT)/qol-root.img"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin"; \
	debugfs -R "cat /var/log/boot.log.1" $(OUT)/qol-root.img 2>/dev/null | tail -n 3 | grep -q '\[power\] INFO: reboot' && \
	debugfs -R "cat /var/log/boot.log" $(OUT)/qol-root.img 2>/dev/null | tail -n 3 | grep -q '\[console\] INFO: poweroff' \
		&& echo "QOL BOOTLOG PASS (boot.log.1 ends with the restart, boot.log with the power-off)" \
		|| { echo "QOL DEMO FAIL: the boot logs on $(OUT)/qol-root.img do not end as the two boots did"; exit 1; }
btop-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/btop ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory btop-smoke-run; else echo "BTOP SMOKE SKIP (make busybox x11 xorg git btop)"; fi
btop-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/x11-data.img
	cp $(ROOT_TEST) $(OUT)/btop-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(BTOP_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/btop.txt 420 tests/smoke/keys/btop.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/btop-root.img >/dev/null \
		&& echo "BTOP DISK PASS (e2fsck after btop)" \
		|| { echo "BTOP SMOKE FAIL: e2fsck rejects $(OUT)/btop-root.img"; exit 1; }
strace-census: $(BUILD)/strace-tests/fixed
	tests/regression/census-strace.sh $(BUILD)
# W42-S06: make util-linux builds lsblk, blkid and findmnt from util-linux
# 2.41.6 static for musl onto the DEVDATA tree (scripts/utillinux.sh; after
# make git, which empties bin/). make util-linux-census runs them on the
# host under strace (tests/regression/census-utillinux.sh; kernel/proc's
# TestCensusUtilLinux). make util-linux-smoke (in make test): root logs in on
# go-unix.img (a fresh ext2 root, DEVDATA, the ULTESTS disk: an MBR with a
# FAT32 partition holding tests/utillinux/check.sh and an empty one) and runs
# check.sh; tests/utillinux/compare.py wants every size, number, blkid key,
# label and mount as the host's sfdisk and the same blkid read them from the
# images (no loop devices without root); e2fsck afterwards (skips without
# make busybox ports git util-linux).
# W43-S01: make go-toolchain fetches (once, sha256-pinned, ~/.cache/burrow-go)
# the official go1.27.3 release for linux/amd64, the one go.mod's toolchain
# line builds the kernel with on the host, into build/go-root: GOROOT on the
# GODATA disk (ext2) at /opt/go, its go.env replaced by user/go-env/go.env
# (scripts/go-toolchain.sh; every program in it is static). make go-census
# runs tests/go/list.sh and a cold kernel build on the host under strace
# (tests/regression/census-go-tools.sh; kernel/proc's TestCensusGoTools).
go-toolchain: | $(BUILD)
	scripts/go-toolchain.sh $(BUILD)/go-root
go-census: $(BUILD)/kernel-version.txt
	tests/regression/census-go-tools.sh $(BUILD)
# W44-S02: make runtimes pins and unpacks Temurin JDK 25 (musl), the .NET 10
# SDK (linux-musl-x64) and Rust stable's musl host tools into
# ~/.cache/burrow-runtimes/root, which build/runtimes-root links to
# (scripts/runtimes.sh; only OpenSSL is built, shared, for the .NET SDK).
# make runtimes-census runs
# tests/runtimes/java.sh, dotnet.sh and rust.sh on the host under strace
# (tests/regression/census-runtimes.sh; kernel/proc's TestCensusJava,
# TestCensusDotnet, TestCensusRust; needs make gcc's musl libstdc++).
runtimes: | $(BUILD)
	scripts/runtimes.sh $(BUILD)/runtimes-root
# W48-S08: make avalonia-census runs only census-runtimes.sh's Avalonia list.
avalonia-census:
	CENSUS_ONLY=avalonia tests/regression/census-runtimes.sh $(BUILD)
runtimes-census:
	tests/regression/census-runtimes.sh $(BUILD)
# W48-S01: make dotnet makes the DOTNETDATA disk (build/dotnet-data.img,
# ext2, at /opt/dotnet): W44-S02's pinned .NET 10 SDK for linux-musl-x64,
# whole, with OpenSSL 3, the GTK stage's ICU 79 and W30's musl libstdc++ in
# its lib (scripts/dotnet.sh), into ~/.cache/burrow-dotnet/root, which
# build/dotnet-root links to; dotnet.env holds DOTNET_ROOT and the opt-outs,
# /etc/profile puts /opt/dotnet in PATH. make nuget-packages restores the
# templates the wave uses from nuget.org once into
# ~/.cache/burrow-dotnet/feed, pinned by tests/dotnet/nuget.sha256
# (scripts/nuget-packages.sh); tests/smoke/nuget-feed.py serves it.
DOTNET_CACHE ?= $(HOME)/.cache/burrow-dotnet
DOTNET_DATA_SIZE ?= 1G
DOTNET_GTK_LIB ?= $(HOME)/.cache/burrow-gtk/gtk-stage/opt/gtk/lib
dotnet: $(BUILD)/dotnet-data.img
$(BUILD)/dotnet-root/dotnet: scripts/dotnet.sh | $(BUILD)
	scripts/dotnet.sh $(BUILD)/runtimes-root $(DOTNET_GTK_LIB) $(BUILD)/gcc-root $(DOTNET_CACHE)/root
	ln -sfn $(DOTNET_CACHE)/root $(BUILD)/dotnet-root
$(BUILD)/dotnet-data.img: $(wildcard $(BUILD)/dotnet-root/share/man/mandoc.db) $(BUILD)/dotnet-root/dotnet scripts/mkext2.py
	python3 scripts/mkext2.py $(BUILD)/dotnet-root DOTNETDATA $@ $(DOTNET_DATA_SIZE)
nuget-packages: $(BUILD)/dotnet-root/dotnet
	scripts/nuget-packages.sh $(BUILD)/dotnet-root $(BUILD)/gcc-root
# W48-S03: make dotnet-tests-build: dotnet/runtime's library tests in
# tests/dotnet/test-list.txt at the commit that built the SDK's runtime,
# built in Microsoft's musl build container (docker) by
# scripts/dotnet-tests.sh into $(DOTNET_CACHE)/suite, which
# build/dotnet-suite links to. make dotnet-host-tests runs them on the
# host on the pinned SDK's runtime (tests/dotnet/run-tests.sh, a clean
# environment with dotnet.env's settings): build/dotnet-tests-host/, one
# xunit XML per assembly, the expected results; tests/dotnet/compare.py
# --summary counts them.
DOTNET_HOST_CONC ?= 4
DOTNET_HOST_WORK ?= /tmp/burrow-dotnet-tests-host
dotnet-tests-build: scripts/dotnet-tests.sh tests/dotnet/test-list.txt
	scripts/dotnet-tests.sh tests/dotnet/test-list.txt $(BUILD)/dotnet-suite
# W48-S04: each test starts through sigdfl (tests/dotnet/sigdfl.c, static
# for musl), every signal at its default, on the host and on Burrow alike.
$(BUILD)/dotnet-sigdfl: tests/dotnet/sigdfl.c | $(BUILD)
	$(MUSL_GCC) -static -O2 -Wall -Werror -o $@ $<
dotnet-host-tests: tests/dotnet/run-tests.sh tests/dotnet/compare.py $(BUILD)/dotnet-sigdfl
	@[ -f $(BUILD)/dotnet-suite/projects.txt ] && [ -x $(BUILD)/dotnet-root/dotnet ] \
		|| { echo "DOTNET HOST TESTS: make dotnet dotnet-tests-build first"; exit 1; }
	rm -rf $(DOTNET_HOST_WORK) $(BUILD)/dotnet-tests-host; mkdir -p $(DOTNET_HOST_WORK)/home
	DR=$$(readlink -f $(BUILD)/dotnet-root); \
	env -i PATH="$$DR:/usr/bin:/bin" HOME=$(DOTNET_HOST_WORK)/home \
		LD_LIBRARY_PATH="$(abspath $(BUILD)/gcc-root)/lib64:$$DR/lib" \
		OPENSSL_MODULES="$$DR/lib/ossl-modules" TZDIR="$$DR/share/zoneinfo" SIGDFL=$(abspath $(BUILD)/dotnet-sigdfl) \
		$$(grep -E '^[A-Z_]+=' $$DR/dotnet.env | grep -v -E '^(DOTNET_ROOT|TZDIR|OPENSSL_MODULES)=') \
		sh tests/dotnet/run-tests.sh "$$DR" $(abspath $(BUILD)/dotnet-suite) $(DOTNET_HOST_WORK)/work $(DOTNET_HOST_CONC)
	mkdir -p $(BUILD)/dotnet-tests-host
	cp $(DOTNET_HOST_WORK)/work/*.xml $(DOTNET_HOST_WORK)/work/*.log $(DOTNET_HOST_WORK)/work/done.txt $(BUILD)/dotnet-tests-host/
	python3 tests/dotnet/compare.py --summary $(BUILD)/dotnet-tests-host
# W48-S04, S05: make dotnet-tests (not in make test: long) runs a part of
# tests/dotnet/test-list.txt on Burrow (DOTNET_TESTS_PART: runtime, io or
# net; empty for all) through tests/dotnet/run-tests.sh, as burrow on
# go-unix.img (a fresh, sparse ext2 root of DOTNET_TESTS_ROOT_SIZE;
# DOTNETDATA; DOTNETSUITE, the ext2 disk of build/dotnet-suite, at
# /opt/dotnet-tests; the DOTNETRUN disk at /mnt with the script, the part
# DOTNET_TESTS_CONC and DOTNET_TESTS_LIMIT, each assembly's seconds),
# DOTNET_TESTS_SMP CPUs and DOTNET_TESTS_MEM; results go to
# $(OUT)/dotnet-tests-burrow-<part>, one folder per part; the
# xunit XML is read back with debugfs and tests/dotnet/compare.py wants
# every case of the part's assemblies that passed on the host
# (build/dotnet-tests-host, make dotnet-host-tests) to pass or be named in
# tests/dotnet/skips.txt. The regular-expression assembly alone takes 3.8 h
# under KVM (RISKS R-26), so each assembly may run 4.5 h.
DOTNET_TESTS_PART ?= runtime
DOTNET_TESTS_CONC ?= 4
DOTNET_TESTS_SMP ?= 8
DOTNET_TESTS_MEM ?= 8G
DOTNET_TESTS_ROOT_SIZE ?= 8G
DOTNET_TESTS_TIMEOUT ?= 28800
DOTNET_TESTS_LIMIT ?= 16200
DOTNET_SUITE_SIZE ?= 600M
DOTNET_BURROW_WORK = $(OUT)/dotnet-tests-burrow-$(or $(DOTNET_TESTS_PART),all)
$(BUILD)/dotnet-suite.img: scripts/dotnet-tests.sh scripts/mkext2.py tests/dotnet/test-list.txt
	@[ -f $(BUILD)/dotnet-suite/projects.txt ] || { echo "dotnet-suite.img: make dotnet-tests-build first"; exit 1; }
	python3 scripts/mkext2.py $$(readlink -f $(BUILD)/dotnet-suite) DOTNETSUITE $@ $(DOTNET_SUITE_SIZE)
DOTNET_RUN_DRIVES = $(call virtio_drive,$(OUT)/dotnet-tests-root.img) $(call virtio_drive,$(BUILD)/dotnet-data.img) \
	$(call virtio_drive,$(BUILD)/dotnet-suite.img) $(call virtio_drive,$(OUT)/dotnet-run.img)
dotnet-tests: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dotnet-data.img $(BUILD)/dotnet-suite.img \
		tests/dotnet/run-tests.sh tests/dotnet/run-as-host.sh tests/dotnet/compare.py tests/dotnet/skips.txt $(BUILD)/dotnet-sigdfl
	@[ -f $(BUILD)/dotnet-tests-host/done.txt ] || { echo "DOTNET TESTS: make dotnet-host-tests first"; exit 1; }
	rm -rf $(OUT)/dotnet-run $(DOTNET_BURROW_WORK) && mkdir -p $(OUT)/dotnet-run $(DOTNET_BURROW_WORK)
	cp tests/dotnet/run-tests.sh tests/dotnet/run-as-host.sh $(BUILD)/dotnet-sigdfl $(OUT)/dotnet-run/ && mv $(OUT)/dotnet-run/dotnet-sigdfl $(OUT)/dotnet-run/sigdfl
	echo '$(DOTNET_TESTS_PART)' > $(OUT)/dotnet-run/part; echo $(DOTNET_TESTS_CONC) > $(OUT)/dotnet-run/conc
	echo $(DOTNET_TESTS_LIMIT) > $(OUT)/dotnet-run/limit
	cd kernel && $(GO) run ./cmd/mkfat -o $(abspath $(OUT))/dotnet-run.img -label dotnetrun -size 40 $(abspath $(OUT))/dotnet-run
	rm -f $(OUT)/dotnet-tests-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/dotnet-tests-root.img $(DOTNET_TESTS_ROOT_SIZE)
	SMP=$(DOTNET_TESTS_SMP) MEM=$(DOTNET_TESTS_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOTNET_RUN_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/dotnet-tests.txt $(DOTNET_TESTS_TIMEOUT) \
		tests/smoke/keys/dotnet-tests.keys > $(OUT)/dotnet-tests-smoke.out 2>&1; boot=$$?; tail -3 $(OUT)/dotnet-tests-smoke.out; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'rdump /home/burrow/dt $(abspath $(DOTNET_BURROW_WORK))' $(OUT)/dotnet-tests-root.img >/dev/null 2>&1; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/dt.out' $(OUT)/dotnet-tests-root.img > $(DOTNET_BURROW_WORK)/dt.out 2>/dev/null; \
	cat $(DOTNET_BURROW_WORK)/dt/done.txt; \
	projects=$$(awk -v part='$(DOTNET_TESTS_PART)' 'NF && (part == "" || $$2 == part || $$1 == part) { print $$1 }' $(BUILD)/dotnet-suite/projects.txt | paste -sd,); \
	python3 tests/dotnet/compare.py $(BUILD)/dotnet-tests-host $(DOTNET_BURROW_WORK)/dt tests/dotnet/skips.txt "$$projects" && exit $$boot
# W48-S02: make dotnet-smoke (in make test): burrow logs in on go-unix.img
# (a fresh 1 GiB ext2 root; DOTNETDATA at /opt/dotnet; DEVDATA for gdb;
# DOTNETTESTS at /mnt with tests/dotnet's check.sh and checks program, the
# census's list and the host's lines for each) and runs tests/dotnet/check.sh
# with the host's NuGet feed (tests/smoke/dotnet-smoke.sh, nuget-feed.py):
# dotnet --info, the census's list, the checks program built and run, and
# createdump's core opened by gdb, each as on the host
# (tests/smoke/keys/dotnet.keys, tests/smoke/expect/dotnet.txt); e2fsck after.
DOTNET_ROOT_SIZE ?= 1G
DOTNET_MEM ?= 2G
# W48-S09, S10: Avalonia's packages unpack to 1.2 GB in ~/.nuget (SkiaSharp's
# and HarfBuzzSharp's natives for every platform), so the smokes that restore
# it get a bigger root; the demo runs Kestrel, PowerShell, Avalonia and X at once.
DOTNET_GUI_ROOT_SIZE ?= 3G
DOTNET_GUI_MEM ?= 3G
DOTNET_TESTS := tests/dotnet/check.sh tests/dotnet/checks/Program.cs tests/dotnet/checks/checks.csproj \
	tests/runtimes/dotnet.sh tests/runtimes/dotnet/Program.cs
$(BUILD)/dotnet-tests.img: $(DOTNET_TESTS) $(BUILD)/dotnet-root/dotnet tests/smoke/nuget-feed.py \
		$(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/dotnet-tests && mkdir -p $(BUILD)/dotnet-tests/census $(BUILD)/dotnet-tests/checks
	cp tests/dotnet/check.sh tests/runtimes/dotnet.sh $(BUILD)/dotnet-tests/
	cp tests/runtimes/dotnet/Program.cs $(BUILD)/dotnet-tests/census/
	cp tests/dotnet/checks/Program.cs tests/dotnet/checks/checks.csproj $(BUILD)/dotnet-tests/checks/
	port=$$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'); \
	python3 tests/smoke/nuget-feed.py $$port $(DOTNET_CACHE)/feed http://127.0.0.1:$$port 2>/dev/null & feed=$$!; \
	sleep 1; DR=$$(readlink -f $(BUILD)/dotnet-root); mkdir -p /tmp/burrow-dotnet-check-home; \
	env -i PATH="$$DR:/usr/bin:/bin" HOME=/tmp/burrow-dotnet-check-home TMPDIR=/tmp \
		LD_LIBRARY_PATH="$(abspath $(BUILD)/gcc-root)/lib64:$$DR/lib" DOTNET_ROOT="$$DR" \
		OPENSSL_MODULES="$$DR/lib/ossl-modules" \
		$$(grep -E '^[A-Z_]+=' $$DR/dotnet.env | grep -v -E '^(DOTNET_ROOT|TZDIR|OPENSSL_MODULES)=') \
		sh tests/dotnet/check.sh $(abspath $(BUILD)/dotnet-tests) /tmp/burrow-dotnet-check-host \
		http://127.0.0.1:$$port/v3/index.json 5089 host > $(BUILD)/dotnet-check-host.txt 2>&1; \
	kill $$feed; rm -rf /tmp/burrow-dotnet-check-host /tmp/burrow-dotnet-check-home
	@grep -q '^dn: checks done' $(BUILD)/dotnet-check-host.txt && ! grep -q 'dn: .* FAIL' $(BUILD)/dotnet-check-host.txt \
		|| { cat $(BUILD)/dotnet-check-host.txt; exit 1; }
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label dotnettests -size 40 ../$(BUILD)/dotnet-tests
DOTNET_DRIVES = $(call virtio_drive,$(OUT)/dotnet-root.img) $(call virtio_drive,$(BUILD)/dotnet-data.img) \
	$(call virtio_drive,$(BUILD)/dev-data.img) $(call virtio_drive,$(BUILD)/dotnet-tests.img)
dotnet-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/runtimes-root/dotnet/dotnet ] && [ -d $(DOTNET_CACHE)/feed ] \
		&& [ -x $(BUILD)/dev-root/bin/gdb ]; then \
		$(MAKE) --no-print-directory dotnet-smoke-run; \
	else echo "DOTNET SMOKE SKIP (make busybox runtimes gtk gdb dotnet nuget-packages)"; fi
dotnet-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dotnet-data.img $(BUILD)/dev-data.img $(BUILD)/dotnet-tests.img
	rm -f $(OUT)/dotnet-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/dotnet-root.img $(DOTNET_ROOT_SIZE)
	MEM=$(DOTNET_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOTNET_DRIVES)" DOTNET_CACHE=$(DOTNET_CACHE) tests/smoke/dotnet-smoke.sh 900
	@! grep -a 'dn: .* FAIL' $(OUT)/smoke-dotnet.log || { echo "DOTNET SMOKE FAIL: a check failed"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/dotnet-root.img >/dev/null \
		&& echo "DOTNET DISK PASS (e2fsck after .NET on the root)" \
		|| { echo "DOTNET SMOKE FAIL: e2fsck rejects $(OUT)/dotnet-root.img"; exit 1; }
# W48-S06: make dotnet-net-smoke (in make test): root on go-busybox-dhcp.img
# (DHCP; DOTNETDATA; the DOTNETNET disk of tests/dotnet/net at /mnt/net)
# builds tests/dotnet/net/NetCheck on Burrow with no package source and
# runs it against net-smoke.sh's servers: HttpClient over HTTP and HTTPS
# trusting only the test CA, another name and the system's roots refused,
# TCP and Unix echo servers with 64 clients each, lookups; then builds
# tests/dotnet/net/Serve and serves the disk with Kestrel on 8000 and 8443,
# which tests/smoke/dotnet-net-host.py fetches over both through hostfwd
# (tests/smoke/dotnet-net.sh, keys/dotnet-net.keys, expect/dotnet-net.txt).
DOTNET_NET_TESTS := $(shell find tests/dotnet/net -type f 2>/dev/null)
$(BUILD)/dotnet-net.img: $(DOTNET_NET_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/dotnet-net && mkdir -p $(BUILD)/dotnet-net && cp -R tests/dotnet/net $(BUILD)/dotnet-net/net
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label dotnetnet -size 40 ../$(BUILD)/dotnet-net
DOTNET_NET_DRIVES = $(call virtio_drive,$(BUILD)/dotnet-data.img) $(call virtio_drive,$(BUILD)/dotnet-net.img)
dotnet-net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/runtimes-root/dotnet/dotnet ]; then \
		$(MAKE) --no-print-directory dotnet-net-smoke-run; \
	else echo "DOTNET NET SMOKE SKIP (make busybox runtimes gtk dotnet)"; fi
dotnet-net-smoke-run: $(BUILD)/go-busybox-dhcp.img $(BUILD)/dotnet-data.img $(BUILD)/dotnet-net.img
	MEM=$(DOTNET_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOTNET_NET_DRIVES)" tests/smoke/dotnet-net.sh $(BUILD) $(BUILD)/go-busybox-dhcp.img 900
# W48-S07: make pwsh-smoke (in make test): tests/runtimes/pwsh.sh runs on the
# host with DOTNETDATA's pwsh against a loopback http.server for the expected
# lines (in $(OUT)/pwsh-host, which pwsh.sh empties); then burrow on
# go-unix.img (a fresh ext2 root; DOTNETDATA; the X disk; PWSHTESTS of
# pwsh.sh at /mnt) runs it with busybox httpd serving the same file, and
# tests/go/compare.py -prefix ps wants the host's lines; pwsh's prompt
# answers on the console and in st under dwm (keys/pwsh.keys,
# expect/pwsh.txt, pwsh.screen); e2fsck afterwards.
$(BUILD)/pwsh-tests.img: tests/runtimes/pwsh.sh $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	mkdir -p $(BUILD)/pwsh-tests && cp tests/runtimes/pwsh.sh $(BUILD)/pwsh-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label pwshtests -size 40 ../$(BUILD)/pwsh-tests
PWSH_DRIVES = $(call virtio_drive,$(OUT)/pwsh-root.img) $(call virtio_drive,$(BUILD)/dotnet-data.img) \
	$(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/pwsh-tests.img)
pwsh-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dotnet-root/powershell/pwsh ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory pwsh-smoke-run; \
	else echo "PWSH SMOKE SKIP (make busybox x11 xorg runtimes gtk dotnet)"; fi
pwsh-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dotnet-data.img $(BUILD)/x11-data.img $(BUILD)/pwsh-tests.img tests/go/compare.py
	cp -f /dev/null $(OUT)/pwsh-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/pwsh-root.img $(DOTNET_ROOT_SIZE)
	w=$(OUT)/pwsh-host && DR=$$(readlink -f $(BUILD)/dotnet-root) && mkdir -p $$w/www $$w/home && \
	echo hello from the census > $$w/www/hello.txt && \
	port=$$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])') && \
	{ python3 -m http.server -b 127.0.0.1 -d $$w/www $$port >/dev/null 2>&1 & srv=$$!; } && \
	for i in $$(seq 50); do curl -fs http://127.0.0.1:$$port/hello.txt >/dev/null && break; sleep 0.1; done; \
	env -i PATH="$$DR/powershell:/usr/bin:/bin" HOME=$$w/home LD_LIBRARY_PATH="$(abspath $(BUILD)/gcc-root)/lib64:$$DR/lib" \
		POWERSHELL_TELEMETRY_OPTOUT=1 POWERSHELL_UPDATECHECK=Off \
		sh tests/runtimes/pwsh.sh tests/runtimes $$w/work http://127.0.0.1:$$port/hello.txt > $(OUT)/pwsh-host.txt 2>&1; \
	s=$$?; kill $$srv; [ $$s = 0 ] || { cat $(OUT)/pwsh-host.txt; echo "PWSH SMOKE FAIL: the host's run failed"; exit 1; }
	MEM=$(DOTNET_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(PWSH_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/pwsh.txt 1200 tests/smoke/keys/pwsh.keys
	python3 tests/go/compare.py -prefix ps -label PWSH $(OUT)/pwsh-host.txt $(OUT)/smoke-pwsh.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/pwsh-root.img >/dev/null \
		&& echo "PWSH DISK PASS (e2fsck after PowerShell)" \
		|| { echo "PWSH SMOKE FAIL: e2fsck rejects $(OUT)/pwsh-root.img"; exit 1; }
# W48-S09: make avalonia-smoke (in make test): burrow on go-unix.img (a
# fresh ext2 root; the X, GTK and DOTNETDATA disks; AVTESTS of
# tests/dotnet/avalonia at /mnt; the tablet) builds the program from the
# host's feed (tests/smoke/dotnet-smoke.sh's second argument) and runs it in
# dwm: typed text and the tablet's click on Go, each a waitpixel
# (keys/avalonia.keys, expect/avalonia.txt, avalonia.screen); e2fsck.
AVALONIA_TESTS := $(shell find tests/dotnet/avalonia -type f) tests/dotnet/avalonia-build.sh
$(BUILD)/avalonia-tests.img: $(AVALONIA_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	mkdir -p $(BUILD)/avalonia-tests && cp $(AVALONIA_TESTS) $(BUILD)/avalonia-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label avtests -size 40 ../$(BUILD)/avalonia-tests
AVALONIA_DRIVES = $(call virtio_drive,$(OUT)/avalonia-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/dotnet-data.img) \
	$(call virtio_drive,$(BUILD)/avalonia-tests.img) $(TABLET_DEV)
avalonia-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/gtk-root/lib/libSM.so.6 ] \
		&& [ -x $(BUILD)/dotnet-root/dotnet ] && [ -d $(DOTNET_CACHE)/feed ]; then \
		$(MAKE) --no-print-directory avalonia-smoke-run; \
	else echo "AVALONIA SMOKE SKIP (make busybox x11 xorg gtk runtimes dotnet nuget-packages)"; fi
avalonia-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/dotnet-data.img $(BUILD)/avalonia-tests.img
	cp -f /dev/null $(OUT)/avalonia-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/avalonia-root.img $(DOTNET_GUI_ROOT_SIZE)
	MEM=$(DOTNET_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(AVALONIA_DRIVES)" DOTNET_CACHE=$(DOTNET_CACHE) tests/smoke/dotnet-smoke.sh 900 avalonia
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/avalonia-root.img >/dev/null \
		&& echo "AVALONIA DISK PASS (e2fsck after Avalonia on the root)" \
		|| { echo "AVALONIA SMOKE FAIL: e2fsck rejects $(OUT)/avalonia-root.img"; exit 1; }
# The M48 demo (W48-S10, in make test): tests/smoke/dotnet-demo.sh, burrow
# on go-unix.img (a fresh ext2 root; the X, GTK and DOTNETDATA disks; DNDEMO
# of tests/dotnet/demo at /mnt; the tablet) tests and builds the solution
# from the host's feed, then in dwm Demo.Web fetches over HTTPS from
# net-smoke.sh's TLS server and counts primes on every CPU, demo.ps1 checks
# its report and Demo.View shows it; tests/smoke/dotnetdemo-host.py checks
# the report through hostfwd (keys/dotnet-demo.keys, expect/dotnet-demo.txt,
# dotnet-demo.screen); e2fsck afterwards.
DOTNET_DEMO_FILES := $(shell find tests/dotnet/demo -type f)
$(BUILD)/dotnet-demo.img: $(DOTNET_DEMO_FILES) tests/dotnet/demo-setup.sh $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	mkdir -p $(BUILD)/dotnet-demo && cp -R tests/dotnet/demo/. $(BUILD)/dotnet-demo/ && cp tests/dotnet/demo-setup.sh $(BUILD)/dotnet-demo/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label dndemo -size 40 ../$(BUILD)/dotnet-demo
DOTNET_DEMO_DRIVES = $(call virtio_drive,$(OUT)/dotnet-demo-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/dotnet-data.img) \
	$(call virtio_drive,$(BUILD)/dotnet-demo.img) $(TABLET_DEV)
dotnet-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/gtk-root/lib/libSM.so.6 ] \
		&& [ -x $(BUILD)/dotnet-root/pwsh ] && [ -d $(DOTNET_CACHE)/feed ]; then \
		$(MAKE) --no-print-directory dotnet-demo-smoke-run; \
	else echo "DOTNET DEMO SMOKE SKIP (make busybox x11 xorg gtk runtimes dotnet nuget-packages)"; fi
dotnet-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/dotnet-data.img $(BUILD)/dotnet-demo.img
	cp -f /dev/null $(OUT)/dotnet-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/dotnet-demo-root.img $(DOTNET_GUI_ROOT_SIZE)
	MEM=$(DOTNET_GUI_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOTNET_DEMO_DRIVES)" DOTNET_CACHE=$(DOTNET_CACHE) \
		tests/smoke/dotnet-demo.sh $(BUILD) $(BUILD)/go-unix.img 1800
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/dotnet-demo-root.img >/dev/null \
		&& echo "DOTNET DEMO DISK PASS (e2fsck after the demo)" \
		|| { echo "DOTNET DEMO SMOKE FAIL: e2fsck rejects $(OUT)/dotnet-demo-root.img"; exit 1; }
# W48-S10: make dotnet-bench (not in make test): tests/dotnet/bench built
# once on the host (offline: the SDK's own packs) onto the DNBENCH disk,
# then the same Bench.dll on go-busybox.img with DOTNETDATA and on the host
# on four CPUs; tests/smoke/dotnet-budgets.py compares start-up, a JIT loop,
# the collectors' mean pauses, loopback HTTP and the parallel speed-up.
DOTNET_BENCH_SRC := $(wildcard tests/dotnet/bench/*.cs tests/dotnet/bench/*.csproj)
$(BUILD)/dotnet-bench.img: $(DOTNET_BENCH_SRC) $(BUILD)/dotnet-data.img $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	mkdir -p $(BUILD)/dotnet-bench-src $(BUILD)/dotnet-bench-home && cp $(DOTNET_BENCH_SRC) $(BUILD)/dotnet-bench-src/
	printf '<configuration><packageSources><clear /></packageSources></configuration>\n' > $(BUILD)/dotnet-bench-src/nuget.config
	DR=$$(readlink -f $(BUILD)/dotnet-root) && env -i PATH="$$DR:/usr/bin:/bin" HOME=$(abspath $(BUILD))/dotnet-bench-home \
		LD_LIBRARY_PATH="$(abspath $(BUILD)/gcc-root)/lib64:$$DR/lib" DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1 \
		NUGET_PACKAGES=$(abspath $(BUILD))/dotnet-bench-home/packages \
		"$$DR/dotnet" build $(BUILD)/dotnet-bench-src -c Release -nologo -v q --disable-build-servers -o $(BUILD)/dotnet-bench
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label dnbench -size 40 ../$(BUILD)/dotnet-bench
DOTNET_BENCH_DRIVES = $(call virtio_drive,$(BUILD)/dotnet-data.img) $(call virtio_drive,$(BUILD)/dotnet-bench.img)
dotnet-bench: $(BUILD)/go-busybox.img $(BUILD)/dotnet-data.img $(BUILD)/dotnet-bench.img
	MEM=$(DOTNET_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOTNET_BENCH_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/dotnet-bench.txt 1800 tests/smoke/keys/dotnet-bench.keys
	DR=$$(readlink -f $(BUILD)/dotnet-root) && cd /tmp && env -i PATH="$$DR:/usr/bin:/bin" HOME=/tmp \
		LD_LIBRARY_PATH="$(abspath $(BUILD)/gcc-root)/lib64:$$DR/lib" DOTNET_ROOT="$$DR" DOTNET_CLI_TELEMETRY_OPTOUT=1 \
		taskset -c 0-3 "$$DR/dotnet" $(abspath $(BUILD))/dotnet-bench/Bench.dll > $(abspath $(OUT))/dotnetbench-host.txt
	python3 tests/smoke/dotnet-budgets.py $(OUT)/smoke-dotnet-bench.log $(OUT)/dotnetbench-host.txt
GO_DATA_SIZE ?= 384M
$(BUILD)/go-data.img: $(BUILD)/go-root/bin/go user/go-env/go.env scripts/mkext2.py
	cp user/go-env/go.env $(BUILD)/go-root/go.env
	python3 scripts/mkext2.py $(BUILD)/go-root GODATA $@ $(GO_DATA_SIZE)
# W54-S01: make rust makes the RUSTDATA disk (build/rust-data.img, ext2, at
# /opt/rust): W44-S02's pinned Rust release for musl without LLVM's own
# tools (scripts/rust.sh), bin/cc a link to GCCDATA's gcc, rust.env.
# make rust-census runs tests/rust's lists on the host under strace
# (tests/regression/census-rust-tools.sh; kernel/proc's TestCensusRust).
# make rust-smoke (in make test): burrow on go-unix.img (a fresh 2 GiB ext2
# root; RUSTDATA; GCCDATA; the RUSTTESTS disk of tests/rust at /mnt) runs
# tests/rust/list.sh, cargo.sh (S02) and crates.sh (S03: crates from
# tests/smoke/crate-registry.py on the host); their "rs: " lines must be
# those of the host's run with the same release and the same gcc
# (tests/smoke/rust.sh, scripts/rust-host.sh; a new directory under /tmp each
# time, which it leaves); e2fsck afterwards.
# W54-S03: make rust-crates fetches (once, each checked against its lock's
# checksum, ~/.cache/burrow-rust) tests/rust/crates' and ripgrep's crates
# (scripts/rust-crates.py): the registry's tree, and build/rust-src, ripgrep
# at scripts/rust-tools.sh's pin (make rust-tools first), its crates vendored.
# W54-S04: make rust-build-smoke (in make test): burrow builds ripgrep from
# the RUSTSRC disk with tests/rust/ripgrep.sh; the binary must be the host's
# byte for byte (build/rust-rg-host.txt, made once per input).
.PHONY: rust rust-census rust-smoke rust-smoke-run rust-crates rust-build-smoke rust-build-smoke-run
RUST_CACHE ?= $(HOME)/.cache/burrow-rust
RUST_RG ?= $(HOME)/.cache/burrow-dev/src/ripgrep-16.0.0
RUST_DATA_SIZE ?= 1G
RUST_SMOKE_MEM ?= 4G
rust: $(BUILD)/rust-data.img
$(BUILD)/rust-root/bin/cargo: scripts/rust.sh user/rust-env/rust.env | $(BUILD)
	scripts/rust.sh $(BUILD)/runtimes-root $(BUILD)/rust-root
$(BUILD)/rust-data.img: $(wildcard $(BUILD)/rust-root/share/man/mandoc.db) $(BUILD)/rust-root/bin/cargo scripts/mkext2.py
	python3 scripts/mkext2.py $(BUILD)/rust-root RUSTDATA $@ $(RUST_DATA_SIZE)
rust-census:
	tests/regression/census-rust-tools.sh $(BUILD)
RUST_TESTS := $(shell find tests/rust -type f 2>/dev/null)
$(BUILD)/rust-tests.img: $(RUST_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label rusttests -size 40 ../tests/rust
RUST_SMOKE_DRIVES = $(call virtio_drive,$(OUT)/rust-test-root.img) $(call virtio_drive,$(BUILD)/rust-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/rust-tests.img)
rust-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/rust-root/bin/cargo ] && [ -f $(BUILD)/gcc-data.img ] && [ -d $(RUST_CACHE)/registry/index ]; then \
		$(MAKE) --no-print-directory rust-smoke-run; \
	else echo "RUST SMOKE SKIP (make busybox gcc runtimes rust rust-crates builds what it needs)"; fi
rust-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/rust-data.img $(BUILD)/gcc-data.img $(BUILD)/rust-tests.img tests/go/compare.py scripts/rust-host.sh tests/smoke/rust.sh tests/smoke/crate-registry.py
	@MAKEFLAGS=k scripts/rust-host.sh $(BUILD) sh -c 'test -z "$${MAKEFLAGS+set}"' \
		&& echo "BUG-0277 PASS (the host's Rust builds see none of make's flags)" \
		|| { echo "RUST SMOKE FAIL: BUG-0277, make's flags reach the host's Rust builds"; exit 1; }
	$(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/rust-test-root.img 2G
	MEM=$(RUST_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RUST_SMOKE_DRIVES) $(FIXED_RTC)" \
		tests/smoke/rust.sh $(BUILD) $(RUST_CACHE)/registry $(BUILD)/go-unix.img 1800
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/rust-test-root.img >/dev/null \
		&& echo "RUST DISK PASS (e2fsck after Rust on the root)" \
		|| { echo "RUST SMOKE FAIL: e2fsck finds errors in rust-test-root.img"; exit 1; }
rust-crates: | $(BUILD)
	@[ -f $(RUST_RG)/Cargo.lock ] || { echo "rust-crates: no ripgrep source in $(RUST_RG) (make rust-tools fetches it)"; exit 1; }
	python3 scripts/rust-crates.py registry $(RUST_CACHE)/registry tests/rust/crates/Cargo.lock
	mkdir -p $(BUILD)/rust-src/vendor $(BUILD)/rust-src/ripgrep && cp -R $(RUST_RG)/. $(BUILD)/rust-src/ripgrep/
	python3 scripts/rust-crates.py vendor $(BUILD)/rust-src/vendor $(RUST_RG)/Cargo.lock
	touch $(BUILD)/rust-src/ready
$(BUILD)/rust-src.img: $(wildcard $(BUILD)/rust-src/ready) scripts/mkext2.py
	python3 scripts/mkext2.py $(BUILD)/rust-src RUSTSRC $@ 256M
$(BUILD)/rust-rg-host.txt: tests/rust/ripgrep.sh scripts/rust-host.sh $(BUILD)/rust-root/bin/cargo $(BUILD)/rust-src.img
	w=$$(mktemp -d /tmp/burrow-rg.XXXXXX) && scripts/rust-host.sh $(BUILD) sh tests/rust/ripgrep.sh $(abspath $(BUILD))/rust-src $$w/rg > $@.part 2>&1 && mv $@.part $@
RUST_BUILD_DRIVES = $(call virtio_drive,$(OUT)/rust-build-root.img) $(call virtio_drive,$(BUILD)/rust-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/rust-tests.img) $(call virtio_drive,$(BUILD)/rust-src.img)
rust-build-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/rust-root/bin/cargo ] && [ -f $(BUILD)/gcc-data.img ] && [ -f $(BUILD)/rust-src/ready ]; then \
		$(MAKE) --no-print-directory rust-build-smoke-run; \
	else echo "RUST BUILD SMOKE SKIP (make busybox gcc runtimes rust rust-crates builds what it needs)"; fi
rust-build-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/rust-data.img $(BUILD)/gcc-data.img $(BUILD)/rust-tests.img $(BUILD)/rust-src.img $(BUILD)/rust-rg-host.txt tests/go/compare.py
	$(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/rust-build-root.img 2G
	MEM=$(RUST_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RUST_BUILD_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/rust-build.txt 3600 tests/smoke/keys/rust-build.keys
	python3 tests/go/compare.py -prefix rg -label RIPGREP $(BUILD)/rust-rg-host.txt $(OUT)/smoke-rust-build.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/rust-build-root.img >/dev/null \
		&& echo "RUST BUILD DISK PASS (e2fsck after ripgrep's build)" \
		|| { echo "RUST BUILD SMOKE FAIL: e2fsck finds errors in rust-build-root.img"; exit 1; }
# W54-S05: make rust-tests (in make test): the tests of every crate in
# ripgrep's workspace, built and run by tests/rust/rg-tests.sh on Burrow and
# on the host (build/rust-rt-host.txt, made once per input), compared test by
# test but for the ones tests/rust/skips.txt names.
.PHONY: rust-tests rust-tests-run
$(BUILD)/rust-rt-host.txt: tests/rust/rg-tests.sh tests/rust/skips.txt scripts/rust-host.sh $(BUILD)/rust-root/bin/cargo $(BUILD)/rust-src.img
	w=$$(mktemp -d /tmp/burrow-rt.XXXXXX) && scripts/rust-host.sh $(BUILD) sh tests/rust/rg-tests.sh $(abspath tests/rust) $(abspath $(BUILD))/rust-src $$w/rt > $@.part 2>&1 && mv $@.part $@
RUST_TESTS_DRIVES = $(call virtio_drive,$(OUT)/rust-tests-root.img) $(call virtio_drive,$(BUILD)/rust-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/rust-tests.img) $(call virtio_drive,$(BUILD)/rust-src.img)
rust-tests:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/rust-root/bin/cargo ] && [ -f $(BUILD)/gcc-data.img ] && [ -f $(BUILD)/rust-src/ready ]; then \
		$(MAKE) --no-print-directory rust-tests-run; \
	else echo "RUST TESTS SKIP (make busybox gcc runtimes rust rust-crates builds what it needs)"; fi
rust-tests-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/rust-data.img $(BUILD)/gcc-data.img $(BUILD)/rust-tests.img $(BUILD)/rust-src.img $(BUILD)/rust-rt-host.txt tests/go/compare.py
	$(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/rust-tests-root.img 4G
	MEM=$(RUST_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RUST_TESTS_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/rust-tests.txt 3600 tests/smoke/keys/rust-tests.keys
	python3 tests/go/compare.py -prefix rt -label "RIPGREP TESTS" $(BUILD)/rust-rt-host.txt $(OUT)/smoke-rust-tests.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/rust-tests-root.img >/dev/null \
		&& echo "RUST TESTS DISK PASS (e2fsck after ripgrep's tests)" \
		|| { echo "RUST TESTS FAIL: e2fsck finds errors in rust-tests-root.img"; exit 1; }
# W54-S06: make rust-demo-smoke is M54's demo: the three jobs above, each in
# make test on its own (crates from a registry and a program with C in it;
# ripgrep byte for byte, cold and warm; its own tests). make rust-bench (not
# in make test): tests/rust/bench.sh on the host's CPUs 0-3 and on Burrow,
# within tests/smoke/rust-budgets.py's multiples of the host's times.
.PHONY: rust-demo-smoke rust-bench
rust-demo-smoke: rust-smoke rust-build-smoke rust-tests
RUST_BENCH_DRIVES = $(call virtio_drive,$(OUT)/rust-bench-root.img) $(call virtio_drive,$(BUILD)/rust-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/rust-tests.img) $(call virtio_drive,$(BUILD)/rust-src.img)
rust-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/rust-data.img $(BUILD)/gcc-data.img $(BUILD)/rust-tests.img $(BUILD)/rust-src.img tests/smoke/rust-budgets.py
	$(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/rust-bench-root.img 2G
	w=$$(mktemp -d /tmp/burrow-rust-bench.XXXXXX) && taskset -c 0-3 scripts/rust-host.sh $(BUILD) sh tests/rust/bench.sh $(abspath $(BUILD))/rust-src $$w/bench > $(OUT)/rust-bench-host.txt 2>&1
	MEM=$(RUST_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RUST_BENCH_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/rust-bench.txt 1800 tests/smoke/keys/rust-bench.keys
	python3 tests/smoke/rust-budgets.py $(OUT)/rust-bench-host.txt $(OUT)/smoke-rust-bench.log $(ACCEL)
# W43-S03: make go-modules pins tests/go/mod's dependencies into a module
# proxy tree (GO_PROXY_TREE; scripts/go-modules.sh, checked against its
# go.sum). make golang-smoke: burrow on go-unix.img (a fresh 1 GiB ext2
# root, GODATA and the GOTESTS disk of tests/go at /mnt, on virtio-blk) runs
# tests/go/list.sh with tests/smoke/go-proxy.py's URL (tests/smoke/golang.sh);
# tests/go/compare.py wants its lines the same as the host's run of the same
# list with the same release and the tree as file://; e2fsck afterwards
# (skips without make busybox go-toolchain go-modules).
GO_PROXY_TREE ?= $(HOME)/.cache/burrow-go/proxy
GO_SMOKE_MEM ?= 2G
go-modules: | $(BUILD)
	scripts/go-modules.sh $(BUILD)/go-root $(GO_PROXY_TREE)
GO_TESTS := tests/go/list.sh $(wildcard tests/go/mod/*) $(wildcard tests/go/cgo/*)
$(BUILD)/go-tests.img: $(GO_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/go-tests && mkdir -p $(BUILD)/go-tests && cp -R tests/go/list.sh tests/go/mod tests/go/cgo $(BUILD)/go-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label gotests -size 40 ../$(BUILD)/go-tests
GO_SMOKE_DRIVES = $(call virtio_drive,$(OUT)/go-test-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/go-tests.img)
golang-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/go-root/bin/go ] && [ -d $(GO_PROXY_TREE)/golang.org ]; then \
		$(MAKE) --no-print-directory golang-smoke-run; \
	else echo "GO SMOKE SKIP (make busybox go-toolchain go-modules builds what it needs)"; fi
golang-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/go-data.img $(BUILD)/go-tests.img tests/go/compare.py
	rm -f $(OUT)/go-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/go-test-root.img 1G
	w=$$(mktemp -d) && GOTEST_PROXY=file://$(GO_PROXY_TREE) PATH=$(abspath $(BUILD)/go-root/bin):$$PATH \
		sh tests/go/list.sh $$w/list > $(OUT)/go-list-host.txt 2>&1; chmod -R u+w $$w; rm -rf $$w
	MEM=$(GO_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GO_SMOKE_DRIVES) $(FIXED_RTC)" \
		tests/smoke/golang.sh $(GO_PROXY_TREE) $(BUILD)/go-unix.img 1800
	python3 tests/go/compare.py $(OUT)/go-list-host.txt $(OUT)/smoke-golang.log
	@if [ -f $(BUILD)/gcc-data.img ] && [ -x $(GCC_CROSS) ]; then \
		$(MAKE) --no-print-directory golang-smoke-cgo; \
	else echo "GO CGO SKIP (make gcc builds GCCDATA and the cross GCC)"; fi
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/go-test-root.img >/dev/null \
		&& echo "GO DISK PASS (e2fsck after Go on the root)" \
		|| { echo "GO SMOKE FAIL: e2fsck rejects $(OUT)/go-test-root.img"; exit 1; }
# W43-S06: cgo. The host builds tests/go/cgo three ways with W30's cross GCC
# (tests/go/cgo/cgo.sh); then burrow, on the same root with GCCDATA added,
# builds it with Burrow's gcc, and compare.py -prefix cgo wants the same lines.
GO_CGO_DRIVES = $(call virtio_drive,$(OUT)/go-test-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/go-tests.img)
golang-smoke-cgo: $(BUILD)/go-unix.img $(BUILD)/go-data.img $(BUILD)/gcc-data.img $(BUILD)/go-tests.img tests/go/compare.py
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/go-root/bin):$$PATH CC=$(GCC_CROSS) AR=$(GCC_CROSS:-gcc=-ar) \
		sh tests/go/cgo/cgo.sh tests/go/cgo $$w > $(OUT)/go-cgo-host.txt 2>&1; chmod -R u+w $$w; rm -rf $$w
	MEM=$(GO_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GO_CGO_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/golang-cgo.txt 900 tests/smoke/keys/golang-cgo.keys
	python3 tests/go/compare.py -prefix cgo $(OUT)/go-cgo-host.txt $(OUT)/smoke-golang-cgo.log
# W43-S04: the kernel built on Burrow, byte for byte. The KERNELSRC disk holds
# kernel/ and user/go/ as the working tree has them (kernel/kernel, a stray
# local binary, left out), the flags, tests/go/kernel-build.sh and
# kernel-version.txt; the host runs the same script with build/go-root first.
# W43-S05: files outside kernel/ its tests read (the censuses, audit rules, the C font).
KERNEL_TEST_DATA := common/font5x8.c initrd/etc/audit $(wildcard tests/regression/census-*.txt)
KERNEL_SRC_INPUTS := $(KERNEL_TEST_DATA) $(GO_KERNEL_SRC) $(shell find user/go -type f) scripts/kernel-build-flags.sh tests/go/kernel-build.sh tests/go/run-kernel-tests.sh
$(BUILD)/kernel-src.img: $(KERNEL_SRC_INPUTS) $(BUILD)/kernel-version.txt $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/kernel-src && mkdir -p $(BUILD)/kernel-src/scripts
	git ls-files -co --exclude-standard kernel user/go $(KERNEL_TEST_DATA) | grep -vx kernel/kernel | tar -cf - -T - | tar -xf - -C $(BUILD)/kernel-src
	cp scripts/kernel-build-flags.sh $(BUILD)/kernel-src/scripts/
	cp tests/go/kernel-build.sh tests/go/run-kernel-tests.sh $(BUILD)/kernel-version.txt $(BUILD)/kernel-src/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label kernelsrc -size 64 ../$(BUILD)/kernel-src
SELF_BUILD_DRIVES = $(call virtio_drive,$(OUT)/self-build-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/kernel-src.img)
SELF_IMG = $(OUT)/go-self.img
self-build-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/go-root/bin/go ]; then \
		$(MAKE) --no-print-directory self-build-smoke-run; \
	else echo "SELF-BUILD SMOKE SKIP (make busybox go-toolchain builds what it needs)"; fi
self-build-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/go-data.img $(BUILD)/kernel-src.img \
		$(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BOOT_PARTS) $(BUILD)/data.img tests/go/compare.py
	rm -f $(OUT)/self-build-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/self-build-root.img 1G
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/go-root/bin):$$PATH sh tests/go/kernel-build.sh $(BUILD)/kernel-src $$w/kb \
		> $(OUT)/self-build-host.txt 2>&1; s=$$?; chmod -R u+w $$w; rm -rf $$w; \
		[ $$s = 0 ] || { cat $(OUT)/self-build-host.txt; echo "SELF-BUILD SMOKE FAIL: the host's build failed"; exit 1; }
	@k=$$(sha256sum $(BUILD)/kernel.elf | cut -d' ' -f1); grep -qx "go: built kernel.elf $$k" $(OUT)/self-build-host.txt \
		&& echo "SELF-BUILD HOST PASS (build/go-root builds build/kernel.elf's bytes)" \
		|| { echo "SELF-BUILD SMOKE FAIL: the host's go-root built another kernel than build/kernel.elf"; exit 1; }
	MEM=$(GO_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(SELF_BUILD_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/self-build.txt 1800 tests/smoke/keys/self-build.keys
	python3 tests/go/compare.py $(OUT)/self-build-host.txt $(OUT)/smoke-self-build.log
	rm -f $(OUT)/kernel-burrow.elf && PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/kb/out/kernel.elf $(OUT)/kernel-burrow.elf" \
		$(OUT)/self-build-root.img >/dev/null 2>&1
	@cmp $(OUT)/kernel-burrow.elf $(BUILD)/kernel.elf \
		&& echo "SELF-BUILD KERNEL PASS (the kernel Burrow built is build/kernel.elf, byte for byte)" \
		|| { echo "SELF-BUILD SMOKE FAIL: $(OUT)/kernel-burrow.elf differs from build/kernel.elf"; exit 1; }
	$(BUILD)/mkimage -o $(SELF_IMG) -stage1 $(BUILD)/stage1.bin -stage2 $(BUILD)/stage2.bin \
		-payload loader=$(BUILD)/loader.bin -payload nucleus=$(BUILD)/nucleus.disk.elf -video $(VIDEO) \
		-payload kernel=$(OUT)/kernel-burrow.elf -payload initrd=$(BUILD)/initrd.tar >/dev/null
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DATA_DRIVE)" SMOKE_NAME=self-build-boot \
		tests/smoke/smoke.sh $(SELF_IMG) tests/smoke/expect/boot_to_go.txt 60 tests/smoke/keys/boot_to_go.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/self-build-root.img >/dev/null \
		&& echo "SELF-BUILD DISK PASS (e2fsck after the build on the root)" \
		|| { echo "SELF-BUILD SMOKE FAIL: e2fsck rejects $(OUT)/self-build-root.img"; exit 1; }
# W43-S07 (M43): the demo. The GODEMO disk is build/kernel-src's tree plus
# tests/go's demo.sh, bench.sh, mod/ and cgo/. make go-demo-smoke: the host
# runs tests/go/demo.sh (build/go-root, the proxy tree as file://, W30's cross
# GCC); burrow on go-unix.img (a fresh 2 GiB ext2 root, GODATA, GCCDATA,
# GODEMO) runs it through tests/smoke/go-demo.sh with the host's proxy, and
# compare.py -prefix demo wants the host's lines: the kernel's and the user
# programs' sums, the short test list, the module, cgo. The kernel Burrow
# built, copied out with debugfs, boots on the same root, and its uname -v
# must be build/kernel-version.txt's. make go-bench: tests/go/bench.sh on the
# host and on Burrow against tests/smoke/go-budgets.py (not in make test).
GO_DEMO_FILES := tests/go/demo.sh tests/go/bench.sh $(wildcard tests/go/mod/*) $(wildcard tests/go/cgo/*)
$(BUILD)/go-demo.img: $(BUILD)/kernel-src.img $(GO_DEMO_FILES) | $(BUILD)
	rm -rf $(BUILD)/go-demo && cp -R $(BUILD)/kernel-src $(BUILD)/go-demo
	cp -R tests/go/demo.sh tests/go/bench.sh tests/go/mod tests/go/cgo $(BUILD)/go-demo/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label godemo -size 80 ../$(BUILD)/go-demo
GO_DEMO_DRIVES = $(call virtio_drive,$(OUT)/go-demo-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/go-demo.img)
GO_DEMO_IMG = $(OUT)/go-demo-self.img
go-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/go-root/bin/go ] && [ -d $(GO_PROXY_TREE)/golang.org ] \
		&& [ -f $(BUILD)/gcc-data.img ] && [ -x $(GCC_CROSS) ]; then \
		$(MAKE) --no-print-directory go-demo-smoke-run; \
	else echo "GO DEMO SKIP (make busybox go-toolchain go-modules gcc builds what it needs)"; fi
go-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/go-data.img $(BUILD)/gcc-data.img \
		$(BUILD)/go-demo.img $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/kargs-unix.txt $(BOOT_PARTS) tests/go/compare.py
	rm -f $(OUT)/go-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/go-demo-root.img 2G
	w=$$(mktemp -d) && GOTEST_PROXY=file://$(GO_PROXY_TREE) PATH=$(abspath $(BUILD)/go-root/bin):$$PATH \
		CC=$(GCC_CROSS) AR=$(GCC_CROSS:-gcc=-ar) sh tests/go/demo.sh $(BUILD)/go-demo $$w/demo \
		> $(OUT)/go-demo-host.txt 2>&1; s=$$?; chmod -R u+w $$w; rm -rf $$w; \
		[ $$s = 0 ] || { cat $(OUT)/go-demo-host.txt; echo "GO DEMO FAIL: the host's run failed"; exit 1; }
	@k=$$(sha256sum $(BUILD)/kernel.elf | cut -d' ' -f1); grep -qx "demo: built kernel.elf $$k" $(OUT)/go-demo-host.txt \
		|| { echo "GO DEMO FAIL: the host's go-root built another kernel than build/kernel.elf"; exit 1; }
	MEM=4G QEMU="$(QEMU)" QEMU_EXTRA="$(GO_DEMO_DRIVES) $(FIXED_RTC)" \
		tests/smoke/go-demo.sh $(GO_PROXY_TREE) $(BUILD)/go-unix.img 2400
	python3 tests/go/compare.py -prefix demo $(OUT)/go-demo-host.txt $(OUT)/smoke-go-demo.log
	rm -f $(OUT)/go-demo-kernel.elf && PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/demo/kb/out/kernel.elf $(OUT)/go-demo-kernel.elf" \
		$(OUT)/go-demo-root.img >/dev/null 2>&1
	@cmp $(OUT)/go-demo-kernel.elf $(BUILD)/kernel.elf \
		&& echo "GO DEMO KERNEL PASS (the kernel Burrow built is build/kernel.elf, byte for byte)" \
		|| { echo "GO DEMO FAIL: $(OUT)/go-demo-kernel.elf differs from build/kernel.elf"; exit 1; }
	$(BUILD)/mkimage -o $(GO_DEMO_IMG) -stage1 $(BUILD)/stage1.bin -stage2 $(BUILD)/stage2.bin \
		-payload loader=$(BUILD)/loader.bin -payload nucleus=$(BUILD)/nucleus.disk.elf -video $(VIDEO) \
		-payload kernel=$(OUT)/go-demo-kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-unix.txt >/dev/null
	MEM=$(GO_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call virtio_drive,$(OUT)/go-demo-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(GO_DEMO_IMG) tests/smoke/expect/go-demo-boot.txt 300 tests/smoke/keys/go-demo-boot.keys
	@v=$$(cut -d' ' -f2- $(BUILD)/kernel-version.txt); tr -d '\r' < $(OUT)/smoke-go-demo-boot.log | sed 's/\x1b\[?2004[hl]//g' | grep -aqx "go-demo-boot: uname $$v" \
		&& echo "GO DEMO UNAME PASS (the kernel Burrow built says $$v)" \
		|| { echo "GO DEMO FAIL: the second boot's uname -v is not '$$v'"; exit 1; }
	@r=$$(cut -d' ' -f1 $(BUILD)/kernel-version.txt); tr -d '\r' < $(OUT)/smoke-go-demo-boot.log | sed 's/\x1b\[?2004[hl]//g' | grep -aqx "go-demo-boot: release $$r" \
		&& echo "GO DEMO RELEASE PASS (uname -r says $$r)" \
		|| { echo "GO DEMO FAIL: the second boot's uname -r is not '$$r'"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/go-demo-root.img >/dev/null \
		&& echo "GO DEMO DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "GO DEMO FAIL: e2fsck rejects $(OUT)/go-demo-root.img"; exit 1; }
GO_BENCH_DRIVES = $(call virtio_drive,$(OUT)/go-bench-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/go-demo.img)
go-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/go-data.img $(BUILD)/go-demo.img tests/smoke/go-budgets.py
	rm -f $(OUT)/go-bench-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/go-bench-root.img 1G
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/go-root/bin):$$PATH sh tests/go/bench.sh $(abspath $(BUILD)/go-demo) $$w/bench \
		> $(OUT)/go-bench-host.txt 2>&1; chmod -R u+w $$w; rm -rf $$w
	MEM=$(GO_SMOKE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GO_BENCH_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/go-bench.txt 1800 tests/smoke/keys/go-bench.keys
	python3 tests/smoke/go-budgets.py $(OUT)/go-bench-host.txt $(OUT)/smoke-go-bench.log $(ACCEL)
# W43-S05: the kernel's own Go tests (tests/go/run-kernel-tests.sh, go test -json
# -p 4 over kernel/...) on the host with build/go-root (make go-kernel-host-tests,
# the expected results) and on Burrow (make go-kernel-tests: go-unix.img, a fresh
# 2 GiB ext2 root, GODATA, KERNELSRC at /mnt; the JSON read back with debugfs);
# tests/go/test-compare.py wants every host pass to pass or be named in
# tests/go/skips.txt. Both run on build/kernel-src, the tree the disk holds.
# About 3 min on Burrow under KVM, so it is part of make test.
GO_KTESTS_HOST = $(BUILD)/go-kernel-tests-host.json
go-kernel-host-tests: $(GO_KTESTS_HOST)
$(GO_KTESTS_HOST): $(BUILD)/kernel-src.img
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/go-root/bin):$$PATH sh tests/go/run-kernel-tests.sh $(BUILD)/kernel-src $$w/kt \
		> $(BUILD)/go-kernel-tests-host.out 2>&1; cp $$w/kt/kernel-tests.json $@; chmod -R u+w $$w; rm -rf $$w
	tail -2 $(BUILD)/go-kernel-tests-host.out
GO_KTESTS_DRIVES = $(call virtio_drive,$(OUT)/go-ktests-root.img) $(call virtio_drive,$(BUILD)/go-data.img) $(call virtio_drive,$(BUILD)/kernel-src.img)
go-kernel-tests:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/go-root/bin/go ]; then \
		$(MAKE) --no-print-directory go-kernel-tests-run; \
	else echo "GO KERNEL TESTS SKIP (make busybox go-toolchain builds what it needs)"; fi
go-kernel-tests-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/go-data.img $(BUILD)/kernel-src.img $(GO_KTESTS_HOST) tests/go/test-compare.py
	rm -f $(OUT)/go-ktests-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/go-ktests-root.img 2G
	MEM=4G QEMU="$(QEMU)" QEMU_EXTRA="$(GO_KTESTS_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/go-kernel-tests.txt 3600 tests/smoke/keys/go-kernel-tests.keys; \
	boot=$$?; PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'dump /home/burrow/kt/kernel-tests.json $(OUT)/go-kernel-tests-burrow.json' \
		$(OUT)/go-ktests-root.img >/dev/null 2>&1; \
	python3 tests/go/test-compare.py $(GO_KTESTS_HOST) $(OUT)/go-kernel-tests-burrow.json tests/go/skips.txt && exit $$boot
# W46-S03: make gnu builds GNU's coreutils, findutils, grep (PCRE2 for -P,
# no JIT), sed, gawk, diffutils, tar, gzip and patch static for musl into
# build/dev-root, the DEVDATA disk, first in a login's PATH (scripts/gnu.sh;
# after make git, which empties bin/). make gnu-census runs tests/gnu/list.sh
# with them under the host's strace (tests/regression/census-gnu.sh;
# kernel/proc's TestCensusGnu). make gnu-smoke (in make test): burrow logs in
# to bash on go-unix.img (a fresh ext2 root, DEVDATA, GNUTESTS of tests/gnu
# at /mnt) and runs list.sh in its home; tests/go/compare.py -prefix gx wants
# the host's lines (the same programs and bash there); e2fsck afterwards
# (skips without make busybox bash git gnu).
gnu: | $(BUILD)
	scripts/gnu.sh $(BUILD)/dev-root
gnu-census: $(BUILD)/bash/bash
	tests/regression/census-gnu.sh $(BUILD)
GNU_TESTS := tests/gnu/list.sh tests/gnu/smoke.sh
$(BUILD)/gnu-tests.img: $(GNU_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/gnu-tests && mkdir -p $(BUILD)/gnu-tests && cp $(GNU_TESTS) $(BUILD)/gnu-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label gnutests -size 40 ../$(BUILD)/gnu-tests
GNU_DRIVES = $(call virtio_drive,$(OUT)/gnu-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/gnu-tests.img)
gnu-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/bash/bash ] && [ -x $(BUILD)/dev-root/bin/gawk ]; then \
		$(MAKE) --no-print-directory gnu-smoke-run; else echo "GNU SMOKE SKIP (make busybox bash git gnu)"; fi
gnu-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/gnu-tests.img tests/go/compare.py
	cp $(ROOT_TEST) $(OUT)/gnu-root.img
	w=$$(mktemp -d) && PATH="$(abspath $(BUILD)/dev-root/bin):$(abspath $(BUILD)/bash):$$PATH" \
		$(BUILD)/bash/bash tests/gnu/list.sh $$w/gnu < /dev/null > $(OUT)/gnu-host.txt 2>&1; rm -rf $$w
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GNU_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gnu.txt 400 tests/smoke/keys/gnu.keys
	python3 tests/go/compare.py -prefix gx -label GNU $(OUT)/gnu-host.txt $(OUT)/smoke-gnu.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gnu-root.img >/dev/null \
		&& echo "GNU DISK PASS (e2fsck after GNU's tools)" \
		|| { echo "GNU SMOKE FAIL: e2fsck rejects $(OUT)/gnu-root.img"; exit 1; }
	@if [ -f $(BUILD)/gcc-data.img ]; then $(MAKE) --no-print-directory gnu-smoke-suite; \
		else echo "GNU SUITE SMOKE SKIP (make gcc: gawk's tests need make)"; fi
# W46-S05: the packages' whole suites take ~45 min under KVM (make gnu-tests),
# so make test runs tests/gnu/smoke-list.txt, a few of each that pass on the
# host, from the GNUSUITE disk as burrow (tests/gnu/smoke-suite.sh): every one
# must pass.
gnu-smoke-suite: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/gnu-suite.img $(BUILD)/gcc-data.img
	rm -f $(OUT)/gnu-suite-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gnu-suite-root.img 1G
	SMOKE_NAME=gnu-suite MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GNU_SUITE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gnu-suite.txt 900 tests/smoke/keys/gnu-suite.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gnu-suite-root.img >/dev/null \
		&& echo "GNU SUITE DISK PASS (e2fsck after the packages' tests)" \
		|| { echo "GNU SUITE SMOKE FAIL: e2fsck rejects $(OUT)/gnu-suite-root.img"; exit 1; }
# W46-S04: coreutils' own tests. scripts/gnu-suite.sh copies coreutils'
# tests/, init.cfg, src/ (sources and its built programs) and lib/config.h
# from make gnu's build tree with env.sh (TESTS_ENVIRONMENT's values: no Perl,
# compiler or make) and the lists list-user.txt and list-root.txt (the Perl
# tests left out) into GNU_SUITE_TREE and the ext2 GNUSUITE disk;
# tests/gnu/run-coreutils.sh runs a list four at a time (eight on the host)
# with the same static programs on both sides: make gnu-host-tests on the
# host with busybox's applets, DEVDATA's tools and bash on PATH and Perl
# hidden (the root list as root in a user namespace), make gnu-tests on
# go-unix.img (a fresh ext2 root, DEVDATA, GNUSUITE at /mnt): root's list as
# root, the rest as burrow; both out/ directories read back with debugfs,
# tests/gnu/compare.py wants every host pass to pass or be named in
# tests/gnu/skips-coreutils.txt. W46-S05: findutils, grep, sed, gawk,
# diffutils, tar, gzip and patch too (scripts/gnu-suite-pkg.sh,
# tests/gnu/run-gnu.sh; gawk's tests are make targets, so GCCDATA's make is
# attached), each against tests/gnu/skips-<pkg>.txt; GNU_TESTS_PKG names
# some of them (all by default), one boot runs every one (~45 min under KVM:
# not in make test; gnu-smoke runs tests/gnu/smoke-list.txt instead).
GNU_SUITE_TREE ?= $(HOME)/.cache/burrow-dev/gnu-suite
GNU_BB_DIR ?= $(HOME)/.cache/burrow-dev/gnu-bb
GNU_TESTS_PKG ?= coreutils findutils grep sed gawk diffutils tar gzip patch
GNU_HOST_OUT = $(BUILD)/gnu-tests-host
$(BUILD)/gnu-suite.img: scripts/gnu-suite.sh scripts/gnu-suite-pkg.sh scripts/gnu-suite-te.py tests/gnu/run-coreutils.sh tests/gnu/run-gnu.sh tests/gnu/smoke-suite.sh tests/gnu/smoke-list.txt $(BUILD)/dev-root/bin/gawk scripts/mkext2.py
	scripts/gnu-suite.sh $(GNU_SUITE_TREE) $@ 480M
gnu-host-tests: $(BUILD)/gnu-suite.img $(BUILD)/busybox $(BUILD)/bash/bash
	mkdir -p $(GNU_BB_DIR)/noperl && cp -f $(BUILD)/busybox $(GNU_BB_DIR)/ && \
		for a in $$($(BUILD)/busybox --list); do [ $$a = busybox ] || ln -sf busybox $(GNU_BB_DIR)/$$a; done && \
		printf '#!/bin/sh\nexit 127\n' > $(GNU_BB_DIR)/noperl/perl && chmod +x $(GNU_BB_DIR)/noperl/perl && \
		ln -sf $$(command -v make) $(GNU_BB_DIR)/noperl/make
	for p in $(GNU_TESTS_PKG); do for who in user root; do \
		[ -s $(GNU_SUITE_TREE)/$$p/list-$$who.txt ] || continue; \
		pre=; w=$(HOME)/.cache/burrow-dev/ct-host-$$who-$$p; \
		[ $$who = root ] && pre="unshare -r" w=/tmp/burrow-ct-host-root-$$p; \
		PATH=$(GNU_BB_DIR)/noperl:$(abspath $(BUILD)/dev-root/bin):$(abspath $(BUILD)/bash):$(GNU_BB_DIR) $$pre \
			$(abspath $(BUILD)/bash/bash) tests/gnu/run-gnu.sh $(GNU_SUITE_TREE) $$p \
			$(GNU_SUITE_TREE)/$$p/list-$$who.txt $$w 8 600 \
			< /dev/null > $(BUILD)/gnu-tests-host-$$who-$$p.log 2>&1; \
		rm -rf $(GNU_HOST_OUT)/$$p/$$who && mkdir -p $(GNU_HOST_OUT)/$$p && \
			cp -r $$w/out $(GNU_HOST_OUT)/$$p/$$who; chmod -R u+w $$w; rm -rf $$w; \
		echo "gnu-host-tests: $$p $$who $$(grep -c ' exit 0$$' $(BUILD)/gnu-tests-host-$$who-$$p.log) passed"; \
	done; done
GNU_SUITE_DRIVES = $(call virtio_drive,$(OUT)/gnu-suite-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/gnu-suite.img) $(call virtio_drive,$(BUILD)/gcc-data.img)
gnu-tests:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/bash/bash ] && [ -x $(BUILD)/dev-root/bin/gawk ] && [ -f $(BUILD)/gcc-data.img ]; then \
		$(MAKE) --no-print-directory gnu-tests-run; else echo "GNU TESTS SKIP (make busybox bash git gnu gcc)"; fi
gnu-tests-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/gnu-suite.img tests/gnu/compare.py $(GNU_TESTS_PKG:%=tests/gnu/skips-%.txt)
	@for p in $(GNU_TESTS_PKG); do [ -d $(GNU_HOST_OUT)/$$p/user ] || { $(MAKE) --no-print-directory gnu-host-tests; break; }; done
	rm -f $(OUT)/gnu-suite-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gnu-suite-root.img 1G
	echo '$(GNU_TESTS_PKG)' > $(OUT)/gnu-pkgs.txt && \
		PATH="$$PATH:/usr/sbin:/sbin" debugfs -w -R 'write $(OUT)/gnu-pkgs.txt gnu-pkgs.txt' $(OUT)/gnu-suite-root.img >/dev/null 2>&1
	MEM=$(GO_MEM) SMP=4 QEMU="$(QEMU)" QEMU_EXTRA="$(GNU_SUITE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gnu-tests.txt 7200 tests/smoke/keys/gnu-tests.keys; \
	boot=$$?; rm -rf $(OUT)/gnu-tests-burrow && mkdir -p $(OUT)/gnu-tests-burrow/root $(OUT)/gnu-tests-burrow/user && \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'rdump /ct $(OUT)/gnu-tests-burrow/root' $(OUT)/gnu-suite-root.img >/dev/null 2>&1; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'rdump /home/burrow/ct $(OUT)/gnu-tests-burrow/user' $(OUT)/gnu-suite-root.img >/dev/null 2>&1; \
	r=0; for p in $(GNU_TESTS_PKG); do s=tests/gnu/skips-$$p.txt; \
		if [ -d $(GNU_HOST_OUT)/$$p/root ]; then python3 tests/gnu/compare.py -root "GNU $$p ROOT" \
			$(GNU_HOST_OUT)/$$p/root $(OUT)/gnu-tests-burrow/root/ct/$$p/out $$s || r=1; fi; \
		python3 tests/gnu/compare.py "GNU $$p" $(GNU_HOST_OUT)/$$p/user $(OUT)/gnu-tests-burrow/user/ct/$$p/out $$s || r=1; \
	done; [ $$r = 0 ] && exit $$boot
# W46-S06, the M46 demo: make bash-demo-smoke (in make test): burrow logs in
# to bash on go-unix.img (a fresh ext2 root; DEVDATA, GCCDATA and the BASHDEMO
# disk of tests/bashdemo with Lua's pinned tarball at /mnt) and runs
# tests/bashdemo/demo.sh, a script written as for Linux: bash's arrays,
# [[ =~ ]], <(...), mapfile and wait -n, GNU's find, sort, sed, grep -P and
# gawk, then Lua unpacked with tar, patched and built with make and gcc on
# every CPU; tests/go/compare.py -prefix bd wants the host's lines (the same
# bash, GNU tools and GCC there); e2fsck afterwards.
BASHDEMO_FILES := tests/bashdemo/demo.sh tests/bashdemo/lua-banner.patch tests/bashdemo/bench.sh
$(BUILD)/bashdemo.img: $(BASHDEMO_FILES) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/bashdemo && mkdir -p $(BUILD)/bashdemo && cp $(BASHDEMO_FILES) $(GCC_LUA_TGZ) $(BUILD)/bashdemo/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label bashdemo -size 40 ../$(BUILD)/bashdemo
BASHDEMO_DRIVES = $(call virtio_drive,$(OUT)/bashdemo-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/bashdemo.img)
bash-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/bash/bash ] && [ -x $(BUILD)/dev-root/bin/gawk ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && [ -f $(GCC_LUA_TGZ) ]; then \
		$(MAKE) --no-print-directory bash-demo-smoke-run; else echo "BASH DEMO SMOKE SKIP (make busybox bash ports git gnu gcc)"; fi
bash-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/gcc-data.img $(BUILD)/bashdemo.img tests/go/compare.py
	rm -f $(OUT)/bashdemo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/bashdemo-root.img 256M
	w=$$(mktemp -d) && PATH="$(abspath $(BUILD)/dev-root/bin):$(abspath $(BUILD)/bash):$(abspath $(BUILD)/gcc-root/bin):$$PATH" \
		$(BUILD)/bash/bash tests/bashdemo/demo.sh $$w/demo $(GCC_LUA_TGZ) tests/bashdemo/lua-banner.patch < /dev/null > $(OUT)/bashdemo-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(BASHDEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/bash-demo.txt 1200 tests/smoke/keys/bash-demo.keys
	python3 tests/go/compare.py -prefix bd -label "BASH DEMO" $(OUT)/bashdemo-host.txt $(OUT)/smoke-bash-demo.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/bashdemo-root.img >/dev/null \
		&& echo "BASH DEMO DISK PASS (e2fsck after the demo's build on the root)" \
		|| { echo "BASH DEMO SMOKE FAIL: e2fsck rejects $(OUT)/bashdemo-root.img"; exit 1; }
# make bash-bench (W46-S06; not in make test): tests/bashdemo/bench.sh (bash's
# start-up, a fork-and-wait loop, a GNU pipeline over 2 million lines, tar xzf
# of Lua 20 times) on the host and as burrow on go-unix.img, the times
# against tests/smoke/bash-budgets.py per ACCEL.
bash-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/gcc-data.img $(BUILD)/bashdemo.img tests/smoke/bash-budgets.py
	rm -f $(OUT)/bashdemo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/bashdemo-root.img 256M
	w=$$(mktemp -d) && PATH="$(abspath $(BUILD)/dev-root/bin):$(abspath $(BUILD)/bash):$$PATH" \
		$(BUILD)/bash/bash tests/bashdemo/bench.sh $$w/bench $(GCC_LUA_TGZ) < /dev/null > $(OUT)/bash-bench-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(BASHDEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/bash-bench.txt 1200 tests/smoke/keys/bash-bench.keys
	python3 tests/smoke/bash-budgets.py $(OUT)/bash-bench-host.txt $(OUT)/smoke-bash-bench.log $(ACCEL)
# make fs-bench (W47-S01; not in make test): tests/fsbench/fsbench.sh's
# small-file steps on the host's disk and tmpfs, then as burrow on
# go-unix.img in the ext2 home (vda, virtio-blk) and in /tmp (memfs), each
# step's disk commands from /sys/block/vda/stat; tests/smoke/fs-budgets.py
# holds each ext2 step to a multiple of /tmp's, budgets per ACCEL.
$(BUILD)/fsbench.img: tests/fsbench/fsbench.sh $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/fsbench && mkdir -p $(BUILD)/fsbench && cp tests/fsbench/fsbench.sh $(GCC_LUA_TGZ) $(BUILD)/fsbench/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label fsbench -size 40 ../$(BUILD)/fsbench
fs-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/fsbench.img tests/smoke/fs-budgets.py
	w=$$(mktemp -d) && PATH="$(abspath $(BUILD)/dev-root/bin):$$PATH" $(BUILD)/bash/bash tests/fsbench/fsbench.sh $$w $(GCC_LUA_TGZ) host-ext4 \
		< /dev/null > $(OUT)/fs-bench-host.txt 2>&1; rm -rf $$w
	w=$$(mktemp -d -p /dev/shm) && PATH="$(abspath $(BUILD)/dev-root/bin):$$PATH" $(BUILD)/bash/bash tests/fsbench/fsbench.sh $$w $(GCC_LUA_TGZ) host-tmpfs \
		< /dev/null >> $(OUT)/fs-bench-host.txt 2>&1; rm -rf $$w
	# W57-S07: the same on an ext2 root and on an ext4 one, then side by side
	for fs in ext2 ext4; do \
		ROOT_FS=$$fs $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/fsbench-root.img 256M && \
		ROOT_FS=$$fs SMOKE_NAME=fs-bench-$$fs MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call virtio_drive,$(OUT)/fsbench-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) $(call virtio_drive,$(BUILD)/fsbench.img)" \
			tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/fs-bench.txt 900 tests/smoke/keys/fs-bench.keys || exit 1; \
	done
	python3 tests/smoke/fs-budgets.py $(OUT)/fs-bench-host.txt $(OUT)/smoke-fs-bench-ext2.log $(ACCEL) $(OUT)/smoke-fs-bench-ext4.log
util-linux: | $(BUILD)
	scripts/utillinux.sh $(BUILD)/dev-root
util-linux-census: $(BUILD)/data.img
	tests/regression/census-utillinux.sh $(BUILD)
$(BUILD)/ul-tests.img: tests/utillinux/check.sh Makefile | $(BUILD)
	rm -f $@ && truncate -s 48M $@
	printf 'label: dos\n2048,69632,c\n,16384,83\n' | PATH="$$PATH:/usr/sbin:/sbin" sfdisk -q $@
	PATH="$$PATH:/usr/sbin:/sbin" mkfs.fat -F 32 -s 1 -n ULTESTS -i 554c5445 --offset 2048 $@ 34816 >/dev/null
	mcopy -i $@@@1M tests/utillinux/check.sh ::check.sh
UL_DRIVES = $(call virtio_drive,$(OUT)/ul-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/ul-tests.img)
util-linux-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/lsblk ]; then \
		$(MAKE) --no-print-directory util-linux-smoke-run; else echo "UTIL-LINUX SMOKE SKIP (make busybox ports git util-linux)"; fi
util-linux-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/ul-tests.img tests/utillinux/compare.py
	cp $(ROOT_TEST) $(OUT)/ul-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(UL_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/util-linux.txt 300 tests/smoke/keys/util-linux.keys
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /root/ul.out" $(OUT)/ul-root.img > $(OUT)/ul.out 2>/dev/null
	python3 tests/utillinux/compare.py $(OUT)/ul.out $(BUILD)/dev-root/bin/blkid \
		--disk hda=$(BUILD)/go-unix.img --disk vda=$(OUT)/ul-root.img --disk vdb=$(BUILD)/dev-data.img \
		--disk vdc=$(BUILD)/ul-tests.img --mount /=vda:ext2 --mount /opt/dev=vdb:ext2 --mount /mnt=vdc1:fat32
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/ul-root.img >/dev/null \
		&& echo "UTIL-LINUX DISK PASS (e2fsck after the tools on the root)" \
		|| { echo "UTIL-LINUX SMOKE FAIL: e2fsck rejects $(OUT)/ul-root.img"; exit 1; }
# W35-S05: make gdb builds gdb 16.3 and gdbserver static for musl onto the
# DEVDATA tree, its data directory in share/gdb (scripts/gdb.sh; after make
# git, which empties bin/ and share/, make tmux, whose ncurses the TUI uses,
# and make gcc, whose cache holds GMP and MPFR). make gdb-census builds
# tests/gdb's programs -g -O0 and runs tests/gdb's scripts with that gdb on
# the host under strace (tests/regression/census-gdb.sh; kernel/proc's
# TestCensusGdb).
gdb: | $(BUILD)
	scripts/gdb.sh $(BUILD)/dev-root
gdb-census:
	MUSL_GCC=$(MUSL_GCC) tests/regression/census-gdb.sh $(BUILD)
# W35-S06: make gdb-smoke (in make test; tests/smoke/gdb-smoke.sh) boots
# go-unix.img on a fresh ext2 root with GCCDATA, DEVDATA, the X disk and
# GDBTESTS (tests/gdb and crash-host, crash.c built by W30's cross GCC, at
# /mnt): tests/gdb/run.sh builds the programs with Burrow's GCC and runs the
# scripts, and tests/gdb/compare.py wants its lines as the host's (the same
# gdb and a GCC 14 for musl, run first); the host's own gdb debugs
# crash-host through gdbserver over hostfwd (tests/smoke/gdb-remote.py); gdb's
# TUI in st under dwm (tests/smoke/expect/gdb.screen); e2fsck.
GCC_CROSS ?= $(HOME)/.cache/burrow-gcc/build/cross/bin/x86_64-linux-musl-gcc
# W35-S07: make debug-demo-smoke (in make test; tests/smoke/debug-demo.sh),
# the M35 demo: burrow on go-unix.img (a fresh ext2 root, GCCDATA, DEVDATA,
# DEBUGDEMO of tests/debugdemo at /mnt) builds buggy.c, gdb finds the bug
# with a backtrace and a hardware watchpoint, Neovim fixes it, strace -f
# follows the fixed program's threads and tests/debugdemo/count.py wants
# its strace -c table as the host's; e2fsck.
DEBUG_DEMO_TESTS := tests/debugdemo/buggy.c tests/debugdemo/find.gdb tests/debugdemo/bench.sh
$(BUILD)/debug-demo.img: $(DEBUG_DEMO_TESTS) tests/debugdemo/dbench.c $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/debug-demo && mkdir -p $(BUILD)/debug-demo && cp $(DEBUG_DEMO_TESTS) $(BUILD)/debug-demo/
	$(GCC_CROSS) -O2 -static -o $(BUILD)/debug-demo/dbench tests/debugdemo/dbench.c
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label debugdemo -size 40 ../$(BUILD)/debug-demo
DEBUG_DEMO_DRIVES = $(call virtio_drive,$(OUT)/debug-demo-root.img) $(call virtio_drive,$(BUILD)/gcc-data.img) \
	$(call virtio_drive,$(BUILD)/dev-data.img) $(call virtio_drive,$(BUILD)/debug-demo.img)
debug-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/gdb ] && [ -x $(BUILD)/dev-root/bin/strace ] && \
		[ -x $(BUILD)/dev-root/bin/nvim ] && [ -f $(BUILD)/gcc-data.img ] && [ -x $(GCC_CROSS) ]; then \
		$(MAKE) --no-print-directory debug-demo-smoke-run; \
	else echo "DEBUG DEMO SMOKE SKIP (make busybox ports gcc git nvim tmux strace gdb)"; fi
debug-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/debug-demo.img \
		tests/debugdemo/count.py
	cp $(ROOT_TEST) $(OUT)/debug-demo-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DEBUG_DEMO_DRIVES)" GCC_CROSS=$(GCC_CROSS) tests/smoke/debug-demo.sh $(BUILD) 600
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/debug-demo-root.img >/dev/null \
		&& echo "DEBUG DEMO DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "DEBUG DEMO SMOKE FAIL: e2fsck rejects $(OUT)/debug-demo-root.img"; exit 1; }
# W35-S07: make debug-bench (not in make test): tests/debugdemo/bench.sh
# (getppid plain, under strace, under dbench's PTRACE_SYSCALL loop; single
# steps per second) on the host, then on go-unix.img with the same strace
# and dbench; tests/smoke/debug-budgets.py wants Burrow's within its
# budgets per ACCEL and prints both.
debug-bench: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/debug-demo.img
	sh tests/debugdemo/bench.sh $(CURDIR)/$(BUILD)/dev-root/bin/strace $(CURDIR)/$(BUILD)/debug-demo/dbench > $(OUT)/debug-bench-host.out
	cp $(ROOT_TEST) $(OUT)/debug-demo-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DEBUG_DEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/debug-bench.txt 300 tests/smoke/keys/debug-bench.keys
	python3 tests/smoke/debug-budgets.py $(OUT)/debug-bench-host.out $(OUT)/smoke-debug-bench.log $(ACCEL)
# W44-S05: make core-smoke (in make test) boots go-unix.img on a fresh ext2
# root with DEVDATA (gdb) and CORETESTS (tests/core: coretest, built static
# -g with musl, and check.sh, at /mnt): burrow runs check.sh, whose "cx:"
# lines are coretest's defaults, no core at RLIMIT_CORE 0, a three-thread
# SIGSEGV core with WCOREDUMP and CLD_DUMPED, gdb's backtraces from it, an
# abort() core, a core cut at RLIMIT_CORE and coredump_filter
# (tests/smoke/keys/core.keys, tests/smoke/expect/core.txt); then debugfs
# copies the core out of the root and the host's gdb reads it.
$(BUILD)/core-tests/coretest: tests/core/coretest.c | $(BUILD)
	@command -v $(MUSL_GCC) >/dev/null || { echo "$(MUSL_GCC) not found: install musl-tools or set MUSL_GCC=..."; exit 1; }
	mkdir -p $(dir $@) && $(MUSL_GCC) -static -g -O0 -pthread -o $@ $<
$(BUILD)/core-tests.img: tests/core/check.sh $(BUILD)/core-tests/coretest $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	cp tests/core/check.sh $(BUILD)/core-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label coretests -size 40 ../$(BUILD)/core-tests
CORE_DRIVES = $(call virtio_drive,$(OUT)/core-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/core-tests.img)
core-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/gdb ] && command -v gdb > /dev/null; then \
		$(MAKE) --no-print-directory core-smoke-run; \
	else echo "CORE SMOKE SKIP (make busybox ports git tmux gdb, and the host's gdb)"; fi
core-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/core-tests.img
	cp $(ROOT_TEST) $(OUT)/core-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(CORE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/core.txt 400 tests/smoke/keys/core.keys
	@! grep -a 'cx: .* FAIL' $(OUT)/smoke-core.log || { echo "CORE SMOKE FAIL: a check failed"; exit 1; }
	rm -f $(OUT)/core.segv && PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "dump /home/burrow/core-work/core.segv $(OUT)/core.segv" \
		$(OUT)/core-root.img >/dev/null 2>&1
	gdb -batch -ex 'thread apply all bt' -ex 'info threads' $(BUILD)/core-tests/coretest $(OUT)/core.segv > $(OUT)/core-host-gdb.txt 2>&1; \
	if grep -q 'in crash_here (where=0x0)' $(OUT)/core-host-gdb.txt && grep -q 'in spinning_worker' $(OUT)/core-host-gdb.txt && \
		[ "$$(grep -cE '^[* ] +[0-9]+ +LWP ' $(OUT)/core-host-gdb.txt)" = 3 ]; then \
		echo "CORE HOST PASS (the host's gdb reads Burrow's core: crash_here, three threads)"; \
	else cat $(OUT)/core-host-gdb.txt; echo "CORE SMOKE FAIL: the host's gdb cannot read $(OUT)/core.segv"; exit 1; fi
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/core-root.img >/dev/null \
		&& echo "CORE DISK PASS (e2fsck after the cores on the root)" \
		|| { echo "CORE SMOKE FAIL: e2fsck rejects $(OUT)/core-root.img"; exit 1; }
# W44-S06: make runtime-groundwork-smoke, the M44 demo (in make test):
# burrow logs in on go-unix.img (a fresh ext2 root; DEVDATA at /opt/dev
# with gdb; the JAVAMIN disk at /opt/java, S02's JDK 25 trimmed to
# java.base by scripts/javamin.sh, make javamin; JAVATESTS at /mnt with
# tests/javamin's classes, rtpatterns and rtmemory, and the host's lines
# for each) and runs tests/javamin/check.sh: the pattern programs and the
# JDK's version and Hello, with the JIT and with -Xint, print the host's
# lines; Hoard's crash leaves a core gdb opens (tests/smoke/keys/javamin.keys,
# tests/smoke/expect/javamin.txt); e2fsck afterwards. The root is a fresh
# 512 MiB one: the JVM's core is about 100 MB and filled the 64M test root.
JAVAMIN_SIZE ?= 128M
JAVAMIN_ROOT_SIZE ?= 512M
javamin: $(BUILD)/javamin-data.img
$(BUILD)/javamin-root/jdk/bin/java: scripts/javamin.sh | $(BUILD)
	scripts/javamin.sh $(BUILD)/runtimes-root $(BUILD)/javamin-root $(OBJCOPY)
$(BUILD)/javamin-data.img: $(wildcard $(BUILD)/javamin-root/jdk/man/mandoc.db) $(BUILD)/javamin-root/jdk/bin/java scripts/mkext2.py
	python3 scripts/mkext2.py $(BUILD)/javamin-root JAVAMIN $@ $(JAVAMIN_SIZE)
JAVAMIN_TESTS := tests/javamin/Hello.java tests/javamin/Hoard.java tests/javamin/check.sh
$(BUILD)/javamin-tests.img: $(JAVAMIN_TESTS) $(BUILD)/javamin-root/jdk/bin/java $(BUILD)/user/rtpatterns $(BUILD)/user/rtmemory \
		$(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/javamin-tests && mkdir -p $(BUILD)/javamin-tests
	cp tests/javamin/check.sh $(BUILD)/user/rtpatterns $(BUILD)/user/rtmemory $(BUILD)/javamin-tests/
	$(BUILD)/runtimes-root/jdk/bin/javac --release 25 -d $(BUILD)/javamin-tests tests/javamin/Hello.java tests/javamin/Hoard.java
	t=$$(mktemp -d) && $(BUILD)/user/rtpatterns $$t > $(BUILD)/javamin-tests/rtpatterns-host.txt 2>&1; rm -rf $$t
	$(BUILD)/user/rtmemory > $(BUILD)/javamin-tests/rtmemory-host.txt 2>&1
	J=$(abspath $(BUILD)/javamin-root/jdk/bin/java); cd $(BUILD)/javamin-tests && \
		$$J -version 2>&1 | head -1 > version-host.txt && \
		$$J -cp . Hello > hello-host.txt 2>&1 && $$J -Xint -cp . Hello > hello-xint-host.txt 2>&1
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javatests -size 40 ../$(BUILD)/javamin-tests
JAVAMIN_DRIVES = $(call virtio_drive,$(OUT)/javamin-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/javamin-data.img) $(call virtio_drive,$(BUILD)/javamin-tests.img)
runtime-groundwork-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/gdb ] && [ -x $(BUILD)/runtimes-root/jdk/bin/jlink ]; then \
		$(MAKE) --no-print-directory runtime-groundwork-smoke-run; \
	else echo "RUNTIME GROUNDWORK SMOKE SKIP (make busybox ports git tmux gdb runtimes)"; fi
runtime-groundwork-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/dev-data.img $(BUILD)/javamin-data.img \
		$(BUILD)/javamin-tests.img
	rm -f $(OUT)/javamin-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/javamin-root.img $(JAVAMIN_ROOT_SIZE)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVAMIN_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/javamin.txt 600 tests/smoke/keys/javamin.keys
	@! grep -a 'jx: .* FAIL' $(OUT)/smoke-javamin.log || { echo "RUNTIME GROUNDWORK SMOKE FAIL: a check failed"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/javamin-root.img >/dev/null \
		&& echo "RUNTIME GROUNDWORK DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "RUNTIME GROUNDWORK SMOKE FAIL: e2fsck rejects $(OUT)/javamin-root.img"; exit 1; }
# W45-S01: make java makes the JAVADATA disk (build/java-data.img, ext2,
# at /opt/java): S02's pinned Temurin JDK 25 for musl, whole, every launcher
# exempt from W^X by user.pax.flags "m" on the disk (scripts/paxmark.sh,
# W45-S04: its bytes as shipped, for jlink), JAVA_HOME in java.env; /etc/profile
# puts /opt/java/jdk/bin in PATH. make jtreg fetches Adoptium's test image
# and the JDK's test sources for the same release and builds jtreg
# (scripts/jtreg.sh, pinned in ~/.cache/burrow-java) into build/java-suite.
# make java-host-tests runs tests/java/jtreg-list.txt on the host with the
# same JDK (tests/java/run-jtreg.sh, JAVA_HOST_CONC at a time, the work
# tree in WSL's /tmp: jtreg writes many small files), its results in
# build/java-tests-host.txt, the expected results for make java-tests.
JAVA_DATA_SIZE ?= 512M
JAVA_HOST_CONC ?= 8
JAVA_HOST_WORK ?= /tmp/burrow-jtreg-host
java: $(BUILD)/java-data.img
JAVA_CACHE ?= $(HOME)/.cache/burrow-java
$(BUILD)/java-root/jdk/bin/java: scripts/java.sh $(wildcard $(JAVA_CACHE)/maven/bin/mvn) \
		$(wildcard $(JAVA_CACHE)/xawt/libawt_xawt.so) | $(BUILD)
	scripts/java.sh $(BUILD)/runtimes-root $(BUILD)/java-root
$(BUILD)/java-data.img: $(wildcard $(BUILD)/java-root/jdk/man/mandoc.db) $(BUILD)/java-root/jdk/bin/java scripts/mkext2.py scripts/paxmark.sh
	python3 scripts/mkext2.py $(BUILD)/java-root JAVADATA $@ $(JAVA_DATA_SIZE)
	scripts/paxmark.sh $@ /jdk/bin $(BUILD)/java-root/jdk/bin
jtreg: | $(BUILD)
	scripts/jtreg.sh $(BUILD)/java-suite
java-host-tests: tests/java/run-jtreg.sh tests/java/jtreg-list.txt
	@[ -f $(BUILD)/java-suite/jtreg/lib/jtreg.jar ] && [ -x $(BUILD)/runtimes-root/jdk/bin/java ] 		|| { echo "JAVA HOST TESTS: make runtimes jtreg first"; exit 1; }
	rm -rf $(JAVA_HOST_WORK)
	sh tests/java/run-jtreg.sh $(abspath $(BUILD)/runtimes-root/jdk) $(abspath $(BUILD)/java-suite/test) 		$(abspath $(BUILD)/java-suite/image) $(abspath $(BUILD)/java-suite/jtreg) $(JAVA_HOST_WORK) 		$(abspath tests/java/jtreg-list.txt) $(JAVA_HOST_CONC) 4
	cp $(JAVA_HOST_WORK)/results.txt $(BUILD)/java-tests-host.txt
# W45-S02: make java-smoke (in make test): burrow logs in on go-unix.img
# (a fresh 1 GiB ext2 root; JAVADATA at /opt/java; JAVASUITE, the ext2
# disk of make jtreg's tree, at /opt/jtreg; JAVATESTS at /mnt with
# tests/java's programs, the census's and the host's lines for each) and
# runs tests/java/check.sh: javac, Census with the JIT, C1 and -Xint, Gc
# under five collectors, a jar, jshell, jps, jcmd and a SIGQUIT thread dump,
# and tests/java/smoke-list.txt through jtreg, each as on the host
# (tests/smoke/keys/java.keys, tests/smoke/expect/java.txt); e2fsck after.
JAVA_SUITE_SIZE ?= 1G
JAVA_ROOT_SIZE ?= 1G
JAVA_MEM ?= 2G
$(BUILD)/java-suite.img: scripts/jtreg.sh scripts/mkext2.py
	@[ -f $(BUILD)/java-suite/jtreg/lib/jtreg.jar ] || { echo "java-suite.img: make jtreg first"; exit 1; }
	python3 scripts/mkext2.py $$(readlink -f $(BUILD)/java-suite) JAVASUITE $@ $(JAVA_SUITE_SIZE)
JAVA_TESTS := tests/java/check.sh tests/java/Gc.java tests/java/run-jtreg.sh tests/java/smoke-list.txt \
	tests/runtimes/java/Census.java tests/runtimes/java/Idle.java
$(BUILD)/java-tests.img: $(JAVA_TESTS) $(BUILD)/java-root/jdk/bin/java \
		$(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	@[ -f $(BUILD)/java-suite/jtreg/lib/jtreg.jar ] || { echo "java-tests.img: make jtreg first"; exit 1; }
	rm -rf $(BUILD)/java-tests && mkdir -p $(BUILD)/java-tests && cp $(JAVA_TESTS) $(BUILD)/java-tests/
	JAVA_HOME=$(abspath $(BUILD)/runtimes-root/jdk) PATH=$(abspath $(BUILD)/runtimes-root/jdk/bin):$$PATH \
		sh tests/java/check.sh $(abspath $(BUILD)/java-tests) $$(readlink -f $(BUILD)/java-suite) \
		/tmp/burrow-java-check-host host > $(BUILD)/java-check-host.txt 2>&1; rm -rf /tmp/burrow-java-check-host
	@grep -q '^jv: checks done' $(BUILD)/java-check-host.txt || { cat $(BUILD)/java-check-host.txt; exit 1; }
	@! grep -q ' Failed$$\| Error$$' $(BUILD)/java-tests/host/jtreg.txt || \
		{ echo "java-tests.img: smoke-list.txt fails on the host:"; grep -v Passed $(BUILD)/java-tests/host/jtreg.txt; exit 1; }
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javatests -size 40 ../$(BUILD)/java-tests
JAVA_DRIVES = $(call virtio_drive,$(OUT)/java-root.img) $(call virtio_drive,$(BUILD)/java-data.img) \
	$(call virtio_drive,$(BUILD)/java-suite.img) $(call virtio_drive,$(BUILD)/java-tests.img)
java-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/runtimes-root/jdk/bin/java ] && [ -f $(BUILD)/java-suite/jtreg/lib/jtreg.jar ]; then \
		$(MAKE) --no-print-directory java-smoke-run; \
	else echo "JAVA SMOKE SKIP (make busybox runtimes java jtreg)"; fi
java-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/java-data.img $(BUILD)/java-suite.img $(BUILD)/java-tests.img
	rm -f $(OUT)/java-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/java-root.img $(JAVA_ROOT_SIZE)
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/java.txt 900 tests/smoke/keys/java.keys
	@! grep -a 'jv: .* FAIL' $(OUT)/smoke-java.log || { echo "JAVA SMOKE FAIL: a check failed"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/java-root.img >/dev/null \
		&& echo "JAVA DISK PASS (e2fsck after Java on the root)" \
		|| { echo "JAVA SMOKE FAIL: e2fsck rejects $(OUT)/java-root.img"; exit 1; }
# W45-S05: make java-net-smoke (in make test): root on go-busybox-dhcp.img
# (DHCP; JAVADATA; the JAVANET disk at /mnt with tests/java's NetCheck and
# Serve, compiled on the host) fetches the test CA with wget, keytool makes
# a truststore of it, NetCheck fetches over HTTP and HTTPS from
# net-smoke.sh's servers, is refused another name and an unknown CA, runs
# TCP and Unix-domain echo servers with 64 clients each and looks names up;
# then the host fetches from Serve, com.sun.net.httpserver, through hostfwd
# (tests/smoke/java-net.sh, keys/java-net.keys, expect/java-net.txt).
JAVA_NET_TESTS := tests/java/NetCheck.java tests/java/Serve.java
$(BUILD)/java-net.img: $(JAVA_NET_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	@[ -x $(BUILD)/runtimes-root/jdk/bin/javac ] || { echo "java-net.img: make runtimes first"; exit 1; }
	rm -rf $(BUILD)/java-net && mkdir -p $(BUILD)/java-net && cp $(JAVA_NET_TESTS) $(BUILD)/java-net/
	$(BUILD)/runtimes-root/jdk/bin/javac --release 25 -d $(BUILD)/java-net $(JAVA_NET_TESTS)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javanet -size 40 ../$(BUILD)/java-net
JAVA_NET_DRIVES = $(call virtio_drive,$(BUILD)/java-data.img) $(call virtio_drive,$(BUILD)/java-net.img)
java-net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/runtimes-root/jdk/bin/java ]; then $(MAKE) --no-print-directory java-net-smoke-run; \
	else echo "JAVA NET SMOKE SKIP (make busybox runtimes java)"; fi
java-net-smoke-run: $(BUILD)/go-busybox-dhcp.img $(BUILD)/java-data.img $(BUILD)/java-net.img
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_NET_DRIVES)" tests/smoke/java-net.sh $(BUILD) $(BUILD)/go-busybox-dhcp.img 600
# W45-S06: make maven-repo downloads Maven 3.9.16 (pinned) and builds
# tests/java/demo once on the host into a fresh local repository, every
# file pinned in tests/java/m2.sha256 (scripts/maven-repo.sh,
# ~/.cache/burrow-java); make java then puts Maven on JAVADATA. make
# java-maven-smoke (in make test): burrow on go-unix.img (a fresh ext2
# root; JAVADATA; JAVAMAVEN at /mnt with the demo and tests/java/settings.xml)
# builds and tests the demo with Maven from the host's copy of the
# repository (tests/smoke/java-maven.sh), runs its jar and builds again
# offline; e2fsck afterwards; the host builds the demo first from the same
# repository, and tests/java/surefire-compare.py wants Burrow's surefire
# report (read back with debugfs) to have its test cases and outcomes.
maven-repo:
	scripts/maven-repo.sh $(BUILD)/runtimes-root
# W45-S07: make java-xawt builds AWT's X11 library, libawt_xawt.so, from
# the JDK's pinned sources with W30's cross GCC against the GTK stage's X
# libraries (scripts/java-xawt.sh, user/java/xawt-region.c: BUG-0175) into
# $(JAVA_CACHE)/xawt; make java then puts it in JAVADATA's jdk/lib.
java-xawt:
	scripts/java-xawt.sh $(BUILD)/runtimes-root
JAVA_MAVEN_TESTS := tests/java/settings.xml $(shell find tests/java/demo -type f 2>/dev/null)
$(BUILD)/java-maven.img: $(JAVA_MAVEN_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/java-maven && mkdir -p $(BUILD)/java-maven && cp -R tests/java/demo tests/java/settings.xml $(BUILD)/java-maven/
	rm -rf $(BUILD)/java-maven/demo/target
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javamaven -size 40 ../$(BUILD)/java-maven
JAVA_MAVEN_DRIVES = $(call virtio_drive,$(OUT)/java-maven-root.img) $(call virtio_drive,$(BUILD)/java-data.img) \
	$(call virtio_drive,$(BUILD)/java-maven.img)
java-maven-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/runtimes-root/jdk/bin/java ] && [ -d $(JAVA_CACHE)/m2 ]; then \
		$(MAKE) --no-print-directory java-maven-smoke-run; \
	else echo "JAVA MAVEN SMOKE SKIP (make busybox runtimes maven-repo java)"; fi
java-maven-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/java-data.img $(BUILD)/java-maven.img
	@[ -x $(BUILD)/java-root/maven/bin/mvn ] || { echo "JAVA MAVEN SMOKE FAIL: JAVADATA has no Maven (make maven-repo java)"; exit 1; }
	rm -f $(OUT)/java-maven-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/java-maven-root.img $(JAVA_ROOT_SIZE)
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_MAVEN_DRIVES)" JAVA_CACHE=$(JAVA_CACHE) tests/smoke/java-maven.sh 900
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/java-maven-root.img >/dev/null \
		&& echo "JAVA MAVEN DISK PASS (e2fsck after Maven on the root)" \
		|| { echo "JAVA MAVEN SMOKE FAIL: e2fsck rejects $(OUT)/java-maven-root.img"; exit 1; }
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/demo/target/surefire-reports/TEST-burrow.demo.PrimesTest.xml' \
		$(OUT)/java-maven-root.img > $(OUT)/java-maven-surefire.xml 2>/dev/null
	python3 tests/java/surefire-compare.py $(OUT)/java-maven-host/demo/target/surefire-reports/TEST-burrow.demo.PrimesTest.xml \
		$(OUT)/java-maven-surefire.xml
# W45-S08: make java-swing-smoke (in make test): burrow on go-unix.img (a
# fresh ext2 root; the X, GTK and JAVADATA disks; the JAVASWING disk of
# tests/java/swing at /mnt; the tablet) runs tests/java/swing/SwingCheck.java
# in dwm with AWT's X11 library (make java-xawt): typed text and a click
# by the tablet, each waited for by pixel (tests/smoke/keys/java-swing.keys,
# expect/java-swing.txt, java-swing.screen); e2fsck.
$(BUILD)/java-swing.img: $(wildcard tests/java/swing/*) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javaswing -size 40 ../tests/java/swing
JAVA_SWING_DRIVES = $(call virtio_drive,$(OUT)/java-swing-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/java-data.img) \
	$(call virtio_drive,$(BUILD)/java-swing.img) $(TABLET_DEV)
java-swing-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -x $(BUILD)/gtk-root/bin/gtk3-widget-factory ] \
		&& [ -f $(JAVA_CACHE)/xawt/libawt_xawt.so ]; then \
		$(MAKE) --no-print-directory java-swing-smoke-run; \
	else echo "JAVA SWING SMOKE SKIP (make busybox x11 xorg gtk runtimes java-xawt java)"; fi
java-swing-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/java-data.img $(BUILD)/java-swing.img
	rm -f $(OUT)/java-swing-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/java-swing-root.img $(JAVA_ROOT_SIZE)
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_SWING_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/java-swing.txt 600 tests/smoke/keys/java-swing.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/java-swing-root.img >/dev/null \
		&& echo "JAVA SWING DISK PASS (e2fsck after Swing on the root)" \
		|| { echo "JAVA SWING SMOKE FAIL: e2fsck rejects $(OUT)/java-swing-root.img"; exit 1; }
# The M45 demo (W45-S09, in make test): tests/smoke/java-demo.sh, burrow on
# go-unix.img (a fresh ext2 root; the X, GTK, JAVADATA and JAVAMAVEN disks;
# the tablet) builds and tests tests/java/demo with Maven from the host's
# copy of the pinned repository, then a dwm session runs its
# burrow.demo.Report: an HTTPS fetch from net-smoke.sh's TLS server, primes
# on every CPU, a Swing view waited for by pixel, and a report
# tests/smoke/javademo-host.py checks through hostfwd; e2fsck. No FIXED_RTC:
# net-smoke.sh's certificate is valid from today for a day.
JAVA_DEMO_DRIVES = $(call virtio_drive,$(OUT)/java-demo-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/java-data.img) \
	$(call virtio_drive,$(BUILD)/java-maven.img) $(TABLET_DEV)
java-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -x $(BUILD)/gtk-root/bin/gtk3-widget-factory ] \
		&& [ -f $(JAVA_CACHE)/xawt/libawt_xawt.so ] && [ -d $(JAVA_CACHE)/m2 ]; then \
		$(MAKE) --no-print-directory java-demo-smoke-run; \
	else echo "JAVA DEMO SMOKE SKIP (make busybox x11 xorg gtk runtimes java-xawt maven-repo java)"; fi
java-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/java-data.img $(BUILD)/java-maven.img
	rm -f $(OUT)/java-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/java-demo-root.img $(JAVA_ROOT_SIZE)
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_DEMO_DRIVES)" JAVA_CACHE=$(JAVA_CACHE) tests/smoke/java-demo.sh $(BUILD) $(BUILD)/go-unix.img 1800
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/java-demo-root.img >/dev/null \
		&& echo "JAVA DEMO DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "JAVA DEMO SMOKE FAIL: e2fsck rejects $(OUT)/java-demo-root.img"; exit 1; }
# How fast Java is (W45-S09, not in make test): tests/java/bench/Bench.java
# on go-busybox.img with the JAVADATA and JAVABENCH disks, then on the host
# with the same JDK on four of its CPUs ($(OUT)/javabench-host.txt);
# tests/smoke/java-budgets.py compares them (budgets for ACCEL=tcg and kvm).
$(BUILD)/java-bench.img: tests/java/bench/Bench.java $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label javabench -size 40 ../tests/java/bench
JAVA_BENCH_DRIVES = $(call virtio_drive,$(BUILD)/java-data.img) $(call virtio_drive,$(BUILD)/java-bench.img)
java-bench: $(BUILD)/go-busybox.img $(BUILD)/java-data.img $(BUILD)/java-bench.img
	MEM=$(JAVA_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_BENCH_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/java-bench.txt 1200 tests/smoke/keys/java-bench.keys
	cd tests/java/bench && taskset -c 0-3 $(abspath $(BUILD))/runtimes-root/jdk/bin/java Bench.java Bench.java > $(abspath $(OUT))/javabench-host.txt
	python3 tests/smoke/java-budgets.py $(OUT)/smoke-java-bench.log $(OUT)/javabench-host.txt
# W45-S03, S04: make java-tests (not in make test: hours) runs a part of
# tests/java/jtreg-list.txt on Burrow: the entries matching JAVA_TESTS_PART
# (a grep -E pattern; all of them by default; S03 took lang, concurrency
# and HotSpot, S04 nio, net and io) through tests/java/run-jtreg.sh, as
# burrow on go-unix.img (a fresh ext2 root of JAVA_TESTS_ROOT_SIZE, sparse: run it
# with OUT in WSL's own file system, where it stays sparse;
# JAVADATA; JAVASUITE; the JAVARUN disk at /mnt with the script, the part's
# list and JAVA_TESTS_CONC), JAVA_TESTS_SMP CPUs and JAVA_TESTS_MEM;
# the results are read back with debugfs and tests/java/compare.py wants
# every test of the part that passed on the host (build/java-tests-host.txt,
# make java-host-tests) to pass or be named in tests/java/skips.txt.
# JAVA_TESTS_LIST names a list file to run instead (the tests one run
# found different, run again alone). 12 GiB: at 6 the out-of-memory killer
# ended GC stress tests that pass on the host's 32 GB. 16 GiB of root
# (sparse): nio's tests write files past 2 GiB beside each other (W45-S04).
JAVA_TESTS_PART ?= .
JAVA_TESTS_LIST ?=
JAVA_TESTS_CONC ?= 6
JAVA_TESTS_SMP ?= 8
JAVA_TESTS_MEM ?= 12G
JAVA_TESTS_ROOT_SIZE ?= 16G
JAVA_TESTS_TIMEOUT ?= 43200
JAVA_RUN_DRIVES = $(call virtio_drive,$(OUT)/java-tests-root.img) $(call virtio_drive,$(BUILD)/java-data.img) \
	$(call virtio_drive,$(BUILD)/java-suite.img) $(call virtio_drive,$(OUT)/java-run.img)
java-tests: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/java-data.img $(BUILD)/java-suite.img tests/java/run-jtreg.sh \
		tests/java/jtreg-list.txt tests/java/compare.py tests/java/skips.txt
	@[ -f $(BUILD)/java-tests-host.txt ] || { echo "JAVA TESTS: make java-host-tests first"; exit 1; }
	rm -rf $(OUT)/java-run && mkdir -p $(OUT)/java-run && cp tests/java/run-jtreg.sh $(OUT)/java-run/
	$(if $(JAVA_TESTS_LIST),grep -v '^#' $(JAVA_TESTS_LIST),grep -v '^#' tests/java/jtreg-list.txt | grep -E '$(JAVA_TESTS_PART)') > $(OUT)/java-run/list.txt
	echo $(JAVA_TESTS_CONC) > $(OUT)/java-run/conc
	cd kernel && $(GO) run ./cmd/mkfat -o $(abspath $(OUT))/java-run.img -label javarun -size 40 $(abspath $(OUT))/java-run
	rm -f $(OUT)/java-tests-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/java-tests-root.img $(JAVA_TESTS_ROOT_SIZE)
	SMP=$(JAVA_TESTS_SMP) MEM=$(JAVA_TESTS_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(JAVA_RUN_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/java-tests.txt $(JAVA_TESTS_TIMEOUT) tests/smoke/keys/java-tests.keys \
		> $(OUT)/java-tests-smoke.out 2>&1; boot=$$?; tail -3 $(OUT)/java-tests-smoke.out; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/jt/results.txt' $(OUT)/java-tests-root.img > $(OUT)/java-tests-burrow.txt 2>/dev/null; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/jt.out' $(OUT)/java-tests-root.img > $(OUT)/java-tests-burrow.out 2>/dev/null; \
	prefixes=$$(sed 's#^hotspot/jtreg/#hotspot/#' $(OUT)/java-run/list.txt | paste -sd,); \
	python3 tests/java/compare.py -prefix "$$prefixes" $(BUILD)/java-tests-host.txt $(OUT)/java-tests-burrow.txt tests/java/skips.txt && exit $$boot
GDB_TESTS := tests/gdb/threads.c tests/gdb/crash.c tests/gdb/threads.gdb tests/gdb/crash.gdb tests/gdb/attach.gdb \
	tests/gdb/tui.gdb tests/gdb/run.sh
$(BUILD)/gdb-tests.img: $(GDB_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/gdb-tests && mkdir -p $(BUILD)/gdb-tests && cp $(GDB_TESTS) $(BUILD)/gdb-tests/
	cd $(BUILD)/gdb-tests && $(GCC_CROSS) -g -O0 -static -o crash-host crash.c
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label gdbtests -size 40 ../$(BUILD)/gdb-tests
GDB_DRIVES = $(call virtio_drive,$(OUT)/gdb-root.img) $(call virtio_drive,$(BUILD)/gcc-data.img) \
	$(call virtio_drive,$(BUILD)/dev-data.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gdb-tests.img)
gdb-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/gdb ] && [ -f $(BUILD)/gcc-data.img ] && \
		[ -f $(BUILD)/x11-root/bin/Xorg ] && [ -x $(GCC_CROSS) ] && command -v gdb > /dev/null; then \
		$(MAKE) --no-print-directory gdb-smoke-run; \
	else echo "GDB SMOKE SKIP (make busybox ports gcc x11 xorg git tmux gdb, and the host's gdb)"; fi
gdb-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/x11-data.img $(BUILD)/gdb-tests.img \
		tests/gdb/compare.py tests/smoke/gdb-remote.py
	cp $(ROOT_TEST) $(OUT)/gdb-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GDB_DRIVES)" GCC_CROSS=$(GCC_CROSS) tests/smoke/gdb-smoke.sh $(BUILD) 600
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gdb-root.img >/dev/null \
		&& echo "GDB DISK PASS (e2fsck after gdb on the root)" \
		|| { echo "GDB SMOKE FAIL: e2fsck rejects $(OUT)/gdb-root.img"; exit 1; }
# W35-S04: make strace-smoke (in make test) boots go-unix.img on a fresh ext2
# root with DEVDATA and STRACETESTS (tests/strace and fixed, built static
# with musl, at /mnt): burrow runs tests/strace/trace-fixed.sh, whose lines
# tests/strace/compare.py wants as the host's (the same strace and fixed run
# by the same script on the host first), and tests/strace/check.sh: strace -f
# of a pipeline, -c's summary, -p attaching and detaching, -e trace= filters
# (tests/smoke/keys/strace.keys, tests/smoke/expect/strace.txt).
STRACE_TESTS := tests/strace/trace-fixed.sh tests/strace/check.sh
$(BUILD)/strace-tests/fixed: tests/strace/fixed.c | $(BUILD)
	@command -v $(MUSL_GCC) >/dev/null || { echo "$(MUSL_GCC) not found: install musl-tools or set MUSL_GCC=..."; exit 1; }
	mkdir -p $(dir $@) && $(MUSL_GCC) -static -Os -o $@ $<
$(BUILD)/strace-tests.img: $(STRACE_TESTS) $(BUILD)/strace-tests/fixed $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	cp $(STRACE_TESTS) $(BUILD)/strace-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label stracetests -size 40 ../$(BUILD)/strace-tests
STRACE_DRIVES = $(call virtio_drive,$(OUT)/strace-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/strace-tests.img)
strace-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/strace ]; then \
		$(MAKE) --no-print-directory strace-smoke-run; else echo "STRACE SMOKE SKIP (make busybox ports git strace)"; fi
strace-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/strace-tests.img tests/strace/compare.py
	w=$$(mktemp -d /tmp/burrow-strace.XXXXXX) && sh tests/strace/trace-fixed.sh $(CURDIR)/$(BUILD)/dev-root/bin/strace \
		$(CURDIR)/$(BUILD)/strace-tests/fixed $$w/work > $(OUT)/strace-host.out; s=$$?; rm -rf $$w; exit $$s
	cp $(ROOT_TEST) $(OUT)/strace-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(STRACE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/strace.txt 400 tests/smoke/keys/strace.keys
	python3 tests/strace/compare.py $(OUT)/strace-host.out $(OUT)/smoke-strace.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/strace-root.img >/dev/null \
		&& echo "STRACE DISK PASS (e2fsck after strace on the root)" \
		|| { echo "STRACE SMOKE FAIL: e2fsck rejects $(OUT)/strace-root.img"; exit 1; }
# W34-S07 (M34): make dev-demo-smoke (in make test): burrow on go-unix.img (a
# fresh ext2 root; DEVDATA, NETDATA, the X, GTK and GCCDATA disks, on
# virtio-blk) clones tests/devdemo from the host over HTTPS, changes README.md
# in Neovim and msg.h in Geany, builds and runs it with Geany's Make and on
# the console, commits and pushes over ssh (tests/smoke/dev-demo.sh,
# keys/dev-demo.keys; pixels in expect/dev-demo.screen); the host's git
# checks the push and its gcc runs it; e2fsck after.
DEV_DEMO_DRIVES = $(call virtio_drive,$(OUT)/dev-demo-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/net-data.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img)
dev-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/nvim ] && [ -f $(BUILD)/net-root/bin/dropbear ] && \
		[ -f $(BUILD)/x11-root/bin/Xorg ] && [ -x $(BUILD)/gtk-root/bin/geany ] && [ -f $(BUILD)/gcc-data.img ]; then \
		$(MAKE) --no-print-directory dev-demo-smoke-run; \
	else echo "DEV DEMO SMOKE SKIP (make busybox ports net-ports x11 xorg gcc gtk git nvim)"; fi
dev-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/net-data.img \
		$(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/gcc-data.img tests/smoke/dev-demo.sh $(wildcard tests/devdemo/*)
	cp $(ROOT_TEST) $(OUT)/dev-demo-root.img
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DEV_DEMO_DRIVES)" tests/smoke/dev-demo.sh $(BUILD) $(BUILD)/go-unix.img 600
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/dev-demo-root.img >/dev/null \
		&& echo "DEV DEMO DISK PASS (e2fsck after the M34 demo)" \
		|| { echo "DEV DEMO SMOKE FAIL: e2fsck rejects $(OUT)/dev-demo-root.img"; exit 1; }
# W34-S04: make nvim-smoke boots go-unix.img on a fresh ext2 root with
# DEVDATA, the X disk and NVIMTESTS (tests/nvim at /mnt): a login on the
# screen console has TERM=linux; nvim edits, saves and reopens a file there
# with the user's own init.lua (:Burrow), :terminal runs busybox sh; then
# the same in st under dwm. Pixels in tests/smoke/expect/nvim.screen;
# e2fsck after.
NVIM_TESTS := tests/nvim/init.lua
$(BUILD)/nvim-tests.img: $(NVIM_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/nvim-tests && mkdir -p $(BUILD)/nvim-tests && cp $(NVIM_TESTS) $(BUILD)/nvim-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label nvimtests -size 40 ../$(BUILD)/nvim-tests
NVIM_DRIVES = $(call virtio_drive,$(OUT)/nvim-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) \
	$(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/nvim-tests.img)
nvim-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/nvim ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory nvim-smoke-run; else echo "NVIM SMOKE SKIP (make busybox x11 xorg ports git nvim)"; fi
nvim-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/dev-data.img $(BUILD)/x11-data.img $(BUILD)/nvim-tests.img
	cp $(ROOT_TEST) $(OUT)/nvim-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NVIM_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/nvim.txt 600 tests/smoke/keys/nvim.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/nvim-root.img >/dev/null \
		&& echo "NVIM DISK PASS (e2fsck after nvim on the root)" \
		|| { echo "NVIM SMOKE FAIL: e2fsck rejects $(OUT)/nvim-root.img"; exit 1; }
DEV_DATA_SIZE ?= 160M
$(BUILD)/dev-data.img: $(wildcard $(BUILD)/dev-root/share/man/mandoc.db) $(BUILD)/dev-root/bin/git $(wildcard $(BUILD)/dev-root/bin/nvim $(BUILD)/dev-root/bin/tmux $(BUILD)/dev-root/bin/fzf $(BUILD)/dev-root/bin/rg $(BUILD)/dev-root/bin/fd $(BUILD)/dev-root/bin/less $(BUILD)/dev-root/bin/strace $(BUILD)/dev-root/bin/gdb $(BUILD)/dev-root/bin/lsblk $(BUILD)/dev-root/bin/gawk $(BUILD)/dev-root/bin/btop) user/dev/dev.env scripts/mkext2.py
	cp user/dev/dev.env $(BUILD)/dev-root/dev.env
	python3 scripts/mkext2.py $(BUILD)/dev-root DEVDATA $@ $(DEV_DATA_SIZE)
# W34-S02: make git-smoke: burrow on go-unix.img (a fresh ext2 root, DEVDATA,
# NETDATA for dbclient, the GITTESTS disk of tests/git at /mnt, on
# virtio-blk) runs tests/git/list.sh and remote.sh against the host: HTTPS
# from tls-server.py, ssh from Burrow's dropbear run on the host's loopback
# (tests/smoke/git-net.sh); tests/git/compare.py wants the host's lines, the
# host's git checks the push; e2fsck afterwards (skips without make busybox
# ports net-ports git).
GIT_MEM ?= 1G
GIT_TESTS := tests/git/list.sh tests/git/remote.sh tests/git/ssh-wrap.sh
$(BUILD)/git-tests.img: $(GIT_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/git-tests && mkdir -p $(BUILD)/git-tests && cp $(GIT_TESTS) $(BUILD)/git-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label gittests -size 40 ../$(BUILD)/git-tests
GIT_DRIVES = $(call virtio_drive,$(OUT)/git-test-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) 	$(call virtio_drive,$(BUILD)/net-data.img) $(call virtio_drive,$(BUILD)/git-tests.img)
git-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/git ] && [ -f $(BUILD)/net-root/bin/dropbear ]; then 		$(MAKE) --no-print-directory git-smoke-run; 	else echo "GIT SMOKE SKIP (make busybox ports net-ports git builds what it needs)"; fi
git-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/dev-data.img $(BUILD)/net-data.img $(BUILD)/git-tests.img tests/git/compare.py
	rm -f $(OUT)/git-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/git-test-root.img 256M
	MEM=$(GIT_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GIT_DRIVES)" tests/smoke/git-net.sh $(BUILD) $(BUILD)/go-unix.img 900
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/git-test-root.img >/dev/null 		&& echo "GIT DISK PASS (e2fsck after git on the root)" 		|| { echo "GIT SMOKE FAIL: e2fsck rejects $(OUT)/git-test-root.img"; exit 1; }
# W34-S02: git's own tests. scripts/git-suite.sh copies t/ with its helpers
# from git's build tree into GIT_SUITE_TREE (case-sensitive, in the cache)
# and makes the ext2 GITSUITE disk of it; tests/git/run-t.sh runs the files
# of tests/git/t-list.txt against the installed git, with busybox as the
# shell and the tools on both sides: `make git-host-tests` on the host
# (build/git-tests-host.out, the expected results, ~1 min), `make git-tests`
# on Burrow (go-unix.img, a fresh 512 MiB ext2 root, DEVDATA, GITSUITE at
# /mnt; four files at a time; not in make test), compared case by case by
# tests/git/t-compare.py against tests/git/t-skips.txt.
GIT_SUITE_TREE ?= $(HOME)/.cache/burrow-dev/suite
GIT_BB_DIR ?= $(HOME)/.cache/burrow-dev/busybox-bin
GIT_TESTS_MEM ?= 2G
$(BUILD)/git-suite.img: scripts/git-suite.sh tests/git/run-t.sh tests/git/t-list.txt $(BUILD)/dev-root/bin/git scripts/mkext2.py
	scripts/git-suite.sh $(GIT_SUITE_TREE) $@ 160M
git-host-tests: $(BUILD)/git-suite.img
	mkdir -p $(GIT_BB_DIR) && cp -f $(BUILD)/busybox $(GIT_BB_DIR)/ && \
		for a in $$($(BUILD)/busybox --list); do [ $$a = busybox ] || ln -sf busybox $(GIT_BB_DIR)/$$a; done
	PATH=$(GIT_BB_DIR) sh tests/git/run-t.sh $(GIT_SUITE_TREE) tests/git/t-list.txt $(HOME)/.cache/burrow-dev/t-trash 8 600 \
		$(abspath $(BUILD)/dev-root/bin) > $(BUILD)/git-tests-host.out 2>&1
	tail -1 $(BUILD)/git-tests-host.out
GIT_SUITE_DRIVES = $(call virtio_drive,$(OUT)/git-suite-root.img) $(call virtio_drive,$(BUILD)/dev-data.img) $(call virtio_drive,$(BUILD)/git-suite.img)
git-tests: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/dev-data.img $(BUILD)/git-suite.img tests/git/t-compare.py
	@[ -f $(BUILD)/git-tests-host.out ] || $(MAKE) --no-print-directory git-host-tests
	rm -f $(OUT)/git-suite-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/git-suite-root.img 512M
	MEM=$(GIT_TESTS_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GIT_SUITE_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/git-tests.txt 10800 tests/smoke/keys/git-tests.keys > $(OUT)/git-tests-smoke.out 2>&1; \
	boot=$$?; tail -3 $(OUT)/git-tests-smoke.out; \
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/git-tests.out' $(OUT)/git-suite-root.img > $(OUT)/git-tests-burrow.out 2>/dev/null; \
	python3 tests/git/t-compare.py $(BUILD)/git-tests-host.out $(OUT)/git-tests-burrow.out tests/git/t-skips.txt && exit $$boot
# W40-S01: `make sdl` (scripts/sdl.sh, pinned in ~/.cache/burrow-emu; needs
# make gcc x11 gtk for the toolchain and the pinned X and font sources):
# SDL2 with X11 and OSS, SDL2_mixer, _net, _image and _ttf for musl, shared
# under /opt/emu, into build/emu-root; the ext2 EMUDATA disk
# (build/emu-data.img) at /opt/emu. `make sdl-census`: sdltest and
# testsprite2 on the host's Xvfb under strace (kernel/proc TestCensusSdl).
# `make sdl-smoke` (in make test): sdltest in dwm on go-dev.img with the X
# and EMUDATA disks, the tablet and an AC'97 recorded (tests/smoke/keys/sdl.keys),
# then on the console (burrowfb, W40-S02), and a second boot at VIDEO_ODD.
sdl: | $(BUILD)
	scripts/sdl.sh $(BUILD)/emu-root
sdl-census:
	tests/regression/census-sdl.sh $(BUILD)
# W41-S01: `make podman` (scripts/podman.sh, pinned in ~/.cache/burrow-pod;
# needs make gcc gtk for the cross GCC, GLib's sources and meson, rustup's
# musl target): podman 6.2, conmon, netavark, aardvark-dns, catatonit, nft
# and passt, static, into build/pod-root; build/pod-data.img is the ext2
# PODDATA disk at /opt/pod.
POD_DATA_SIZE ?= 256M
podman: | $(BUILD)
	scripts/podman.sh $(BUILD)/pod-root
$(BUILD)/pod-data.img: $(wildcard $(BUILD)/pod-root/share/man/mandoc.db) $(wildcard $(BUILD)/pod-root/bin/* $(BUILD)/pod-root/libexec/podman/*) $(wildcard user/pod/etc/containers/*) user/pod/pod.env user/pod/burrow-apk user/pod/etc/burrow-apk.conf scripts/mkext2.py
	cp user/pod/pod.env $(BUILD)/pod-root/pod.env
	# W52-S03: burrow-apk and its default settings
	mkdir -p $(BUILD)/pod-root/bin $(BUILD)/pod-root/etc && install -m 755 user/pod/burrow-apk $(BUILD)/pod-root/bin/burrow-apk && cp user/pod/etc/burrow-apk.conf $(BUILD)/pod-root/etc/burrow-apk.conf
	rm -rf $(BUILD)/pod-root/etc/containers && mkdir -p $(BUILD)/pod-root/etc && cp -R user/pod/etc/containers $(BUILD)/pod-root/etc/containers
	python3 scripts/mkext2.py $(BUILD)/pod-root PODDATA $@ $(POD_DATA_SIZE) || { rm -f $@; exit 1; }
# W41-S01: `make pod-images` fetches the test images by digest once
# (scripts/pod-images.py, ~/.cache/burrow-pod/images); `make pod-census`
# traces podman and its tools on the host (tests/regression/census-pod.sh,
# kernel/proc TestCensusPod).
pod-images:
	python3 scripts/pod-images.py
pod-census: pod-images
	tests/regression/census-pod.sh $(BUILD)
# W52-S01: `make apk-mirror` fills ~/.cache/burrow-apk with Alpine 3.25's
# signed indexes and the packages in scripts/apk-mirror.lock, each checked
# by sha256 (scripts/apk-mirror.py; OFFLINE=1 fails instead of fetching);
# RELOCK=1 resolves user/apk/packages.txt again in the pinned image with the
# host's podman or docker and rewrites the lock. tests/smoke/apk-mirror.py
# serves the cache to apk. `make alpine-census` runs Alpine's programs under
# strace in that image with the cache as its only repository
# (tests/regression/census-alpine.sh, kernel/proc TestCensusAlpine).
# `make apk-tests` (in test-unit) tests the lock's parser, the checked
# fetches and the server on the host.
apk-mirror:
	python3 scripts/apk-mirror.py $(if $(RELOCK),--relock) $(if $(OFFLINE),--offline)
alpine-census: apk-mirror pod-images
	tests/regression/census-alpine.sh $(BUILD)
apk-tests:
	python3 tests/smoke/test_apk_mirror.py
# W52-S03: make apk-smoke: burrow-apk on go-unix.img, a fresh root with
# PODDATA, the host's registry and Alpine mirror (tests/smoke/apk-smoke.sh,
# keys/apk.keys): a keep-id container, mc htop ncdu from apk, htop on the
# console (apk.screen), export, /dev/shm shared, del, rm; each package
# fetched once; e2fsck.
APK_ROOT_SIZE ?= 512M
APK_TIMEOUT ?= 900
apk-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory apk-smoke-run; \
	else echo "APK SMOKE SKIP (make busybox podman)"; fi
apk-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/pod-data.img pod-images apk-mirror
	rm -f $(OUT)/apk-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/apk-root.img $(APK_ROOT_SIZE)
	MEM=2G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/apk-smoke.sh $(BUILD)/go-unix.img $(OUT)/apk-root.img $(BUILD)/pod-data.img $(APK_TIMEOUT)
# W52-S04: make alpine-smoke: Alpine's GTK and Qt programs in dwm, as
# burrow in a keep-id container (tests/smoke/alpine.sh, alpine-session.sh,
# keys/alpine.keys): go-unix.img on a fresh 3 GiB root with the X disk and
# PODDATA, the host's registry and mirror; ristretto, mousepad, galculator,
# qterminal and qalculate-qt by window and pixel (alpine.screen); the note
# mousepad saved read off the root; e2fsck. ALPINE_SMP=1 for one CPU.
# W52-S06: a second boot on its own fresh root, Firefox ESR
# (ALPINE_PART=firefox: alpine-firefox-session.sh, keys/alpine-firefox.keys;
# the host's pages over HTTP and HTTPS, a headless screenshot, a window,
# a second tab, the profile's session restored). ALPINE_PARTS picks boots.
ALPINE_ROOT_SIZE ?= 3G
ALPINE_TIMEOUT ?= 2400
ALPINE_PARTS ?= apps firefox
alpine-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ]; then $(MAKE) --no-print-directory alpine-smoke-run; \
	else echo "ALPINE SMOKE SKIP (make busybox podman x11)"; fi
alpine-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/x11-data.img $(BUILD)/pod-data.img pod-images apk-mirror
ifneq ($(filter apps,$(ALPINE_PARTS)),)
	rm -f $(OUT)/alpine-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/alpine-root.img $(ALPINE_ROOT_SIZE)
	MEM=4G $(if $(ALPINE_SMP),SMP=$(ALPINE_SMP)) QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/alpine.sh $(BUILD)/go-unix.img $(OUT)/alpine-root.img $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(ALPINE_TIMEOUT)
endif
ifneq ($(filter firefox,$(ALPINE_PARTS)),)
	rm -f $(OUT)/alpine-ff-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/alpine-ff-root.img $(ALPINE_ROOT_SIZE)
	ALPINE_PART=firefox MEM=4G $(if $(ALPINE_SMP),SMP=$(ALPINE_SMP)) QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/alpine.sh $(BUILD)/go-unix.img $(OUT)/alpine-ff-root.img $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(ALPINE_TIMEOUT)
endif
# W52-S07: make alpine-demo-smoke (in make test), the M52 demo
# (tests/smoke/alpine.sh with ALPINE_PART=demo, alpine-demo-session.sh,
# keys/alpine-demo.keys): a fresh root, with DEVDATA for Burrow's btop; htop
# in st beside btop, ristretto and qterminal tiled, mpg123's tone heard,
# Firefox on the host's page, qterminal exported and started from dmenu,
# then burrow-apk rm gives the space back (alpine-demo.screen; e2fsck).
alpine-demo-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/btop ]; then \
		$(MAKE) --no-print-directory alpine-demo-smoke-run; else echo "ALPINE DEMO SKIP (make busybox podman x11 git btop)"; fi
alpine-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(BUILD)/dev-data.img pod-images apk-mirror
	rm -f $(OUT)/alpine-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/alpine-demo-root.img $(ALPINE_ROOT_SIZE)
	ALPINE_PART=demo MEM=4G $(if $(ALPINE_SMP),SMP=$(ALPINE_SMP)) QEMU="$(QEMU)" SMOKE_OUT=$(OUT) \
		QEMU_MORE="-drive file=$(BUILD)/dev-data.img,format=raw,if=virtio,snapshot=on" \
		tests/smoke/alpine.sh $(BUILD)/go-unix.img $(OUT)/alpine-demo-root.img $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(ALPINE_TIMEOUT)
# W53: make alpine-programs-smoke (in make test), W53's everyday programs
# from Alpine, a boot per group on its own fresh root (tests/smoke/alpine.sh
# with ALPINE_PART=<part>: alpine-<part>-session.sh, keys/alpine-<part>.keys,
# expect/alpine-<part>.txt and .screen, alpine-<part>-host.sh's files and
# after-boot check). S02's docs: mutool's page checked off the root, feh's
# wallpaper, zathura's two pages, nsxiv's thumbnails, zathura from Thunar.
# S03's office: LibreOffice's and Gnumeric's conversions checked, Writer,
# Calc (a formula typed and saved) and Gnumeric by pixel; its 1 GiB of
# packages need a 5 GiB root. S04's keys: gpg with its curses pinentry in
# st, pass, Burrow's git (DEVDATA) signing through Alpine's gpg, KeePassXC
# and the clipboard. S05's files: rsync over ssh to the host's dropbear
# (build/net-root), restic's backup and restore, rclone to the host's
# WebDAV (tests/smoke/webdav-server.py) and rclone serve http. S06's
# media: mpv's frame and tone, GIMP's and Inkscape's exports and windows.
# PROGRAM_PARTS picks boots.
PROGRAM_PARTS ?= docs office keys files media mail
PROGRAM_ROOT_SIZE ?= 5G
alpine-programs-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && [ -x $(BUILD)/net-root/bin/dropbear ]; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run; else echo "ALPINE PROGRAMS SMOKE SKIP (make busybox podman x11 git net-ports)"; fi
alpine-programs-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(BUILD)/dev-data.img pod-images apk-mirror
	@set -e; for part in $(PROGRAM_PARTS); do \
		rm -f $(OUT)/alpine-$$part-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/alpine-$$part-root.img $(PROGRAM_ROOT_SIZE); \
		ALPINE_PART=$$part MEM=4G $(if $(ALPINE_SMP),SMP=$(ALPINE_SMP)) QEMU="$(QEMU)" SMOKE_OUT=$(OUT) DEV_IMG=$(BUILD)/dev-data.img NET_ROOT=$(BUILD)/net-root \
			tests/smoke/alpine.sh $(BUILD)/go-unix.img $(OUT)/alpine-$$part-root.img $(BUILD)/x11-data.img $(BUILD)/pod-data.img $(ALPINE_TIMEOUT); \
	done
# W53-S08: make alpine-programs-demo-smoke (in make test), the M53 demo
# (ALPINE_PART=programs-demo): a letter typed in Writer, its PDF opened from
# Thunar, signed with gpg, committed with Burrow's git, backed up with
# restic, a clip in mpv, the letter mailed, and the space given back.
alpine-programs-demo-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ]; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=programs-demo; else echo "ALPINE PROGRAMS DEMO SKIP (make busybox podman x11 git)"; fi
# W60-S01: make chat-smoke (in make test): Firefox on a chat page the host
# serves (tests/smoke/chat-server.py, tests/smoke/chat/) that asks of the
# browser what Slack's does (alpine.sh's part "chat").
chat-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ]; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=chat; else echo "CHAT SMOKE SKIP (make busybox podman x11 git)"; fi
# W60-S03: make browser-sound-smoke (in make test): what a page plays in
# Firefox (an <audio>, WebAudio beside another program, a clip in VP8 and
# Opus), heard in QEMU's recording (alpine.sh's part "sound").
browser-sound-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ]; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=sound; else echo "BROWSER SOUND SMOKE SKIP (make busybox podman x11 git)"; fi
# W61-S10: make browser-gl-smoke (in make test): WebGL, scrolling and a video
# in Firefox on a graphics card and on the CPU (alpine.sh's part "gl"; it
# needs a QEMU that draws: gl-can.sh)
browser-gl-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && [ -x $(BUILD)/emu-root/bin/gltest ] && QEMU="$(QEMU)" bash tests/smoke/gl-can.sh; then \
		$(MAKE) --no-print-directory $(BUILD)/emu-data.img alpine-programs-smoke-run PROGRAM_PARTS=gl; else echo "BROWSER GL SMOKE SKIP (make busybox podman x11 xorg git sdl mesa; a QEMU with virtio-vga-gl, /dev/dri)"; fi
# W61-S10: make real-browser-smoke (not in make test): the same page on this
# PC's own Intel chip, lent by scripts/realhw.sh; skips without
real-browser-smoke:
	@if [ -n "$(REALHW)" ]; then $(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=gl; else echo "REAL BROWSER SMOKE SKIP (no chip lent: scripts/realhw.sh gpu ...)"; fi
# W61-S11: make graphics-demo-smoke (in make test): the M61 demo: a note
# plays while Doom's window and a WebGL page are drawn by the card (alpine.sh's
# part "graphics"; what browser-gl-smoke needs, and make sdl-games)
graphics-demo-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && [ -x $(BUILD)/emu-root/bin/gltest ] && \
		[ -x $(BUILD)/emu-root/bin/chocolate-doom ] && QEMU="$(QEMU)" bash tests/smoke/gl-can.sh; then \
		$(MAKE) --no-print-directory $(BUILD)/emu-data.img alpine-programs-smoke-run PROGRAM_PARTS=graphics; else echo "GRAPHICS DEMO SMOKE SKIP (make busybox podman x11 xorg git sdl sdl-games mesa; a QEMU with virtio-vga-gl, /dev/dri)"; fi
# W61-S11: make real-demo-smoke (not in make test): the same on this PC's own
# graphics chip and sound card, heard by its microphone; skips unless both are
# lent: scripts/realhw.sh sound+gpu
real-demo-smoke:
	@if [ -n "$(REALHW_GPU)" ] && [ -n "$(REALHW_SOUND)" ]; then $(MAKE) --no-print-directory $(BUILD)/emu-data.img alpine-programs-smoke-run PROGRAM_PARTS=graphics; else echo "REAL DEMO SMOKE SKIP (nothing lent: scripts/realhw.sh sound+gpu ...)"; fi
# W60-S05: make call-smoke (in make test): a call from Firefox to a peer on
# the host, with a microphone (alpine.sh's part "call"; it needs PulseAudio
# and python3-aiortc on the host).
call-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && \
		bash -c '. tests/smoke/pulse.sh && pulse_ok' && python3 -c 'import aiortc, numpy' 2> /dev/null; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=call; else echo "CALL SMOKE SKIP (make busybox podman x11 git; pulseaudio, pulseaudio-utils, python3-aiortc)"; fi
# W60-S07: make camera-programs-smoke (in make test): a webcam in Alpine's
# v4l2-ctl, v4l2-compliance, ffmpeg and mpv (alpine.sh's part "camera")
camera-programs-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && \
		$(QEMU) -device help 2>&1 | grep -q '"usb-redir"'; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=camera; else echo "CAMERA PROGRAMS SMOKE SKIP (make busybox podman x11 git; a QEMU with usb-redir)"; fi
# W60-S08: make video-call-smoke (in make test): a video call from Firefox
# with the webcam, then the screen and a window shown (alpine.sh's part
# "video"; what call-smoke and camera-programs-smoke need, both)
video-call-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && \
		$(QEMU) -device help 2>&1 | grep -q '"usb-redir"' && \
		bash -c '. tests/smoke/pulse.sh && pulse_ok' && python3 -c 'import aiortc, numpy' 2> /dev/null; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=video; else echo "VIDEO CALL SMOKE SKIP (make busybox podman x11 git; a QEMU with usb-redir, pulseaudio, pulseaudio-utils, python3-aiortc)"; fi
# W60-S09: make webapp-smoke (in make test): burrow-apk webapp makes a
# program of the chat page, started from dmenu (alpine.sh's part "webapp")
webapp-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ]; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=webapp; else echo "WEBAPP SMOKE SKIP (make busybox podman x11 git)"; fi
# W60-S10: make calls-demo-smoke (in make test): the M60 demo, a working
# morning (alpine.sh's part "calls"; what video-call-smoke needs)
calls-demo-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/dev-root/bin/git ] && \
		$(QEMU) -device help 2>&1 | grep -q '"usb-redir"' && \
		bash -c '. tests/smoke/pulse.sh && pulse_ok' && python3 -c 'import aiortc, numpy' 2> /dev/null; then \
		$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=calls; else echo "CALLS DEMO SMOKE SKIP (make busybox podman x11 git; a QEMU with usb-redir, pulseaudio, pulseaudio-utils, python3-aiortc)"; fi
# W56-S08: make print-programs-smoke (in make test): root turns printing on
# and adds the host's printer; gedit, qtpad, Alpine's Writer and zathura
# each print from their own dialog, and the printer's pages are read by
# pixel (alpine.sh's part "print", tests/smoke/print-programs.py).
print-programs-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ] && [ -n "$(ROOT_XSERVER)" ] && [ -x $(BUILD)/cups-host/ippeveprinter ] \
		&& [ -f $(BUILD)/gtk-root/lib/libcups.so.2 ] && [ -x $(BUILD)/qt-root/bin/qtpad ] && [ -x $(BUILD)/dev-root/bin/git ]; then \
		$(MAKE) --no-print-directory print-programs-smoke-run; else echo "PRINT PROGRAMS SMOKE SKIP (make busybox podman x11 git sdl rdp cups gtk qt)"; fi
print-programs-smoke-run: $(BUILD)/emu-data.img $(BUILD)/gtk-data.img $(BUILD)/qt-data.img
	$(MAKE) --no-print-directory alpine-programs-smoke-run PROGRAM_PARTS=print
# W41-S01: make pod-smoke (in make test): podman on go-unix.img, a fresh
# ext2 root and the PODDATA disk on virtio-blk (tests/smoke/keys/pod.keys);
# W41-S05 a second boot runs containers through burrow-oci (pod-run.keys),
# and since W41-S07 a third their networks (pod-net.keys).
POD_DRIVES = -drive file=$(OUT)/pod-root.img,format=raw,if=ide,index=1,media=disk $(call virtio_drive,$(BUILD)/pod-data.img)
pod-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory pod-smoke-run; \
		else echo "POD SMOKE SKIP (make busybox podman)"; fi
pod-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/pod-data.img pod-images
	cp $(ROOT_TEST) $(OUT)/pod-root.img
	# W41-S03: the host's test registry (tests/smoke/pod-smoke.sh), alpine pulled onto the overlay driver
	MEM=1G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/pod-smoke.sh $(BUILD)/go-unix.img $(OUT)/pod-root.img $(BUILD)/pod-data.img 300
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/pod-root.img >/dev/null \
		&& echo "POD DISK PASS (e2fsck after podman's overlay layers, attributes and whiteouts)" \
		|| { echo "POD DISK FAIL: e2fsck rejects $(OUT)/pod-root.img"; exit 1; }
	# W41-S05: podman run through burrow-oci on a fresh root (tests/smoke/keys/pod-run.keys)
	cp $(ROOT_TEST) $(OUT)/pod-run-root.img
	MEM=1G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) POD_KEYS=tests/smoke/keys/pod-run.keys POD_EXPECT=tests/smoke/expect/pod-run.txt \
		tests/smoke/pod-smoke.sh $(BUILD)/go-unix.img $(OUT)/pod-run-root.img $(BUILD)/pod-data.img 400
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/pod-run-root.img >/dev/null \
		&& echo "POD RUN DISK PASS (e2fsck after containers ran)" \
		|| { echo "POD DISK FAIL: e2fsck rejects $(OUT)/pod-run-root.img"; exit 1; }
	# W41-S07: podman's networks (tests/smoke/keys/pod-net.keys; the host fetches a published port, tests/smoke/pod-host.py)
	cp $(ROOT_TEST) $(OUT)/pod-net-root.img
	MEM=1G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) POD_HOST=1 POD_KEYS=tests/smoke/keys/pod-net.keys POD_EXPECT=tests/smoke/expect/pod-net.txt \
		tests/smoke/pod-smoke.sh $(BUILD)/go-unix.img $(OUT)/pod-net-root.img $(BUILD)/pod-data.img 700
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/pod-net-root.img >/dev/null \
		&& echo "POD NET DISK PASS (e2fsck after the networks were removed)" \
		|| { echo "POD DISK FAIL: e2fsck rejects $(OUT)/pod-net-root.img"; exit 1; }
	# W41-S09: rootless podman as burrow (tests/smoke/keys/pod-rootless.keys: a delegated cgroup, pasta, a published port)
	cp $(ROOT_TEST) $(OUT)/pod-rootless-root.img
	MEM=1G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) POD_HOST=1 POD_KEYS=tests/smoke/keys/pod-rootless.keys POD_EXPECT=tests/smoke/expect/pod-rootless.txt \
		tests/smoke/pod-smoke.sh $(BUILD)/go-unix.img $(OUT)/pod-rootless-root.img $(BUILD)/pod-data.img 600
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/pod-rootless-root.img >/dev/null \
		&& echo "POD ROOTLESS DISK PASS (e2fsck after burrow's containers and the reset)" \
		|| { echo "POD DISK FAIL: e2fsck rejects $(OUT)/pod-rootless-root.img"; exit 1; }
# W41-S10: make pod-demo-smoke (in make test), the M41 demo: go-svc.img
# (kargs svc login) on a fresh 512 MiB root with PODDATA; root's
# containers (Python's web server published and fetched by the host, a
# client by name), svc's podweb container, burrow's rootless ones, every
# container's processes recorded under its name (tests/smoke/pod-demo.sh,
# keys/pod-demo.keys, pod-demo-check.py); e2fsck.
POD_DEMO_ROOT_SIZE ?= 512M
POD_DEMO_TIMEOUT ?= 1500
pod-demo-smoke:
	@if [ -x $(BUILD)/pod-root/bin/podman ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory pod-demo-smoke-run; \
	else echo "POD DEMO SMOKE SKIP (make busybox podman)"; fi
pod-demo-smoke-run: $(BUILD)/go-svc.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/pod-data.img $(BUILD)/auditverify pod-images
	rm -f $(OUT)/pod-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/pod-demo-root.img $(POD_DEMO_ROOT_SIZE)
	MEM=2G QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/pod-demo.sh $(BUILD)/go-svc.img $(OUT)/pod-demo-root.img $(BUILD)/pod-data.img $(BUILD)/auditverify $(POD_DEMO_TIMEOUT)
# W41-S10: make pod-bench (not in make test): five container runs on the
# host's podman (runc, rootless) and on go-unix.img, user/lat inside and
# outside, the overlay against ext2, a published port's round trip
# (tests/smoke/pod-bench.sh) vs tests/smoke/pod-budgets.py per ACCEL.
pod-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/pod-data.img $(BUILD)/user/lat pod-images
	rm -f $(OUT)/pod-bench-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/pod-bench-root.img 256M
	MEM=$(GO_MEM) QEMU="$(QEMU)" SMOKE_OUT=$(OUT) tests/smoke/pod-bench.sh $(BUILD) $(BUILD)/go-unix.img $(OUT)/pod-bench-root.img $(BUILD)/pod-data.img $(ACCEL)
# W41-S05: make oci-tests builds the runtime spec's validation programs
# (opencontainers/runtime-tools, pinned; scripts/oci-tests.sh) into
# build/oci-tests; make oci-smoke (in make test) runs them as root on
# go-unix.img against burrow-oci from the OCITESTS disk at /mnt
# (tests/oci/run.sh), and tests/oci/compare.py wants every case to pass
# or be named in tests/oci/skips.txt.
OCI_TESTS_DIR := $(BUILD)/oci-tests
$(OCI_TESTS_DIR)/runtimetest: scripts/oci-tests.sh $(BUILD)/busybox
	scripts/oci-tests.sh $(OCI_TESTS_DIR) $(BUILD)/busybox
oci-tests: $(OCI_TESTS_DIR)/runtimetest
$(BUILD)/oci-tests.img: $(OCI_TESTS_DIR)/runtimetest tests/oci/run.sh $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cp tests/oci/run.sh $(OCI_TESTS_DIR)/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label ocitests -size 220 ../$(OCI_TESTS_DIR)
OCI_DRIVES = $(call virtio_drive,$(OUT)/oci-root.img) $(call virtio_drive,$(BUILD)/oci-tests.img)
oci-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory oci-smoke-run; else echo "OCI SMOKE SKIP (make busybox)"; fi
oci-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/oci-tests.img tests/oci/compare.py tests/oci/skips.txt
	cp $(ROOT_TEST) $(OUT)/oci-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(OCI_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/oci.txt 1500 tests/smoke/keys/oci.keys
	python3 tests/oci/compare.py $(OUT)/smoke-oci.log tests/oci/skips.txt
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/oci-root.img >/dev/null \
		&& echo "OCI DISK PASS (e2fsck after the validation programs' containers)" \
		|| { echo "OCI SMOKE FAIL: e2fsck rejects $(OUT)/oci-root.img"; exit 1; }
# W41-S06: make nft-smoke (in make test): tests/net/nft.sh's namespaces and
# ruleset on the host (unshare -rn, the same static nft and busybox; its
# work directory kept in $(OUT)/nft-host-work), then on Burrow as root
# (go-unix.img, a fresh ext2 root, PODDATA with nft, the NFTTESTS disk of
# tests/net at /mnt); tests/net/compare.py wants Burrow's "nft:" lines as
# the host's.
NFT_TESTS = tests/net/nft.sh tests/net/rules.nft tests/net/bad.nft
$(BUILD)/nft-tests.img: $(NFT_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	mkdir -p $(BUILD)/nft-tests && cp $(NFT_TESTS) $(BUILD)/nft-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label nfttests -size 40 ../$(BUILD)/nft-tests
NFT_DRIVES = $(call virtio_drive,$(OUT)/nft-root.img) $(call virtio_drive,$(BUILD)/pod-data.img) \
	$(call virtio_drive,$(BUILD)/nft-tests.img)
nft-smoke:
	@if [ -x $(BUILD)/pod-root/bin/nft ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory nft-smoke-run; \
		else echo "NFT SMOKE SKIP (make busybox podman)"; fi
nft-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/pod-data.img $(BUILD)/nft-tests.img tests/net/compare.py
	timeout -k 5 120 unshare -rn $(CURDIR)/$(BUILD)/busybox sh tests/net/nft.sh $(CURDIR)/$(BUILD)/busybox \
		$(CURDIR)/$(BUILD)/pod-root/bin/nft $(CURDIR)/tests/net $(CURDIR)/$(OUT)/nft-host-work > $(OUT)/nft-host.out 2>/dev/null </dev/null
	cp $(ROOT_TEST) $(OUT)/nft-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NFT_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/nft.txt 300 tests/smoke/keys/nft.keys
	python3 tests/net/compare.py $(OUT)/nft-host.out $(OUT)/smoke-nft.log
EMU_DATA_SIZE ?= 896M # W61-S04: Mesa for graphics cards (87 MiB); W40-S05: Mesa (libGL with LLVM, 74 MiB), the games; W40-S07: ScummVM's two games (95 MiB); W40-S08: AROS (87 MiB)
# W40-S10: padtest on EMUDATA too, a pad through uinput on any root
$(BUILD)/emu-root/bin/padtest: $(BUILD)/user/padtest
	cp $< $@
$(BUILD)/emu-data.img: $(wildcard $(BUILD)/emu-root/share/man/mandoc.db) $(BUILD)/emu-root/bin/sdltest $(wildcard $(BUILD)/emu-root/bin/*) $(wildcard $(BUILD)/emu-root/share/dos/*) $(wildcard $(BUILD)/emu-root/share/games/*) $(wildcard $(BUILD)/emu-root/share/amiga/*) $(wildcard $(BUILD)/emu-root/share/pc/*) user/emu/emu.env user/emu/remote-desktop user/emu/services.sh user/cups/printing $(wildcard $(BUILD)/emu-root/lib/cups/filter/*) scripts/mkext2.py $(BUILD)/emu-root/bin/padtest \
	$(if $(wildcard $(BUILD)/emu-root/bin/dosbox),$(patsubst tests/emu/dos/%.asm,$(BUILD)/emu-root/share/dos/%.com,$(wildcard tests/emu/dos/*.asm)))
	cp user/emu/emu.env $(BUILD)/emu-root/emu.env
	install -m 755 user/emu/remote-desktop user/cups/printing $(BUILD)/emu-root/bin/
	install -D -m 644 user/emu/services.sh $(BUILD)/emu-root/share/burrow/services.sh
	python3 scripts/mkext2.py $(BUILD)/emu-root EMUDATA $@ $(EMU_DATA_SIZE)
SDL_WAV = $(OUT)/sdl-smoke.wav
SDL_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on 	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV) 	-audiodev wav,id=snd0,path=$(SDL_WAV) -device AC97,audiodev=snd0
sdl-smoke:
	@if [ -x $(BUILD)/emu-root/bin/sdltest ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then 		$(MAKE) --no-print-directory sdl-smoke-run; else echo "SDL SMOKE SKIP (make x11 xorg sdl busybox)"; fi
# W40-S02: its second boot, the console at fb-smoke's odd mode (VIDEO_ODD)
SDL_DRIVES_ODD = -drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV) 	-audiodev none,id=snd0 -device AC97,audiodev=snd0
sdl-smoke-run: $(BUILD)/go-dev.img $(BUILD)/go-dev-odd.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	rm -f $(SDL_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(SDL_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/sdl.txt 300 tests/smoke/keys/sdl.keys
	python3 tests/smoke/checkwav.py $(SDL_WAV) sounds 2
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(SDL_DRIVES_ODD)" tests/smoke/smoke.sh $(BUILD)/go-dev-odd.img tests/smoke/expect/sdl-odd.txt 300 tests/smoke/keys/sdl-odd.keys
# W40-S05: `make mesa` (scripts/mesa.sh, mesa-build.sh; after make sdl):
# LLVM 22's X86 back end for musl, Mesa 26.2 with llvmpipe and softpipe
# behind GLX over Xlib, GLU, glxinfo and glxgears into build/emu-root.
# `make mesa-smoke` (in make test): glxinfo, glxgears and sdltest through
# SDL's OpenGL renderer in dwm on go-dev.img.
mesa: | $(BUILD)
	scripts/mesa.sh $(BUILD)/emu-root
MESA_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on 	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on 	-audiodev none,id=snd0 -device AC97,audiodev=snd0
# W40-S05: make mesa-bench: glxgears on the host's Xvfb and on go-dev.img
# vs tests/smoke/mesa-budgets.py (not in make test)
mesa-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(MESA_DRIVES)" tests/smoke/mesa-bench.sh $(BUILD) $(BUILD)/go-dev.img $(ACCEL)
mesa-smoke:
	@if [ -x $(BUILD)/emu-root/bin/glxgears ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then 		$(MAKE) --no-print-directory mesa-smoke-run; else echo "MESA SMOKE SKIP (make x11 xorg sdl mesa busybox)"; fi
mesa-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(MESA_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/mesa.txt 300 tests/smoke/keys/mesa.keys
# W40-S04: `make sdl-games` (scripts/sdl-games.sh; after make sdl, which
# empties the tree, and make doom for Freedoom): Chocolate Doom and
# OpenTyrian with Tyrian's freeware data into build/emu-root. `make
# sdl-games-smoke` (in make test): both in dwm by keys, Chocolate Doom on
# the console by a uinput gamepad, its music recorded.
sdl-games: | $(BUILD)
	scripts/sdl-games.sh $(BUILD)/emu-root $(BUILD)/doom-root/freedoom1.wad
GAMES_WAV = $(OUT)/sdl-games.wav
# W40-S10: the clock fixed (FIXED_RTC): in December OpenTyrian asks whether
# to activate Christmas before its title, and the keys wait for the title
GAMES_DRIVES = $(FIXED_RTC) -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on 	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV) 	-audiodev wav,id=snd0,path=$(GAMES_WAV) -device AC97,audiodev=snd0
sdl-games-smoke:
	@if [ -x $(BUILD)/emu-root/bin/chocolate-doom ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then 		$(MAKE) --no-print-directory sdl-games-smoke-run; else echo "SDL GAMES SMOKE SKIP (make x11 xorg sdl sdl-games busybox)"; fi
sdl-games-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	rm -f $(GAMES_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GAMES_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/sdl-games.txt 400 tests/smoke/keys/sdl-games.keys
	python3 tests/smoke/checkwav.py $(GAMES_WAV) sounds 3
# W40-S06: `make dosbox` (scripts/dosbox.sh; after make sdl, which empties
# the tree, and make mesa for libGL): DOSBox Staging 0.83 with its libraries,
# FreeDOS's TREE and MEM, and tests/emu/dos's programs assembled into
# build/emu-root/share/dos. `make dosbox-smoke` (in make test): DOSBox in dwm
# (the game port by a uinput pad, mode 13h bars, a Sound Blaster tone
# recorded, FreeDOS's tools, the dynamic core, OpenGL on Mesa), then on the
# console through burrowfb.
DOS_PROGS = $(patsubst tests/emu/dos/%.asm,$(BUILD)/emu-root/share/dos/%.com,$(wildcard tests/emu/dos/*.asm))
$(BUILD)/emu-root/share/dos/%.com: tests/emu/dos/%.asm
	@mkdir -p $(@D)
	nasm -f bin -o $@ $<
dosbox: | $(BUILD)
	scripts/dosbox.sh $(BUILD)/emu-root
	$(MAKE) --no-print-directory $(DOS_PROGS)
DOSBOX_WAV = $(OUT)/dosbox.wav
DOSBOX_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-audiodev wav,id=snd0,path=$(DOSBOX_WAV) -device AC97,audiodev=snd0
dosbox-smoke:
	@if [ -x $(BUILD)/emu-root/bin/dosbox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory dosbox-smoke-run; else echo "DOSBOX SMOKE SKIP (make x11 xorg sdl mesa dosbox busybox)"; fi
dosbox-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	rm -f $(DOSBOX_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOSBOX_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/dosbox.txt 400 tests/smoke/keys/dosbox.keys
	python3 tests/smoke/checkwav.py $(DOSBOX_WAV) tone
# W49-S01: `make rdp` (scripts/rdp.sh + rdp-build.sh; after make sdl, which
# empties the tree): FreeRDP 3 with OpenSSL 3, xfreerdp and sdl-freerdp, and
# FreeRDP's shadow and sample servers for the host's test runs, into
# build/emu-root (the EMUDATA disk). `make rdp-census`: xfreerdp on the
# host's Xvfb logging in to those servers under strace, against
# tests/regression/census-rdp.txt (kernel/proc TestCensusRdp).
rdp: | $(BUILD)
	scripts/rdp.sh $(BUILD)/emu-root
rdp-census:
	tests/regression/census-rdp.sh $(BUILD)
# `make rdp-smoke` (in make test): tests/smoke/rdp-smoke.sh: burrow on
# go-unix.img (a fresh ext2 root; the X disk; EMUDATA; the RDPTESTS disk of
# tests/rdp at /mnt; the tablet) on QEMU's user network: both clients name
# their version (S01); xfreerdp in dwm against two FreeRDP shadow servers
# on the host behind tests/smoke/rdp-host.py's proxy: an unknown and a
# changed certificate and a wrong password refused, an NLA session waited
# for by pixel, clicked and typed into, which the host's xhello reads (S02;
# expect/rdp.txt, rdp.screen); against rdptestd on the host over TLS, the
# clipboard both ways (xclipt), a shared drive's file each way, the host's
# tone recorded from the AC'97 for checkwav.py, dwm's tiles resizing the
# host's desktop (S03); sdl-freerdp full screen on the console through
# burrowfb, burrow in video and input (mkroot --player), then a second boot
# of go-dev-odd.img at fb-smoke's odd mode doing the same as root, each
# clicked and typed into for xhello (S04; expect/rdp-odd.txt, rdp-odd.screen);
# e2fsck.
$(BUILD)/rdp-tests.img: $(wildcard tests/rdp/*) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label rdptests -size 40 ../tests/rdp
RDP_MEM ?= 2G
RDP_DRIVES = $(call virtio_drive,$(OUT)/rdp-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/emu-data.img) $(call virtio_drive,$(BUILD)/rdp-tests.img) $(TABLET_DEV) \
	-audiodev wav,id=snd0,path=$(RDP_WAV) -device AC97,audiodev=snd0
RDP_WAV = $(OUT)/rdp-smoke.wav
RDP_DRIVES_ODD = -drive file=$(BUILD)/rdp-tests.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV)
rdp-smoke:
	@if [ -x $(BUILD)/emu-root/bin/xfreerdp ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory rdp-smoke-run; else echo "RDP SMOKE SKIP (make busybox x11 xorg sdl rdp)"; fi
rdp-smoke-run: $(BUILD)/go-unix.img $(BUILD)/go-dev-odd.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/emu-data.img $(BUILD)/rdp-tests.img tests/smoke/rdp-host.py
	rm -f $(OUT)/rdp-root.img $(RDP_WAV) && $(MKROOT) --player $(BUILD)/busybox initrd/etc $(OUT)/rdp-root.img 256M
	MEM=$(RDP_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RDP_DRIVES)" QEMU_EXTRA_ODD="$(RDP_DRIVES_ODD)" \
		tests/smoke/rdp-smoke.sh $(BUILD) $(BUILD)/go-unix.img 600 $(BUILD)/go-dev-odd.img
	python3 tests/smoke/checkwav.py $(RDP_WAV) tone
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/rdp-root.img >/dev/null \
		&& echo "RDP DISK PASS (e2fsck after the session on the root)" \
		|| { echo "RDP SMOKE FAIL: e2fsck rejects $(OUT)/rdp-root.img"; exit 1; }
# W49-S05: `make rdp-demo-smoke` (in make test), M49's demo: burrow on
# go-unix.img (a fresh ext2 root made with --player; the X disk, EMUDATA,
# RDPTESTS, the tablet, the AC'97 recorded) runs xfreerdp's RemoteApp
# against the host's rdptestd in dwm (tests/rdp/demo.sh): the app tiled,
# its button clicked, a word typed into its dialog, the clipboard both
# ways, a drive's file each way, the tone; then sdl-freerdp full screen on
# the console (demo-console.sh), ended by typing logoff;
# tests/smoke/rdp-demo-smoke.sh checks rdptestd's log, then checkwav.py and
# e2fsck.
RDP_DEMO_WAV = $(OUT)/rdp-demo.wav
RDP_DEMO_DRIVES = $(call virtio_drive,$(OUT)/rdp-demo-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/emu-data.img) $(call virtio_drive,$(BUILD)/rdp-tests.img) $(TABLET_DEV) \
	-audiodev wav,id=snd0,path=$(RDP_DEMO_WAV) -device AC97,audiodev=snd0
rdp-demo-smoke:
	@if [ -x $(BUILD)/emu-root/bin/xfreerdp ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ]; then \
		$(MAKE) --no-print-directory rdp-demo-smoke-run; else echo "RDP DEMO SKIP (make busybox x11 xorg sdl rdp)"; fi
rdp-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(BUILD)/x11-data.img $(BUILD)/emu-data.img $(BUILD)/rdp-tests.img
	rm -f $(OUT)/rdp-demo-root.img $(RDP_DEMO_WAV) && $(MKROOT) --player $(BUILD)/busybox initrd/etc $(OUT)/rdp-demo-root.img 256M
	MEM=$(RDP_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RDP_DEMO_DRIVES)" tests/smoke/rdp-demo-smoke.sh $(BUILD) $(BUILD)/go-unix.img 600
	python3 tests/smoke/checkwav.py $(RDP_DEMO_WAV) tone
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/rdp-demo-root.img >/dev/null \
		&& echo "RDP DEMO DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "RDP DEMO FAIL: e2fsck rejects $(OUT)/rdp-demo-root.img"; exit 1; }
# W49-S04: `make rdp-bench` (not in make test): rdptestd in bench mode
# (frames acknowledged a second, a key's arrival to its frame's
# acknowledgement) with the same xfreerdp on the host's Xvfb and in dwm on
# go-dev.img; tests/smoke/rdp-bench.sh, rdp-budgets.py, budgets per ACCEL.
RDP_BENCH_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on
rdp-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(RDP_BENCH_DRIVES)" tests/smoke/rdp-bench.sh $(BUILD) $(BUILD)/go-dev.img $(ACCEL)
# W40-S07: `make scummvm` (scripts/scummvm.sh; after make sdl, which empties
# the tree): ScummVM with the sky and queen engines and libvorbis, Beneath a
# Steel Sky's CD and Flight of the Amazon Queen's floppy freeware releases
# into build/emu-root. `make scummvm-smoke` (in make test): the launcher in
# dwm, each game started from it, its intro skipped, its first room by
# pixels and a click walking the hero, BASS's speech recorded; once on the
# console through burrowfb.
scummvm: | $(BUILD)
	scripts/scummvm.sh $(BUILD)/emu-root
SCUMMVM_WAV = $(OUT)/scummvm.wav
SCUMMVM_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV) \
	-audiodev wav,id=snd0,path=$(SCUMMVM_WAV) -device AC97,audiodev=snd0
scummvm-smoke:
	@if [ -x $(BUILD)/emu-root/bin/scummvm ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory scummvm-smoke-run; else echo "SCUMMVM SMOKE SKIP (make x11 xorg sdl scummvm busybox)"; fi
scummvm-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	rm -f $(SCUMMVM_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(SCUMMVM_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/scummvm.txt 500 tests/smoke/keys/scummvm.keys
	python3 tests/smoke/checkwav.py $(SCUMMVM_WAV) sounds 2
# W40-S08: `make amiberry` (scripts/amiberry.sh; after make sdl, which empties
# the tree): Amiberry 7.1.1 with FLAC and mpg123, and AROS's m68k Live CD
# system with its ROMs into build/emu-root. `make amiberry-smoke` (in make
# test): an A1200 booting AROS to its Workbench in dwm, interpreted and on
# the JIT, a Shell opened from Wanderer's menu, Paula recorded; once on the
# console through burrowfb. No tablet: the Amiga's mouse is relative, and
# QEMU's mouse_move would go to a tablet.
amiberry: | $(BUILD)
	scripts/amiberry.sh $(BUILD)/emu-root
AMIBERRY_WAV = $(OUT)/amiberry.wav
AMIBERRY_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-audiodev wav,id=snd0,path=$(AMIBERRY_WAV) -device AC97,audiodev=snd0
amiberry-smoke:
	@if [ -x $(BUILD)/emu-root/bin/amiberry ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory amiberry-smoke-run; else echo "AMIBERRY SMOKE SKIP (make x11 xorg sdl amiberry busybox)"; fi
amiberry-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	rm -f $(AMIBERRY_WAV)
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(AMIBERRY_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/amiberry.txt 900 tests/smoke/keys/amiberry.keys
	python3 tests/smoke/checkwav.py $(AMIBERRY_WAV) sounds 1
# W40-S09: `make 86box` (scripts/86box.sh; after make sdl dosbox, which empty
# the tree and assemble tests/emu/dos): 86Box 6.0 with its SDL front end,
# FAudio and libsndfile, the Xi 8088's free BIOS and a FreeDOS boot floppy
# into build/emu-root/share/pc. The VGA card's BIOS is IBM's, not free: it
# is never shipped. USER_ROMS names a folder of the user's own ROMs: pc/ in
# 86Box's layout (pc/video/vga/ibm_vga.bin, from 86Box's ROM set) and amiga/
# for Kickstarts (kick13.rom, kick205.rom, kick31.rom, kick35.rom: Amiberry's
# a500-kick13 .. a4000t-kick35 machines); build/user-roms.img, the ext2
# USERROMS disk the kernel mounts at /opt/roms, is made from it for the
# smokes (and S10's images) and never leaves the machine; `make user-roms`
# makes the folder with user/emu/roms/README.txt, and `make pc-roms`
# (scripts/pc-roms.sh, run only by the user) unpacks 86Box's whole ROM set
# into its pc/ for the ibmxt, pc1640, ibmat, 386dx, 486 and pentium
# machines; disks/ holds the user's own disk images (tinyos-hdd.img for the
# tinyos machine). `make 86box-smoke`
# (in make test; skips without ibm_vga.bin): an Xi 8088 with a VGA and a
# Sound Blaster 2.0 boots FreeDOS from the floppy in dwm, bars.com's mode
# 13h, sb2tone.com recorded, TREE and MEM, 86Box's menu quits it; once on
# the console through burrowfb.
86box: | $(BUILD)
	$(MAKE) --no-print-directory $(DOS_PROGS)
	scripts/86box.sh $(BUILD)/emu-root
USER_ROMS ?= $(HOME)/.cache/burrow-emu/roms
USER_ROMS_SIZE ?= 1G # 86Box's whole ROM set is 116 MiB; room for the user's own games (adf/, whd/) and a hard-disk image (hdf/: ClassicWB is 500 MiB)
user-roms:
	mkdir -p $(USER_ROMS)/pc/video/vga $(USER_ROMS)/amiga
	cp user/emu/roms/README.txt $(USER_ROMS)/README.txt
	@echo "user-roms: put ROMs you own in $(USER_ROMS) (README.txt says where)"
pc-roms: user-roms
	scripts/pc-roms.sh $(USER_ROMS)
# made again when anything in the folder is newer (a game added below whd/ or adf/: W40-S10)
$(BUILD)/user-roms.img: $(if $(shell find $(USER_ROMS) -newer $(BUILD)/user-roms.img -print -quit 2>/dev/null),FORCE) user/emu/roms/README.txt scripts/mkext2.py
	$(MAKE) --no-print-directory user-roms
	python3 scripts/mkext2.py $(USER_ROMS) USERROMS $@ $(USER_ROMS_SIZE) || { rm -f $@; exit 1; }
PC86_WAV = $(OUT)/86box.wav
PC86_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/user-roms.img,format=raw,if=ide,index=3,media=disk,snapshot=on \
	-audiodev wav,id=snd0,path=$(PC86_WAV) -device AC97,audiodev=snd0
86box-smoke:
	@if [ -x $(BUILD)/emu-root/bin/86Box ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(USER_ROMS)/pc/video/vga/ibm_vga.bin ]; then \
		$(MAKE) --no-print-directory 86box-smoke-run; else echo "86BOX SMOKE SKIP (make x11 xorg sdl dosbox 86box busybox; ibm_vga.bin in $(USER_ROMS)/pc/video/vga)"; fi
86box-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img $(BUILD)/user-roms.img
	rm -f $(PC86_WAV)
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(PC86_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/86box.txt 600 tests/smoke/keys/86box.keys
	python3 tests/smoke/checkwav.py $(PC86_WAV) tone
# W40-S10: make emu-demo-smoke (in make test), the M40 demo: burrow on
# go-unix.img (a fresh ext2 root; the X and EMUDATA disks; an AC'97 recorded)
# is put in video and input by root, then plays from one dwm session:
# Chocolate Doom's E1M1 with its music, DOSBox Staging with a uinput pad in
# its game port, bars.com and sbtone.com, Beneath a Steel Sky's first room,
# AROS's Workbench on Amiberry's JIT, glxgears; then Chocolate Doom by a pad
# and DOSBox Staging on the console (tests/smoke/keys/emu-demo.keys,
# expect/emu-demo.txt, emu-demo.screen); checkwav.py hears the tones and the
# other sounds; e2fsck. With the user's ROMs (86box-smoke's test), a second
# boot of the same root plays 86Box's Xi 8088 in dwm (emu-demo-pc.keys).
EMU_DEMO_WAV = $(OUT)/emu-demo.wav
EMU_DEMO_PC_WAV = $(OUT)/emu-demo-pc.wav
EMU_DEMO_DRIVES = -drive file=$(OUT)/emu-demo-root.img,format=raw,if=ide,index=1,media=disk \
	-drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=3,media=disk,snapshot=on
emu-demo-smoke:
	@if [ -x $(BUILD)/emu-root/bin/chocolate-doom ] && [ -x $(BUILD)/emu-root/bin/dosbox ] && [ -x $(BUILD)/emu-root/bin/scummvm ] && \
		[ -x $(BUILD)/emu-root/bin/amiberry ] && [ -x $(BUILD)/emu-root/bin/glxgears ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory emu-demo-smoke-run; else echo "EMU DEMO SMOKE SKIP (make x11 xorg sdl sdl-games mesa dosbox scummvm amiberry busybox)"; fi
emu-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	cp $(ROOT_TEST) $(OUT)/emu-demo-root.img
	rm -f $(EMU_DEMO_WAV) $(EMU_DEMO_PC_WAV)
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(EMU_DEMO_DRIVES) -audiodev wav,id=snd0,path=$(EMU_DEMO_WAV) -device AC97,audiodev=snd0" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/emu-demo.txt 900 tests/smoke/keys/emu-demo.keys
	python3 tests/smoke/checkwav.py $(EMU_DEMO_WAV) tone-among
	python3 tests/smoke/checkwav.py $(EMU_DEMO_WAV) sounds 3
	@if [ -x $(BUILD)/emu-root/bin/86Box ] && [ -f $(USER_ROMS)/pc/video/vga/ibm_vga.bin ]; then \
		$(MAKE) --no-print-directory emu-demo-smoke-pc; else echo "EMU DEMO 86BOX SKIP (make 86box, or the user's ROMs: user/emu/roms/README.txt)"; fi
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/emu-demo-root.img >/dev/null \
		&& echo "EMU DEMO DISK PASS (e2fsck after the demo)" \
		|| { echo "EMU DEMO DISK FAIL: e2fsck rejects $(OUT)/emu-demo-root.img"; exit 1; }
emu-demo-smoke-pc: $(BUILD)/user-roms.img
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(EMU_DEMO_DRIVES) -drive file=$(BUILD)/user-roms.img,format=raw,if=virtio,snapshot=on -audiodev wav,id=snd0,path=$(EMU_DEMO_PC_WAV) -device AC97,audiodev=snd0" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/emu-demo-pc.txt 400 tests/smoke/keys/emu-demo-pc.keys
	@# 86Box's Sound Blaster on one CPU comes out in pieces; 86box-smoke holds it to the tones
	python3 tests/smoke/checkwav.py $(EMU_DEMO_PC_WAV) sounds 1
# W40-S10: make emu-bench (not in make test): Chocolate Doom's timedemo,
# glxgears and DOSBox Staging's spin.com on the host's Xvfb and in dwm on
# go-dev.img (tests/smoke/emu-bench.sh), against tests/smoke/emu-budgets.py
# per ACCEL.
EMU_BENCH_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/emu-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-audiodev none,id=snd0 -device AC97,audiodev=snd0
emu-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(EMU_BENCH_DRIVES)" tests/smoke/emu-bench.sh $(BUILD) $(BUILD)/go-dev.img $(ACCEL)
# W32-S02: `make gtk` (scripts/gtk.sh, pinned in ~/.cache/burrow-gtk; needs
# make gcc x11): glib, pango, cairo, gdk-pixbuf, atk and GTK 3.24 with its
# demos for musl, shared under /opt/gtk, into build/gtk-root; the ext2
# GTKDATA disk (build/gtk-data.img) at /opt/gtk. `make gtk-census`: the
# widget factory and the demo on the host's Xvfb under strace (kernel/proc's
# TestCensusGtk checks each call is served).
gtk: | $(BUILD)
	scripts/gtk.sh $(BUILD)/gtk-root
gtk-census:
	tests/regression/census-gtk.sh $(BUILD)
GTK_DATA_SIZE ?= 256M # W32-S04: gedit, ICU (31 MB of data) and Adwaita
$(BUILD)/gtk-data.img: $(wildcard $(BUILD)/gtk-root/share/man/mandoc.db) $(BUILD)/gtk-root/bin/gtk3-widget-factory $(wildcard $(BUILD)/gtk-root/bin/geany $(BUILD)/gtk-root/lib/libSM.so.6 $(BUILD)/gtk-root/bin/dunst) user/gtk/gtk.env user/gtk/fonts.conf scripts/mkext2.py
	cp user/gtk/gtk.env $(BUILD)/gtk-root/gtk.env
	cp user/gtk/fonts.conf $(BUILD)/gtk-root/etc/fonts/fonts.conf
	python3 scripts/mkext2.py $(BUILD)/gtk-root GTKDATA $@ $(GTK_DATA_SIZE)
# W32-S03: make gtk-smoke (in make test): go-dev.img with the X disk, the
# GTK disk and QEMU's tablet; Xorg and dwm with GTK's widget factory (typed
# text, a switch and a tab clicked with the tablet, each waited for on the
# screen) and gtk3-demo's Builder demo in a second window
# (tests/smoke/keys/gtk.keys, expect/gtk.txt, gtk.screen).
GTK_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/gtk-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on $(TABLET_DEV)
gtk-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gtk3-widget-factory ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory gtk-smoke-run; else echo "GTK SMOKE SKIP (make x11 xorg gtk busybox)"; fi
gtk-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/gtk-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GTK_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/gtk.txt 300 tests/smoke/keys/gtk.keys
# W32-S05: make qt-x11-smoke (in make test): Qt's xcb platform on go-unix.img,
# a fresh ext2 root with the X and Qt disks: burrow's startx runs dwm with
# qtdemo and qtpad as X windows (QT_QPA_PLATFORM=xcb), a line typed into each
# (tests/smoke/keys/qt-x11.keys, expect/qt-x11.txt, qt-x11.screen); e2fsck.
QT_X11_DRIVES = -drive file=$(OUT)/qt-x11-root.img,format=raw,if=ide,index=1,media=disk \
	-drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/qt-data.img,format=raw,if=ide,index=3,media=disk,snapshot=on
qt-x11-smoke:
	@if [ -f $(BUILD)/qt-root/bin/qtpad ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory qt-x11-smoke-run; else echo "QT X11 SMOKE SKIP (make x11 xorg qt busybox)"; fi
qt-x11-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/qt-data.img
	cp $(ROOT_TEST) $(OUT)/qt-x11-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(QT_X11_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/qt-x11.txt 300 tests/smoke/keys/qt-x11.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/qt-x11-root.img >/dev/null \
		&& echo "QT X11 DISK PASS (e2fsck after qtpad saved over xcb)" \
		|| { echo "QT X11 DISK FAIL: e2fsck rejects $(OUT)/qt-x11-root.img"; exit 1; }
# W32-S04: make gtk-editor-smoke (in make test): gedit on go-unix.img, two
# boots on a fresh ext2 root with the X and GTK disks: burrow logs in, a line
# typed into gedit is saved to ~/notes.txt (gtk-editor-1.keys); after the
# reboot the file has both lines and gedit opens it again (gtk-editor-2.keys);
# pixels in gtk-editor-1.screen and -2.screen; e2fsck and debugfs read the
# file on the host.
EDITOR_DRIVES = -drive file=$(OUT)/editor-root.img,format=raw,if=ide,index=1,media=disk \
	-drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/gtk-data.img,format=raw,if=ide,index=3,media=disk,snapshot=on $(TABLET_DEV)
gtk-editor-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gedit ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory gtk-editor-smoke-run; else echo "GTK EDITOR SMOKE SKIP (make x11 xorg gtk busybox)"; fi
gtk-editor-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img
	cp $(ROOT_TEST) $(OUT)/editor-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(EDITOR_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gtk-editor-1.txt 300 tests/smoke/keys/gtk-editor-1.keys
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(EDITOR_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gtk-editor-2.txt 300 tests/smoke/keys/gtk-editor-2.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/editor-root.img >/dev/null \
		&& echo "EDITOR DISK PASS (e2fsck after two boots with gedit)" \
		|| { echo "EDITOR DISK FAIL: e2fsck rejects $(OUT)/editor-root.img"; exit 1; }
	@PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /home/burrow/notes.txt" $(OUT)/editor-root.img 2>/dev/null \
		| grep -q '^typed in gedit on burrow$$' \
		&& echo "EDITOR FILE PASS (gedit's line is in /home/burrow/notes.txt)" \
		|| { echo "EDITOR FILE FAIL: no gedit line in /home/burrow/notes.txt"; exit 1; }
# W56-S01: make fonts-smoke (in make test): one text of many scripts and
# emoji (tests/fonts/scripts.txt, put on the root by debugfs) in st, gedit
# and qtpad on go-unix.img with the X, GTK and Qt disks, checked by pixel
# (tests/smoke/expect/fonts.screen), the login's UTF-8 locale and musl's
# messages in Portuguese (tests/smoke/keys/fonts.keys); e2fsck.
FONTS_DRIVES = $(call virtio_drive,$(OUT)/fonts-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/qt-data.img)
fonts-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gedit ] && [ -f $(BUILD)/qt-root/bin/qtpad ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory fonts-smoke-run; else echo "FONTS SMOKE SKIP (make x11 xorg gtk qt busybox)"; fi
fonts-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/qt-data.img tests/fonts/scripts.txt
	cp $(ROOT_TEST) $(OUT)/fonts-root.img
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -w -R "write tests/fonts/scripts.txt home/burrow/scripts.txt" $(OUT)/fonts-root.img 2>/dev/null
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(FONTS_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/fonts.txt 400 tests/smoke/keys/fonts.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/fonts-root.img >/dev/null \
		&& echo "FONTS DISK PASS (e2fsck)" || { echo "FONTS DISK FAIL: e2fsck rejects $(OUT)/fonts-root.img"; exit 1; }
# W56-S02: make keymap-smoke (in make test): é ß ñ £ € typed on the console
# (the German layout of /etc/vconsole.conf, then Spanish through loadkmap),
# in st and in gedit, compared as the bytes each saved
# (tests/smoke/keys/keymap.keys, tests/keys); e2fsck.
KEYMAP_DRIVES = $(call virtio_drive,$(OUT)/keymap-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/gtk-data.img)
keymap-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gedit ] && [ -f $(BUILD)/x11-root/bin/setxkbmap ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory keymap-smoke-run; else echo "KEYMAP SMOKE SKIP (make x11 xorg gtk busybox)"; fi
keymap-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(wildcard tests/keys/*)
	cp $(ROOT_TEST) $(OUT)/keymap-root.img
	printf 'write tests/keys/typed.sh home/burrow/con\nwrite tests/keys/after.sh home/burrow/after\nwrite tests/keys/xinitrc home/burrow/.xinitrc\nwrite tests/keys/vconsole.conf etc/vconsole.conf\n' \
		| PATH="$$PATH:/usr/sbin:/sbin" debugfs -w $(OUT)/keymap-root.img >/dev/null 2>&1
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(KEYMAP_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/keymap.txt 400 tests/smoke/keys/keymap.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/keymap-root.img >/dev/null \
		&& echo "KEYMAP DISK PASS (e2fsck)" || { echo "KEYMAP DISK FAIL: e2fsck rejects $(OUT)/keymap-root.img"; exit 1; }
# W34-S05: make geany-smoke (in make test): Geany on go-unix.img with a fresh
# ext2 root, the X, GTK and GCCDATA disks and GEANYTESTS (tests/geany at
# /mnt): F9 builds hello.c with Burrow's gcc, Shift+F9 runs its Makefile, the
# line it prints in Geany's Compiler tab (tests/smoke/keys/geany.keys; pixels
# in tests/smoke/expect/geany.screen); e2fsck after.
GEANY_TESTS := tests/geany/hello.c tests/geany/Makefile
$(BUILD)/geany-tests.img: $(GEANY_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/geany-tests && mkdir -p $(BUILD)/geany-tests && cp $(GEANY_TESTS) $(BUILD)/geany-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label geanytests -size 40 ../$(BUILD)/geany-tests
GEANY_DRIVES = $(call virtio_drive,$(OUT)/geany-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(call virtio_drive,$(BUILD)/gcc-data.img) \
	$(call virtio_drive,$(BUILD)/geany-tests.img)
geany-smoke:
	@if [ -x $(BUILD)/gtk-root/bin/geany ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/gcc-data.img ]; then \
		$(MAKE) --no-print-directory geany-smoke-run; else echo "GEANY SMOKE SKIP (make x11 xorg gcc gtk busybox)"; fi
geany-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/gcc-data.img $(BUILD)/geany-tests.img
	cp $(ROOT_TEST) $(OUT)/geany-root.img
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GEANY_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/geany.txt 400 tests/smoke/keys/geany.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/geany-root.img >/dev/null \
		&& echo "GEANY DISK PASS (e2fsck after Geany built hello)" \
		|| { echo "GEANY SMOKE FAIL: e2fsck rejects $(OUT)/geany-root.img"; exit 1; }
# W33-S01: make cache-bench (not in make test): cold and warm runs of
# gtkbench, node -e 0 and a 33 MB read on go-dev.img with the X, GTK and
# NODEDATA disks, the page cache emptied through /proc/sys/vm/drop_caches
# before each cold run (tests/smoke/keys/cache-bench.keys), against
# tests/smoke/cache-budgets.py's budgets per ACCEL.
CACHE_BENCH_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=1,media=disk,snapshot=on \
	-drive file=$(BUILD)/gtk-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/node-data.img,format=raw,if=ide,index=3,media=disk,snapshot=on
CACHE_BENCH_MEM ?= 1G
cache-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/node-data.img
	MEM=$(CACHE_BENCH_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(CACHE_BENCH_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/cache-bench.txt 900 tests/smoke/keys/cache-bench.keys
	python3 tests/smoke/cache-budgets.py $(OUT)/smoke-cache-bench.log
# W32-S06: make gtk-bench (not in make test): user/gtk/gtkbench's first
# frame and redraw and gedit's start-up to its window, on go-dev.img with the
# X and GTK disks (tests/smoke/keys/gtk-bench.keys) and on the host's Xvfb
# with the same build (tests/smoke/gtk-bench-host.sh), against
# tests/smoke/gtk-budgets.py's budgets per ACCEL.
gtk-bench: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/gtk-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GTK_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/gtk-bench.txt 600 tests/smoke/keys/gtk-bench.keys
	tests/smoke/gtk-bench-host.sh $(BUILD) > $(OUT)/gtk-bench-host.log
	python3 tests/smoke/gtk-budgets.py $(OUT)/smoke-gtk-bench.log $(OUT)/gtk-bench-host.log
# W32-S06: make gtk-demo-smoke (in make test), the M32 demo: burrow on
# go-unix.img (a fresh ext2 root, the X and GTK disks on IDE, the Qt and
# NETDATA disks on virtio-blk, the tablet) runs startx: dwm tiles GTK's widget
# factory, st, qtpad over xcb, NetSurf and gedit; in monocle gedit and qtpad
# save typed lines, st runs one, the tablet turns on a switch; NetSurf's page
# and Doom from dmenu on tag 2 (tests/smoke/keys/gtk-demo.keys,
# expect/gtk-demo.txt, gtk-demo.screen); e2fsck, and debugfs reads both files.
GTK_DEMO_MEM ?= 2G
GTK_DEMO_DRIVES = -drive file=$(OUT)/gtk-demo-root.img,format=raw,if=ide,index=1,media=disk \
	-drive file=$(BUILD)/x11-data.img,format=raw,if=ide,index=2,media=disk,snapshot=on \
	-drive file=$(BUILD)/gtk-data.img,format=raw,if=ide,index=3,media=disk,snapshot=on \
	$(call virtio_drive,$(BUILD)/qt-data.img) $(call virtio_drive,$(BUILD)/net-data.img) $(TABLET_DEV)
gtk-demo-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gedit ] && [ -f $(BUILD)/qt-root/bin/qtpad ] && [ -f $(BUILD)/net-root/bin/netsurf ] && \
		[ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/x11-root/bin/doom ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory gtk-demo-smoke-run; else echo "GTK DEMO SMOKE SKIP (make x11 xorg doom gtk qt net-ports browser busybox)"; fi
gtk-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/qt-data.img $(BUILD)/net-data.img
	cp $(ROOT_TEST) $(OUT)/gtk-demo-root.img
	MEM=$(GTK_DEMO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GTK_DEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gtk-demo.txt 600 tests/smoke/keys/gtk-demo.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gtk-demo-root.img >/dev/null \
		&& echo "GTK DEMO DISK PASS (e2fsck after gedit and qtpad saved)" \
		|| { echo "GTK DEMO DISK FAIL: e2fsck rejects $(OUT)/gtk-demo-root.img"; exit 1; }
	@for f in "notes.txt:typed in gedit beside qt" "qt.txt:typed in qtpad beside gtk"; do \
		PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "cat /home/burrow/$${f%%:*}" $(OUT)/gtk-demo-root.img 2>/dev/null | grep -qx "$${f#*:}" \
		&& echo "GTK DEMO FILE PASS ($${f#*:} in /home/burrow/$${f%%:*})" \
		|| { echo "GTK DEMO FILE FAIL: no '$${f#*:}' in /home/burrow/$${f%%:*}"; exit 1; }; done
# W33-S05: make cache-demo-smoke (in make test), the M33 demo: go-dev.img on
# a 2 GiB guest with the X, GTK, NODEDATA and PYDATA disks and an ext2
# scratch disk at /mnt, all on virtio-blk: node and python3 cold and warm, a
# 1 GiB file written from a 1 MiB chunk with the Go kernel holding no copy,
# read back cold and warm and cached once, memtest beside the full cache,
# gedit cold and warm under Xorg (tests/smoke/keys/cache-demo.keys);
# tests/smoke/cache-demo-check.py checks the file's md5 and the budgets per
# ACCEL; e2fsck after.
CACHE_DEMO_DRIVES = -drive file=$(BUILD)/x11-data.img,format=raw,if=virtio,snapshot=on \
	-drive file=$(BUILD)/gtk-data.img,format=raw,if=virtio,snapshot=on \
	-drive file=$(BUILD)/node-data.img,format=raw,if=virtio,snapshot=on \
	-drive file=$(BUILD)/python-data.img,format=raw,if=virtio,snapshot=on \
	$(call virtio_drive,$(OUT)/cache-demo.img)
cache-demo-smoke:
	@if [ -f $(BUILD)/gtk-root/bin/gedit ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/node-root/bin/node ] && \
		[ -f $(BUILD)/python-root/bin/python3 ] && [ -f $(BUILD)/busybox ]; then \
		$(MAKE) --no-print-directory cache-demo-smoke-run; else echo "CACHE DEMO SMOKE SKIP (make x11 xorg gtk node python busybox)"; fi
cache-demo-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/node-data.img $(BUILD)/python-data.img scripts/mkext2.py
	rm -rf $(OUT)/cache-demo-tree && mkdir -p $(OUT)/cache-demo-tree
	python3 tests/smoke/cache-demo-check.py chunk $(OUT)/cache-demo-tree
	python3 scripts/mkext2.py $(OUT)/cache-demo-tree CACHEDEMO $(OUT)/cache-demo.img 2G >/dev/null
	MEM=2G QEMU="$(QEMU)" QEMU_EXTRA="$(CACHE_DEMO_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/cache-demo.txt 1500 tests/smoke/keys/cache-demo.keys
	python3 tests/smoke/cache-demo-check.py check $(OUT)/smoke-cache-demo.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/cache-demo.img >/dev/null \
		&& echo "CACHE DEMO DISK PASS (e2fsck after a 1 GiB file)" \
		|| { echo "CACHE DEMO DISK FAIL: e2fsck rejects $(OUT)/cache-demo.img"; exit 1; }
node-census:
	tests/regression/census-node.sh $(BUILD)
NODE_DATA_SIZE ?= 256M
$(BUILD)/node-data.img: $(wildcard $(BUILD)/node-root/share/man/mandoc.db) $(BUILD)/node-root/bin/node user/node/node.env scripts/mkext2.py
	cp user/node/node.env $(BUILD)/node-root/node.env
	$(call wx_exempt,$(BUILD)/node-root/bin/node)
	python3 scripts/mkext2.py $(BUILD)/node-root NODEDATA $@ $(NODE_DATA_SIZE)
# W31-S02: make node-smoke: burrow on go-unix.img (a fresh ext2 root,
# NODEDATA at /opt/node, the NODETESTS disk of tests/node at /mnt, on
# virtio-blk) runs tests/node/census.js with --jitless and then with V8's
# JIT, a script and the REPL; since W31-S03 also the handful of Node's own
# test files in tests/node/smoke-list.txt (with test/common from the
# source tree, NODE_SRC below); e2fsck afterwards.
NODE_MEM ?= 2G
NODE_TESTS := $(wildcard tests/node/*.js)
$(BUILD)/node-tests.img: $(NODE_TESTS) tests/node/smoke-list.txt $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/node-tests && mkdir -p $(BUILD)/node-tests/test/parallel && cp $(NODE_TESTS) tests/node/smoke-list.txt $(BUILD)/node-tests/
	cp -R $(NODE_SRC)/test/common $(BUILD)/node-tests/test/
	grep -v '^#' tests/node/smoke-list.txt | sed 's#^#$(NODE_SRC)/test/#' | xargs cp -t $(BUILD)/node-tests/test/parallel/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label nodetests -size 40 ../$(BUILD)/node-tests
NODE_DRIVES = $(call virtio_drive,$(OUT)/node-test-root.img) $(call virtio_drive,$(BUILD)/node-data.img) $(call virtio_drive,$(BUILD)/node-tests.img)
node-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/node-root/bin/node ]; then $(MAKE) --no-print-directory node-smoke-run; \
	else echo "NODE SMOKE SKIP (make busybox node builds what it needs)"; fi
node-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/node-data.img $(BUILD)/node-tests.img
	rm -f $(OUT)/node-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/node-test-root.img 256M
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/node.txt 1800 tests/smoke/keys/node.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/node-test-root.img >/dev/null \
		&& echo "NODE DISK PASS (e2fsck after Node on the root)" \
		|| { echo "NODE SMOKE FAIL: e2fsck rejects $(OUT)/node-test-root.img"; exit 1; }
# Node on the network (W31-S04): tests/smoke/node-net.sh boots
# go-busybox-dhcp.img (its address by DHCP) with NODEDATA and NODETESTS on
# virtio-blk, on QEMU's user network with net-smoke.sh's host servers:
# tests/node/net_check.js (http, https with the test CA, TLS refusals,
# fetch with NODE_EXTRA_CA_CERTS, net echo servers, dns.lookup and
# dns.resolve4), then the host fetches from tests/node/serve.js in Burrow
# through hostfwd (skips without make busybox node).
NODE_NET_DRIVES = $(call virtio_drive,$(BUILD)/node-data.img) $(call virtio_drive,$(BUILD)/node-tests.img)
node-net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/node-root/bin/node ]; then $(MAKE) --no-print-directory node-net-smoke-run; \
	else echo "NODE NET SMOKE SKIP (make busybox node builds what it needs)"; fi
node-net-smoke-run: $(BUILD)/go-busybox-dhcp.img $(BUILD)/node-data.img $(BUILD)/node-tests.img
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_NET_DRIVES)" tests/smoke/node-net.sh $(BUILD) $(BUILD)/go-busybox-dhcp.img 600
# npm and a native addon (W31-S05): make npm-packages fetches the pinned
# tarballs once (scripts/npm-packages.sh, ~/.cache/burrow-node/npm);
# tests/smoke/node-npm.sh serves them and burrow-addon (tests/node/addon)
# from a registry on the host, and burrow, logged in on go-unix.img with a
# fresh ext2 root, NODEDATA, GCCDATA, PYDATA (python3 for gyp) and
# NODETESTS, npm-installs them, node-gyp building the addon with Burrow's
# g++; tests/node/npm_check.js and npx; e2fsck afterwards (skips without
# make busybox node gcc python npm-packages).
npm-packages:
	scripts/npm-packages.sh
NODE_NPM_DRIVES = $(call virtio_drive,$(OUT)/node-npm-root.img) $(call virtio_drive,$(BUILD)/node-data.img) \
	$(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/python-data.img) $(call virtio_drive,$(BUILD)/node-tests.img)
node-npm-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/node-root/bin/node ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && \
	   [ -f $(BUILD)/python-root/bin/python3 ] && ls $(HOME)/.cache/burrow-node/npm/semver-*.tgz >/dev/null 2>&1; then \
	   $(MAKE) --no-print-directory node-npm-smoke-run; \
	else echo "NODE NPM SMOKE SKIP (make busybox node gcc python npm-packages builds what it needs)"; fi
node-npm-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/node-data.img $(BUILD)/gcc-data.img $(BUILD)/python-data.img $(BUILD)/node-tests.img
	rm -f $(OUT)/node-npm-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/node-npm-root.img 512M
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_NPM_DRIVES) $(FIXED_RTC)" tests/smoke/node-npm.sh $(BUILD) $(BUILD)/go-unix.img 1800
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/node-npm-root.img >/dev/null \
		&& echo "NODE NPM DISK PASS (e2fsck after npm on the root)" \
		|| { echo "NODE NPM SMOKE FAIL: e2fsck rejects $(OUT)/node-npm-root.img"; exit 1; }
# The M31 demo (W31-S06, in make test): tests/smoke/node-demo.sh, burrow
# on go-unix.img (a fresh ext2 root, NODEDATA, GCCDATA, PYDATA, NODETESTS on
# virtio-blk) npm-installs from the host's registry (the addon built on
# Burrow), then tests/node/demo.js fetches over HTTPS from net-smoke.sh's
# TLS server, runs a worker pool on every CPU and serves a report that
# tests/smoke/nodedemo-host.py checks through hostfwd; e2fsck afterwards
# (skips without make busybox node gcc python npm-packages). No FIXED_RTC:
# net-smoke.sh's certificate is valid from today for a day.
node-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/node-root/bin/node ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && \
	   [ -f $(BUILD)/python-root/bin/python3 ] && ls $(HOME)/.cache/burrow-node/npm/semver-*.tgz >/dev/null 2>&1; then \
	   $(MAKE) --no-print-directory node-demo-smoke-run; \
	else echo "NODE DEMO SMOKE SKIP (make busybox node gcc python npm-packages builds what it needs)"; fi
NODE_DEMO_DRIVES = $(subst node-npm-root,node-demo-root,$(NODE_NPM_DRIVES))
node-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/node-data.img $(BUILD)/gcc-data.img $(BUILD)/python-data.img $(BUILD)/node-tests.img
	rm -f $(OUT)/node-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/node-demo-root.img 512M
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_DEMO_DRIVES)" tests/smoke/node-demo.sh $(BUILD) $(BUILD)/go-unix.img 1500
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/node-demo-root.img >/dev/null \
		&& echo "NODE DEMO DISK PASS (e2fsck after the demo on the root)" \
		|| { echo "NODE DEMO SMOKE FAIL: e2fsck rejects $(OUT)/node-demo-root.img"; exit 1; }
# How fast Node is (W31-S06, not in make test): tests/node/bench.js on
# go-busybox.img with the NODEDATA and NODETESTS disks on virtio-blk, then on
# the host with the same build on four of its CPUs (build/nodebench-host.txt);
# tests/smoke/node-budgets.py compares them (budgets for ACCEL=tcg and kvm).
NODE_BENCH_DRIVES = $(call virtio_drive,$(BUILD)/node-data.img) $(call virtio_drive,$(BUILD)/node-tests.img)
node-bench: $(BUILD)/go-busybox.img $(BUILD)/node-data.img $(BUILD)/node-tests.img
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_BENCH_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/node-bench.txt 1200 tests/smoke/keys/node-bench.keys
	taskset -c 0-3 $(BUILD)/node-root/bin/node tests/node/bench.js > $(OUT)/nodebench-host.txt
	python3 tests/smoke/node-budgets.py $(OUT)/smoke-node-bench.log $(OUT)/nodebench-host.txt
# W31-S03: Node's own test files (tests/node/test-list.txt, from the
# source tarball's test/) by tests/node/run.js: make node-host-tests runs
# them on the host with the same build (build/node-tests-host.out, about a
# minute); make node-tests runs them on Burrow (go-unix.img with a fresh
# 512 MiB ext2 root, NODEDATA and the NODESUITE disk at /mnt on virtio-blk;
# not in make test: long) and tests/node/compare.py wants every file that
# passed on the host to pass there, or be named in tests/node/skips.txt.
# The results stay in the home (smoke.sh fails on a FAIL line) and are read
# back from the root image with debugfs; run.js's lower-case "nt:" lines on
# the serial line show how far a run got and are compared too, so a boot that
# hangs or runs out of time still reports what it finished.
NODE_SRC ?= $(HOME)/.cache/burrow-node/src/node-v24.22.3
node-host-tests: tests/node/run.js tests/node/test-list.txt
	rm -rf /tmp/burrow-node-host-tests
	$(BUILD)/node-root/bin/node tests/node/run.js $(NODE_SRC)/test tests/node/test-list.txt /tmp/burrow-node-host-tests 12 60 > $(BUILD)/node-tests-host.out 2>&1
	tail -1 $(BUILD)/node-tests-host.out
$(BUILD)/node-suite.img: tests/node/run.js tests/node/census.js tests/node/test-list.txt $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/node-suite && mkdir -p $(BUILD)/node-suite/test/parallel
	cp tests/node/run.js tests/node/census.js tests/node/test-list.txt $(BUILD)/node-suite/
	cp -R $(NODE_SRC)/test/common $(NODE_SRC)/test/fixtures $(BUILD)/node-suite/test/
	mkdir -p $(BUILD)/node-suite/doc/api $(BUILD)/node-suite/deps/acorn/acorn $(BUILD)/node-suite/deps/undici/src
	cp $(NODE_SRC)/doc/api/cli.md $(BUILD)/node-suite/doc/api/ # what listed tests read outside test/
	cp $(NODE_SRC)/deps/acorn/acorn/package.json $(BUILD)/node-suite/deps/acorn/acorn/
	cp $(NODE_SRC)/deps/undici/src/package.json $(BUILD)/node-suite/deps/undici/src/
	cp $(NODE_SRC)/config.gypi $(BUILD)/node-suite/
	grep -v '^#' tests/node/test-list.txt | sed 's#^#$(NODE_SRC)/test/#' | xargs cp -t $(BUILD)/node-suite/test/parallel/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label nodesuite -size 160 ../$(BUILD)/node-suite
NODE_SUITE_DRIVES = $(call virtio_drive,$(OUT)/node-suite-root.img) $(call virtio_drive,$(BUILD)/node-data.img) $(call virtio_drive,$(BUILD)/node-suite.img)
node-tests: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/node-data.img $(BUILD)/node-suite.img tests/node/compare.py
	@[ -f $(BUILD)/node-tests-host.out ] || $(MAKE) --no-print-directory node-host-tests
	rm -f $(OUT)/node-suite-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/node-suite-root.img 512M
	MEM=$(NODE_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(NODE_SUITE_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/node-tests.txt 18000 tests/smoke/keys/node-tests.keys > $(OUT)/node-tests-smoke.out 2>&1; 	boot=$$?; tail -3 $(OUT)/node-tests-smoke.out; 	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R 'cat /home/burrow/node-tests.out' $(OUT)/node-suite-root.img > $(OUT)/node-tests-burrow.out 2>/dev/null; 	python3 tests/node/compare.py $(BUILD)/node-tests-host.out $(OUT)/node-tests-burrow.out,$(OUT)/smoke-node-tests.log tests/node/skips.txt && exit $$boot
# W30-S02: make gcc-smoke: burrow on go-unix.img (a fresh ext2 root, GCCDATA
# and the GCCTESTS disk of tests/gcc at /mnt, on virtio-blk) runs
# tests/gcc/list.sh; tests/gcc/compare.py wants its lines the same as the
# host's run of the same list with the same toolchain; a second boot on the
# same root runs tests/gcc/cxx.sh, the C++ list (W30-S04), compared the same
# way; e2fsck checks the root afterwards (skips without make busybox gcc).
GCC_MEM ?= 2G
GCC_LUA_TGZ ?= $(HOME)/.cache/burrow-ports/dl/lua-5.4.9.tar.gz
GCC_BB_TBZ ?= $(HOME)/.cache/burrow-busybox/dl/busybox-1.36.1.tar.bz2
GCC_PORT_SRC := $(wildcard $(GCC_LUA_TGZ) $(GCC_BB_TBZ) $(BUILD)/busybox.config)
GCC_TESTS := tests/gcc/list.sh tests/gcc/ports.sh tests/gcc/cxx.sh tests/gcc/pydyn.sh tests/gcc/demo.sh tests/gcc/bench.sh $(wildcard tests/gcc/src/* tests/gcc/cxx/* tests/gcc/pyext/*) user/cxx/cxxtest.cpp $(GCC_PORT_SRC)
$(BUILD)/gcc-tests.img: $(GCC_TESTS) $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) Makefile | $(BUILD)
	rm -rf $(BUILD)/gcc-tests && mkdir -p $(BUILD)/gcc-tests && cp -R tests/gcc/list.sh tests/gcc/ports.sh tests/gcc/cxx.sh tests/gcc/pydyn.sh tests/gcc/demo.sh tests/gcc/bench.sh tests/gcc/src tests/gcc/cxx tests/gcc/pyext user/cxx/cxxtest.cpp $(GCC_PORT_SRC) $(BUILD)/gcc-tests/
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label gcctests -size 40 ../$(BUILD)/gcc-tests
GCC_DRIVES = $(call virtio_drive,$(OUT)/gcc-test-root.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/gcc-tests.img)
gcc-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/gcc-root/bin/gcc ]; then $(MAKE) --no-print-directory gcc-smoke-run; \
	else echo "GCC SMOKE SKIP (make busybox gcc builds what it needs)"; fi
gcc-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/gcc-tests.img tests/gcc/compare.py
	rm -f $(OUT)/gcc-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gcc-test-root.img 256M
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/list.sh $$w/list > $(OUT)/gcc-list-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc.txt 900 tests/smoke/keys/gcc.keys
	python3 tests/gcc/compare.py $(OUT)/gcc-list-host.txt $(OUT)/smoke-gcc.log
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/cxx.sh $$w/cxx user/cxx/cxxtest.cpp > $(OUT)/gcc-cxx-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc-cxx.txt 1800 tests/smoke/keys/gcc-cxx.keys
	python3 tests/gcc/compare.py $(OUT)/gcc-cxx-host.txt $(OUT)/smoke-gcc-cxx.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gcc-test-root.img >/dev/null \
		&& echo "GCC DISK PASS (e2fsck after compiling on the root)" \
		|| { echo "GCC SMOKE FAIL: e2fsck rejects build/gcc-test-root.img"; exit 1; }
# W30-S03: make gcc-ports-smoke: burrow on go-unix.img (a fresh 512 MiB
# ext2 root, GCCDATA and GCCTESTS on virtio-blk) unpacks Lua's and
# busybox's source tarballs with tar and builds them with make -j4
# (tests/gcc/ports.sh; busybox with build/busybox.config, which make busybox
# writes); the programs they made run and tests/gcc/compare.py wants their
# lines the same as the host's run of the same script; e2fsck afterwards
# (skips without make busybox gcc ports).
GCC_PORTS_DRIVES = $(call virtio_drive,$(BUILD)/gcc-ports-root.img) $(call virtio_drive,$(BUILD)/gcc-data.img) $(call virtio_drive,$(BUILD)/gcc-tests.img)
gcc-ports-smoke:
	@if [ -f $(BUILD)/busybox.config ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && [ -f $(GCC_LUA_TGZ) ] && [ -f $(GCC_BB_TBZ) ]; then \
		$(MAKE) --no-print-directory gcc-ports-smoke-run; \
	else echo "GCC PORTS SMOKE SKIP (make busybox gcc ports builds what it needs)"; fi
gcc-ports-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/gcc-tests.img tests/gcc/compare.py
	rm -f $(BUILD)/gcc-ports-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(BUILD)/gcc-ports-root.img 512M
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/ports.sh $$w/ports $(GCC_LUA_TGZ) $(GCC_BB_TBZ) $(BUILD)/busybox.config > $(OUT)/gcc-ports-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_PORTS_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc-ports.txt 3600 tests/smoke/keys/gcc-ports.keys
	python3 tests/gcc/compare.py $(OUT)/gcc-ports-host.txt $(OUT)/smoke-gcc-ports.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(BUILD)/gcc-ports-root.img >/dev/null \
		&& echo "GCC PORTS DISK PASS (e2fsck after two builds on the root)" \
		|| { echo "GCC PORTS SMOKE FAIL: e2fsck rejects build/gcc-ports-root.img"; exit 1; }
# W30-S05: a second CPython, dynamic (scripts/python-dyn.sh: python3 on
# musl's loader, its extension modules shared objects; needs make python),
# the PYDYN ext2 disk at /opt/pydyn; make gcc-pyext-smoke: burrow on
# go-unix.img runs tests/gcc/pydyn.sh, pip builds tests/gcc/pyext with
# Burrow's gcc in a venv and check.py imports it; compare.py wants the host's
# lines; e2fsck afterwards (skips without make busybox gcc python-dyn).
python-dyn: | $(BUILD)
	scripts/python-dyn.sh $(BUILD)/pydyn-root
$(BUILD)/pydyn-data.img: $(wildcard $(BUILD)/pydyn-root/share/man/mandoc.db) $(BUILD)/pydyn-root/bin/python3 user/python/pydyn.env scripts/mkext2.py
	cp user/python/pydyn.env $(BUILD)/pydyn-root/pydyn.env
	python3 scripts/mkext2.py $(BUILD)/pydyn-root PYDYN $@ 192M
GCC_PYEXT_DRIVES = $(GCC_DRIVES) $(call virtio_drive,$(BUILD)/pydyn-data.img)
gcc-pyext-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && [ -f $(BUILD)/pydyn-root/bin/python3 ]; then \
		$(MAKE) --no-print-directory gcc-pyext-smoke-run; \
	else echo "GCC PYEXT SMOKE SKIP (make busybox gcc python-dyn builds what it needs)"; fi
gcc-pyext-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/gcc-tests.img $(BUILD)/pydyn-data.img tests/gcc/compare.py
	rm -f $(OUT)/gcc-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gcc-test-root.img 256M
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/pydyn.sh $$w/pydyn $(abspath $(BUILD)/pydyn-root/bin/python3) > $(OUT)/gcc-pyext-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_PYEXT_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc-pyext.txt 1800 tests/smoke/keys/gcc-pyext.keys
	python3 tests/gcc/compare.py $(OUT)/gcc-pyext-host.txt $(OUT)/smoke-gcc-pyext.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gcc-test-root.img >/dev/null \
		&& echo "GCC PYEXT DISK PASS (e2fsck after pip built an extension on the root)" \
		|| { echo "GCC PYEXT SMOKE FAIL: e2fsck rejects build/gcc-test-root.img"; exit 1; }
# W30-S06, the M30 demo: make gcc-demo-smoke (in make test): burrow on
# go-unix.img runs tests/gcc/demo.sh, Lua with make -j on every CPU, the C++
# list and pip building a C extension, in one boot; compare.py wants the
# host's lines; e2fsck afterwards. make gcc-bench: tests/gcc/bench.sh on
# Burrow and on the host (Lua with -j1 and -j on every CPU, a C++20 and a C
# compile), the times against tests/smoke/gcc-budgets.py (not in make test).
gcc-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/gcc-root/bin/gcc ] && [ -f $(BUILD)/pydyn-root/bin/python3 ] && [ -f $(GCC_LUA_TGZ) ]; then \
		$(MAKE) --no-print-directory gcc-demo-smoke-run; \
	else echo "GCC DEMO SMOKE SKIP (make busybox ports gcc python-dyn builds what it needs)"; fi
gcc-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/gcc-tests.img $(BUILD)/pydyn-data.img tests/gcc/compare.py
	rm -f $(OUT)/gcc-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gcc-test-root.img 256M
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/demo.sh $$w/demo $(GCC_LUA_TGZ) user/cxx/cxxtest.cpp $(abspath $(BUILD)/pydyn-root/bin/python3) > $(OUT)/gcc-demo-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_PYEXT_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc-demo.txt 2400 tests/smoke/keys/gcc-demo.keys
	python3 tests/gcc/compare.py $(OUT)/gcc-demo-host.txt $(OUT)/smoke-gcc-demo.log
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/gcc-test-root.img >/dev/null \
		&& echo "GCC DEMO DISK PASS (e2fsck after the demo's builds on the root)" \
		|| { echo "GCC DEMO SMOKE FAIL: e2fsck rejects build/gcc-test-root.img"; exit 1; }
gcc-bench: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/gcc-data.img $(BUILD)/gcc-tests.img tests/smoke/gcc-budgets.py
	rm -f $(OUT)/gcc-test-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/gcc-test-root.img 256M
	w=$$(mktemp -d) && PATH=$(abspath $(BUILD)/gcc-root/bin):$$PATH sh tests/gcc/bench.sh $$w/bench $(GCC_LUA_TGZ) > $(OUT)/gcc-bench-host.txt 2>&1; rm -rf $$w
	MEM=$(GCC_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(GCC_DRIVES) $(FIXED_RTC)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/gcc-bench.txt 2400 tests/smoke/keys/gcc-bench.keys
	python3 tests/smoke/gcc-budgets.py $(OUT)/gcc-bench-host.txt $(OUT)/smoke-gcc-bench.log $(ACCEL)
python-census:
	tests/regression/census-python.sh $(BUILD)
$(BUILD)/python-data.img: $(wildcard $(BUILD)/python-root/share/man/mandoc.db) $(BUILD)/python-root/bin/python3 user/python/python.env $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go)
	cp user/python/python.env $(BUILD)/python-root/python.env
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label pydata -size 64 ../$(BUILD)/python-root

# Python on Burrow (W29-S02): python-smoke boots go-busybox.img with the
# PYDATA disk on hdb and the test scripts (tests/py, the PYTESTS disk, at
# /mnt) on hdc: python3 -c, its start-up timed, tests/py/census.py (every
# area ok, as on the host), a failing script, json.tool in a pipe and the
# basic REPL (skips without make busybox python); since W29-S03 five of
# CPython's own test files (test_stat, poll, epoll, pty, fcntl).
# W29-S03: the disk also holds CPython's test package (build/python-test,
# made by make python) at /mnt/lib/test.
PY_TESTS := $(wildcard tests/py/*.py tests/py/*.txt tests/py/*.pem)
PY_DRIVES = $(call data_drive,$(BUILD)/python-data.img,1) $(call data_drive,$(BUILD)/py-tests.img,2)
$(BUILD)/py-tests.img: $(PY_TESTS) $(BUILD)/python-root/bin/python3 $(wildcard kernel/fs/fat/*.go kernel/cmd/mkfat/*.go) | $(BUILD)
	rm -rf $(BUILD)/py-tests && mkdir -p $(BUILD)/py-tests/lib && cp $(PY_TESTS) $(BUILD)/py-tests/
	cp -R $(BUILD)/python-test/test $(BUILD)/py-tests/lib/
	grep -v '^#' tests/py/regrtest-ignore.txt | grep . > $(BUILD)/py-tests/regrtest-ignore  # no comments for --ignorefile
	cd kernel && $(GO) run ./cmd/mkfat -o ../$@ -label pytests -size 192 ../$(BUILD)/py-tests
python-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/python-root/bin/python3 ]; then $(MAKE) --no-print-directory python-smoke-run; \
	else echo "PYTHON SMOKE SKIP (make busybox python builds what it needs)"; fi
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/python-root/bin/python3 ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/ports-root/bin/lua ]; then \
		$(MAKE) --no-print-directory python-smoke-st; else echo "PYTHON SMOKE ST SKIP (make busybox ports x11 python)"; fi
# W29-S05: the REPL (_pyrepl) with the linux terminfo entry, its history on
# a fresh ext2 home (made by mke2fs for every run, on virtio-blk: BUG-0066,
# IDE takes milliseconds a command), tests/py/proc_check.py, a venv with
# pip on the home; e2fsck checks the home afterwards.
PY_HOME_DRIVE = $(call virtio_drive,$(OUT)/py-home.img)
python-smoke-run: $(BUILD)/go-busybox.img $(BUILD)/python-data.img $(BUILD)/py-tests.img
	rm -f $(OUT)/py-home.img && $(MKE2FS) -q -F -t $(ROOT_FS) -L BURROWHOME -E root_owner=0:0 $(OUT)/py-home.img 256M
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(PY_DRIVES) $(PY_HOME_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/python.txt 1500 tests/smoke/keys/python.keys
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/py-home.img >/dev/null \
		|| { echo "PYTHON SMOKE FAIL: e2fsck rejects build/py-home.img"; exit 1; }

# W29-S05: the REPL in st (python-smoke-st): go-dev.img with the X disk and
# PYDATA on virtio-blk; st runs python3 with TERM=st-256color, lines typed
# into it print to the console.
python-smoke-st: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/python-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE) $(call virtio_drive,$(BUILD)/python-data.img)" tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/python-st.txt 300 tests/smoke/keys/python-st.keys

# Python on the network (W29-S04): tests/smoke/python-net.sh boots
# go-busybox-dhcp.img (its address by DHCP) with the PYDATA and PYTESTS
# disks on QEMU's user network and net-smoke.sh's host servers:
# tests/py/net_check.py fetches over HTTP and HTTPS with the test CA, sees
# another name and an unknown CA refused, runs asyncio echo servers over TCP
# and a Unix socket and looks names up; then the host fetches from Python's
# http.server in Burrow through hostfwd (skips without make busybox python).
$(BUILD)/go-busybox-dhcp.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-busybox.tar
	echo net=dhcp > $(BUILD)/kargs-busybox-dhcp.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-busybox.tar \
		-payload kargs=$(BUILD)/kargs-busybox-dhcp.txt >/dev/null
python-net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/python-root/bin/python3 ]; then $(MAKE) --no-print-directory python-net-smoke-run; \
	else echo "PYTHON NET SMOKE SKIP (make busybox python builds what it needs)"; fi
python-net-smoke-run: $(BUILD)/go-busybox-dhcp.img $(BUILD)/python-data.img $(BUILD)/py-tests.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(PY_DRIVES)" tests/smoke/python-net.sh $(BUILD) $(BUILD)/go-busybox-dhcp.img 600

# The M29 demo (W29-S06): burrow logs in on go-unix.img with a fresh 256 MiB
# ext2 root (room for a venv with pip; on virtio-blk, as are PYDATA and
# PYTESTS: BUG-0066) and NETDATA on IDE; the REPL, a venv in the home that
# pip fills with the host's wheel, and tests/py/demo.py (HTTPS from the
# host, a pool on every CPU, a report the host fetches and checks:
# tests/smoke/python-demo.sh, pydemo-host.py); e2fsck checks the root
# afterwards (skips without make busybox net-ports python).
PY_DEMO_DRIVES = $(call virtio_drive,$(OUT)/py-demo-root.img) $(call virtio_drive,$(BUILD)/python-data.img) 	$(call virtio_drive,$(BUILD)/py-tests.img) $(NET_DRIVE)
python-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/python-root/bin/python3 ] && [ -f $(BUILD)/net-root/bin/curl ]; then 		$(MAKE) --no-print-directory python-demo-smoke-run; else echo "PYTHON DEMO SMOKE SKIP (make busybox net-ports python builds what it needs)"; fi
python-demo-smoke-run: $(BUILD)/go-unix.img $(ROOT_SRC) $(ROOT_XSERVER) $(BUILD)/python-data.img $(BUILD)/py-tests.img $(BUILD)/net-data.img
	rm -f $(OUT)/py-demo-root.img && $(MKROOT) $(BUILD)/busybox initrd/etc $(OUT)/py-demo-root.img 256M
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(PY_DEMO_DRIVES)" tests/smoke/python-demo.sh $(BUILD) $(BUILD)/go-unix.img 1500
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/py-demo-root.img >/dev/null 		|| { echo "PYTHON DEMO SMOKE FAIL: e2fsck rejects build/py-demo-root.img"; exit 1; }

# How fast Python is (W29-S06, not in make test): tests/py/bench.py on
# go-busybox.img with the PYDATA and PYTESTS disks (on virtio-blk, as the
# run targets have them: on IDE start-up takes twice as long and the pool's
# speed-up on four CPUs drops from 3 to 2, BUG-0066), then on the host with
# the same build on four of its CPUs (build/pybench-host.txt);
# tests/smoke/python-budgets.py compares them (budgets for ACCEL=tcg and kvm).
PY_BENCH_DRIVES = $(call virtio_drive,$(BUILD)/python-data.img) $(call virtio_drive,$(BUILD)/py-tests.img)
python-bench: $(BUILD)/go-busybox.img $(BUILD)/python-data.img $(BUILD)/py-tests.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(PY_BENCH_DRIVES)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/python-bench.txt 1200 tests/smoke/keys/python-bench.keys
	taskset -c 0-3 $(BUILD)/python-root/bin/python3 -I tests/py/bench.py > $(OUT)/pybench-host.txt
	python3 tests/smoke/python-budgets.py $(OUT)/smoke-python-bench.log $(OUT)/pybench-host.txt

# CPython's own tests (W29-S03): python-host-tests runs
# tests/py/regrtest-list.txt on the host with build/python-root and the
# test tree (JUnit XML in build/regrtest-host.xml; some cases fail there
# too: musl's, and the zipped library's); python-tests boots go-busybox.img
# with 2 GiB, runs the same list (-j0) with its log and JUnit XML on a copy
# of the PYTESTS disk, reads them back with mkfat -cat and compares case by
# case (tests/py/regrtest-compare.py, skips.txt). Not in make test: hours
# on TCG.
PY_TEST_LIST = $(shell grep -v '^\#' tests/py/regrtest-list.txt)
python-host-tests: $(BUILD)/python-root/bin/python3
	cd /tmp && PYTHONPATH=$(CURDIR)/$(BUILD)/python-test $(CURDIR)/$(BUILD)/python-root/bin/python3 -m test -j8 --timeout 600 \
		--junit-xml $(CURDIR)/$(BUILD)/regrtest-host.xml $(PY_TEST_LIST) > $(CURDIR)/$(BUILD)/regrtest-host.log 2>&1 || true
	tail -6 $(BUILD)/regrtest-host.log
python-tests: $(BUILD)/go-busybox.img $(BUILD)/python-data.img $(BUILD)/py-tests.img
	@[ -f $(BUILD)/regrtest-host.xml ] || $(MAKE) --no-print-directory python-host-tests
	cp $(BUILD)/py-tests.img $(BUILD)/py-tests-run.img
	MEM=2G QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(BUILD)/python-data.img,1) $(call data_drive,$(BUILD)/py-tests-run.img,2)" \
		SMOKE_NAME=python-tests tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/python-tests.txt 21600 tests/smoke/keys/python-tests.keys
	cd kernel && $(GO) run ./cmd/mkfat -cat ../$(BUILD)/py-tests-run.img regrtest.log > ../$(BUILD)/regrtest-burrow.log
	-cd kernel && $(GO) run ./cmd/mkfat -cat ../$(BUILD)/py-tests-run.img free.log > ../$(BUILD)/regrtest-burrow-free.log
	cd kernel && $(GO) run ./cmd/mkfat -cat ../$(BUILD)/py-tests-run.img regrtest.xml > ../$(BUILD)/regrtest-burrow.xml
	tail -8 $(BUILD)/regrtest-burrow.log
	python3 tests/py/regrtest-compare.py $(BUILD)/regrtest-host.xml $(BUILD)/regrtest-burrow.xml tests/py/skips.txt

# W59-S03: netconf-smoke boots three times on one root, on an image that asks
# for DHCP: a new root's /etc/net.conf says nothing; then it gives a fixed
# address and DNS servers; then a wrong line (BUG-0314).
$(BUILD)/kargs-unix-dhcp.txt: | $(BUILD)
	echo login net=dhcp > $@
$(BUILD)/go-unix-dhcp.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/kargs-unix-dhcp.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-unix-dhcp.txt >/dev/null
netconf-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory netconf-smoke-run; else echo "NETCONF SMOKE SKIP (make busybox)"; fi
netconf-smoke-run: $(BUILD)/go-unix-dhcp.img $(ROOT_TEST)
	cp $(ROOT_TEST) $(OUT)/netconf-root.img
	for n in 1 2 3; do MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/netconf-root.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix-dhcp.img tests/smoke/expect/netconf-$$n.txt 120 tests/smoke/keys/netconf-$$n.keys || exit 1; done
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/netconf-root.img
# W59-S05, M59: loose-ends-demo-smoke, "close the lid": a fixed address from
# the root's own /etc/net.conf, and an ssh connection to it that is cut
# (tests/smoke/loose-ends-demo.sh; skips without busybox, dropbear or ssh)
loose-ends-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory loose-ends-demo-smoke-run; \
	else echo "LOOSE ENDS DEMO SKIP (make busybox ports net-ports, and an ssh client on the host)"; fi
loose-ends-demo-smoke-run: $(BUILD)/go-unix-dhcp.img $(ROOT_TEST) $(BUILD)/net-data.img
	cp $(ROOT_TEST) $(OUT)/loose-ends-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/loose-ends-demo.sh $(BUILD) $(BUILD)/go-unix-dhcp.img $(OUT)/loose-ends-root.img 420
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/loose-ends-root.img

# ssh (W24-S02): `make ssh-census` takes dropbear's system calls on the
# host; ssh-smoke boots go-unix.img on a fresh test root with the NETDATA
# disk and a host port forwarded to 22: root starts dropbear on the console,
# and the host's OpenSSH logs in by password and by key (tests/smoke/ssh.py)
# (skips without make busybox ports net-ports or an ssh client).
ssh-census:
	tests/regression/census-ssh.sh $(BUILD)
ssh-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory ssh-smoke-run; \
	else echo "SSH SMOKE SKIP (make busybox ports net-ports, and an ssh client on the host)"; fi
ssh-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/auditverify
	cp $(ROOT_TEST) $(OUT)/ssh-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/ssh-smoke.sh $(BUILD) $(BUILD)/go-unix.img $(OUT)/ssh-root.img 420
	@rm -rf $(OUT)/ssh-audit && mkdir -p $(OUT)/ssh-audit && \
		PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "rdump /var/log/audit $(OUT)/ssh-audit" $(OUT)/ssh-root.img >/dev/null 2>&1; \
		python3 tests/smoke/ssh-audit-check.py $(abspath $(BUILD)/auditverify) $(OUT)/ssh-audit/audit
# W38-S06: svc-smoke boots go-svc.img (kargs svc login) on a test root:
# syslogd, httpd and dropbear under svc, each sandbox read from /proc, svc
# stop/start, a killed service and a killed svc started again, httpd's page
# and two ssh sessions from the host (tests/smoke/svc-smoke.sh, svc-host.py)
$(BUILD)/kargs-svc.txt: | $(BUILD)
	echo svc login > $@
$(BUILD)/go-svc.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar $(BUILD)/kargs-svc.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-svc.txt >/dev/null
svc-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory svc-smoke-run; \
	else echo "SVC SMOKE SKIP (make busybox ports net-ports, and an ssh client on the host)"; fi
# W56-S07: CUPS, its filter over MuPDF and `printing` on the EMUDATA disk
# (scripts/cups.sh, after make rdp for OpenSSL); two printers on the host.
cups: | $(BUILD)
	scripts/cups.sh $(BUILD)/emu-root
print-smoke:
	@if [ -x $(BUILD)/emu-root/sbin/cupsd ] && [ -x $(BUILD)/cups-host/ippeveprinter ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] \
		&& command -v ssh >/dev/null; then $(MAKE) --no-print-directory print-smoke-run; \
	else echo "PRINT SMOKE SKIP (make busybox ports net-ports sdl rdp cups; ssh on the host)"; fi
print-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/emu-data.img
	cp $(ROOT_TEST) $(OUT)/print-root.img
	MEM=1G QEMU="$(QEMU)" tests/smoke/print-smoke.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/print-root.img 600
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/print-root.img
# W56-S06: Burrow's desktop reached over RDP and VNC (remote-desktop,
# tests/smoke/remote-host.py): one without a monitor, then startx's screen.
remote-smoke:
	@if [ -x $(BUILD)/emu-root/bin/x11vnc ] && [ -x $(BUILD)/x11-root/bin/Xvfb ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] \
		&& command -v ssh Xvfb xdotool >/dev/null; then $(MAKE) --no-print-directory remote-smoke-run; \
	else echo "REMOTE SMOKE SKIP (make busybox ports net-ports x11 xorg sdl rdp; ssh, xvfb and xdotool on the host)"; fi
remote-smoke-run: $(BUILD)/go-svc.img $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	cp $(ROOT_TEST) $(OUT)/remote-root.img
	MEM=1G QEMU="$(QEMU)" tests/smoke/remote-smoke.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/remote-root.img 600
	MEM=1G QEMU="$(QEMU)" QEMU_EXTRA="$(call data_drive,$(OUT)/remote-root.img,1) $(call data_drive,$(BUILD)/x11-data.img,2) $(call data_drive,$(BUILD)/emu-data.img,3)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/remote-nosvc.txt 200 tests/smoke/keys/remote-nosvc.keys
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/remote-root.img
# W56-S09: make everyday-demo-smoke (in make test), the M56 demo
# (tests/smoke/everyday-demo.sh): a letter with an emoji typed on a German
# keyboard, saved on an exFAT stick, printed on a network printer, and
# watched over RDP through a WireGuard tunnel.
everyday-demo-smoke:
	@if [ -x $(BUILD)/emu-root/sbin/cupsd ] && [ -x $(BUILD)/cups-host/ippeveprinter ] && [ -f $(BUILD)/gtk-root/lib/libcups.so.2 ] && [ -f $(BUILD)/x11-root/bin/setxkbmap ] \
		&& [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/wireguard-go ] && command -v ssh Xvfb xdotool >/dev/null; then $(MAKE) --no-print-directory everyday-demo-smoke-run; \
	else echo "EVERYDAY DEMO SMOKE SKIP (make busybox ports net-ports x11 xorg gtk sdl rdp cups; ssh, xvfb and xdotool on the host)"; fi
everyday-demo-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/x11-data.img $(BUILD)/gtk-data.img $(BUILD)/emu-data.img $(BUILD)/wgpeer $(BUILD)/mkexfat $(wildcard tests/everyday/*)
	cp $(ROOT_TEST) $(OUT)/everyday-root.img
	MEM=2G QEMU="$(QEMU)" tests/smoke/everyday-demo.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/everyday-root.img 600
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/everyday-root.img
# W50-S01: local time (tests/smoke/time-smoke.sh): go-svc.img on a test
# root naming the host's NTP server, the CMOS clock in 2020: svc's ntpd
# steps it and writes it back, the zones as the host's in musl and Go,
# tzset, a restart from the CMOS clock
time-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory time-smoke-run; \
	else echo "TIME SMOKE SKIP (make busybox)"; fi
time-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/user/tzcheck $(call xp,tests/smoke/expect/time.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" sh tests/smoke/time-smoke.sh $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/user/tzcheck $(OUT) 300
# W50-S02: cron and logrotate (tests/smoke/cron-smoke.sh): go-svc.img on a
# test root; svc's crond runs root's and burrow's jobs, logrotate is forced
# six times; the host checks the rotated files
cron-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory cron-smoke-run; \
	else echo "CRON SMOKE SKIP (make busybox)"; fi
cron-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(call xp,tests/smoke/expect/cron.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" sh tests/smoke/cron-smoke.sh $(BUILD)/go-svc.img $(ROOT_TEST) $(OUT) 420
# W50-S03: the clipboard, screenshots and the lock in dwm
# (tests/smoke/keys/x11-basics.keys): burrow on go-unix.img (a fresh ext2
# root with the set-user-id slock, the X disk, the tablet) copies and pastes
# through st, xsel and xclip, takes three screenshots (Print, Shift+Print's
# dragged region, xshot -w), locks with Alt+Shift+L, is refused a wrong
# password and opens with burrow's; the host reads the PNGs off the root
# (tests/smoke/x11-basics-check.py); e2fsck. S04: with the GTK disk, a
# notification drawn and clicked away, xset's rate, slstatus's clock.
X11_BASICS_DRIVES = $(call virtio_drive,$(OUT)/x11-basics-root.img) $(call virtio_drive,$(BUILD)/x11-data.img) \
	$(call virtio_drive,$(BUILD)/gtk-data.img) $(TABLET_DEV)
x11-basics-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/x11-root/bin/slstatus ] && [ -f $(BUILD)/gtk-root/bin/dunst ]; then \
		$(MAKE) --no-print-directory x11-basics-smoke-run; else echo "X11 BASICS SMOKE SKIP (make busybox x11 xorg gtk)"; fi
x11-basics-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img
	cp $(ROOT_TEST) $(OUT)/x11-basics-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_BASICS_DRIVES)" \
		tests/smoke/smoke.sh $(BUILD)/go-unix.img tests/smoke/expect/x11-basics.txt 600 tests/smoke/keys/x11-basics.keys
	rm -rf $(OUT)/x11-basics-shots && mkdir -p $(OUT)/x11-basics-shots
	PATH="$$PATH:/usr/sbin:/sbin" debugfs -R "rdump /home/burrow/shots $(OUT)/x11-basics-shots" $(OUT)/x11-basics-root.img 2>/dev/null
	python3 tests/smoke/x11-basics-check.py $(OUT)/x11-basics-shots/shots
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/x11-basics-root.img >/dev/null \
		&& echo "X11 BASICS DISK PASS (e2fsck)" \
		|| { echo "X11 BASICS SMOKE FAIL: e2fsck rejects $(OUT)/x11-basics-root.img"; exit 1; }
# W50-S05, the M50 demo (tests/smoke/basics-demo.sh): go-svc.img on a
# fresh test root naming the host's NTP server, the CMOS clock in 2020, the
# X, GTK, Python and Node disks and the tablet: ntpd's time in London as
# date, python3 and node see it, cron's ticks rotated by logrotate, then
# burrow's dwm with the bar, a notification, a screenshot copied and the
# lock; the host checks the log and the PNG; e2fsck
BASICS_DEMO_DRIVES = $(call virtio_drive,$(BUILD)/x11-data.img) $(call virtio_drive,$(BUILD)/gtk-data.img) \
	$(call virtio_drive,$(BUILD)/python-data.img) $(call virtio_drive,$(BUILD)/node-data.img) $(TABLET_DEV)
basics-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/x11-root/bin/slstatus ] && [ -f $(BUILD)/gtk-root/bin/dunst ] \
		&& [ -f $(BUILD)/python-root/bin/python3 ] && [ -f $(BUILD)/node-root/bin/node ]; then \
		$(MAKE) --no-print-directory basics-demo-smoke-run; else echo "BASICS DEMO SMOKE SKIP (make busybox x11 xorg gtk python node)"; fi
basics-demo-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/x11-data.img $(BUILD)/gtk-data.img \
		$(BUILD)/python-data.img $(BUILD)/node-data.img $(call xp,tests/smoke/expect/basics-demo.txt)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(BASICS_DEMO_DRIVES)" \
		sh tests/smoke/basics-demo.sh $(BUILD)/go-svc.img $(ROOT_TEST) $(OUT) 720
# W39-S07: two jails on go-svc.img's test root: a's httpd behind a
# published port the host fetches, b's checks over bridge0 and out through
# the masquerade, jail exec, list and stop (tests/smoke/jail-smoke.sh)
jail-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory jail-smoke-run; \
	else echo "JAIL SMOKE SKIP (make busybox)"; fi
jail-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST)
	cp $(ROOT_TEST) $(OUT)/jail-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/jail-smoke.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/jail-root.img 300
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/jail-root.img
# W39-S08, the M39 demo: web and work jails under svc on a fresh test root,
# web reached from the host and from work, work held to its CPU and
# processes, a hog in web killed alone, user/jailescape refused, svc's
# restart, every refusal's record naming its jail (tests/smoke/jail-demo.sh)
jail-demo-smoke:
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory jail-demo-smoke-run; \
	else echo "JAIL DEMO SMOKE SKIP (make busybox)"; fi
jail-demo-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/auditverify $(BUILD)/user/memtest $(BUILD)/user/jailescape
	cp $(ROOT_TEST) $(OUT)/jail-demo-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/jail-demo.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/jail-demo-root.img $(BUILD)/auditverify 420
svc-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/net-data.img
	cp $(ROOT_TEST) $(OUT)/svc-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/svc-smoke.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/svc-root.img 420
	PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/svc-root.img
# W38-S07, the M38 demo: go-svc.img on a fresh test root with a compromised
# CGI (user/cgipwn), audit rules and auditshipd's configuration; the host
# fetches the CGI and logs in over ssh, every refusal's record is wanted
# in the collector's verified copy (tests/smoke/sandbox-demo.sh,
# sandbox-host.py, sandbox-check.py; skips without busybox and dropbear)
sandbox-demo-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/net-root/bin/dropbear ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory sandbox-demo-smoke-run; \
	else echo "SANDBOX DEMO SMOKE SKIP (make busybox ports net-ports, and the host's ssh)"; fi
sandbox-demo-smoke-run: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/auditverify $(BUILD)/user/cgipwn $(BUILD)/user/scload $(BUILD)/user/aslrtest
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/sandbox-demo.sh $(BUILD) $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/auditverify $(OUT) 480
# W38-S07: what sandboxing costs: user/lat plain, under Docker's profile,
# in a Landlock domain and without ASLR in one boot vs sandbox-budgets.py
# W39-S08: what a jail costs: user/lat outside and inside a jail, five jail
# runs timed, in one boot of go-svc.img vs tests/smoke/jail-budgets.py
jail-bench: $(BUILD)/go-svc.img $(ROOT_TEST) $(BUILD)/user/lat
	cp $(ROOT_TEST) $(OUT)/jail-bench-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="-drive file=$(OUT)/jail-bench-root.img,format=raw,if=ide,index=1,media=disk" tests/smoke/jail-bench.sh $(BUILD) $(BUILD)/go-svc.img $(OUT)/jail-bench-root.img $(ACCEL)
sandbox-bench: $(BUILD)/go-busybox.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/sandbox-bench.txt 300 tests/smoke/keys/sandbox-bench.keys
	python3 tests/smoke/sandbox-budgets.py $(OUT)/smoke-sandbox-bench.log $(ACCEL)
# The browser (W24-S04): `make browser` builds NetSurf's framebuffer front
# end on libnsfb's X surface into build/net-root (scripts/browser.sh,
# pinned downloads in ~/.cache/burrow-net; needs make x11 net-ports).
# `make browser-census` takes its system calls on the host's Xvfb;
# browser-smoke boots go-dev.img with the X and NETDATA disks: NetSurf
# draws the test page served from the host, pixels checked (skips without
# make x11 busybox net-ports browser).
browser: | $(BUILD)
	scripts/browser.sh $(BUILD)/net-root
browser-census:
	tests/regression/census-browser.sh $(BUILD)
browser-smoke:
	@if [ -f $(BUILD)/net-root/bin/netsurf ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory browser-smoke-run; \
	else echo "BROWSER SMOKE SKIP (make x11 busybox net-ports browser)"; fi
browser-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/net-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/browser-smoke.sh $(BUILD) $(BUILD)/go-dev.img browser 300
# ssh-bench (W24-S03; not in make test): the same boot, with the host timing
# key logins and a 4 MiB scp each way, then per cipher a stream alone;
# budgets in tests/smoke/ssh-budgets.py (W24-S06).
ssh-bench: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/net-data.img
	cp $(ROOT_TEST) $(OUT)/ssh-root.img
	SSH_MODE=bench MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/ssh-smoke.sh $(BUILD) $(BUILD)/go-unix.img $(OUT)/ssh-root.img 420
	@grep -a "SSH BENCH" $(BUILD)/ssh-host.log
	python3 tests/smoke/ssh-budgets.py $(BUILD)/ssh-host.log
# The desktop as a user (W25-S05): go-unix.img on a fresh test root (made
# with the set-user-id X server) with the NETDATA and X disks: burrow logs
# in, starts dropbear through su and runs startx with st, NetSurf and dwm;
# the host checks them over ssh (tests/smoke/unix-desktop.py) and ends the
# session (skips without make x11 busybox net-ports browser, or ssh).
unix-desktop-smoke:
	@if [ -f $(BUILD)/net-root/bin/netsurf ] && [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && command -v ssh >/dev/null; then $(MAKE) --no-print-directory unix-desktop-smoke-run; \
	else echo "UNIX DESKTOP SMOKE SKIP (make x11 busybox net-ports browser, and an ssh client on the host)"; fi
unix-desktop-smoke-run: $(BUILD)/go-unix.img $(ROOT_TEST) $(BUILD)/net-data.img $(BUILD)/x11-data.img
	cp $(ROOT_TEST) $(OUT)/unix-desktop-root.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" tests/smoke/unix-desktop.sh $(BUILD) $(BUILD)/go-unix.img $(OUT)/unix-desktop-root.img 600
# browser-bench (W24-S06; not in make test): browser-smoke's boot, then
# NetSurf's first page against tests/smoke/browser-budgets.py.
browser-bench: browser-smoke-run
	python3 tests/smoke/browser-budgets.py $(OUT)/smoke-browser.log

# virtio-blk (W23-S04): disk-smoke, dev-smoke and unix-smoke again with
# their data disks on virtio (vda, vdb), checked against expect files
# derived from the IDE ones (tests/smoke/virtio-expect.py: hdb -> vda, ...).
virtio-smoke:
	$(MAKE) --no-print-directory DISK_IF=virtio disk-smoke dev-smoke unix-smoke
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory virtio-net-smoke; \
	else echo "VIRTIO NET SMOKE SKIP (make busybox ports builds what it needs)"; fi
# W23-S05: net-smoke's two parts on virtio-net, the address from DHCP
# (kargs net=dhcp; QEMU's user network serves it).
$(BUILD)/go-dev-dhcp.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-dev.tar
	echo net=dhcp > $(BUILD)/kargs-dhcp.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-dev.tar \
		-payload kargs=$(BUILD)/kargs-dhcp.txt >/dev/null
virtio-net-smoke: $(BUILD)/go-dev-dhcp.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=virtio-net-pci tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-dhcp.img net 120
	@grep -aq '\[virtionet\] INFO: eth0 52:54:00:12:34:56, link up' $(OUT)/smoke-net.log \
		&& grep -aq '\[net\] INFO: eth0 dhcp 10.0.2.15/24 via 10.0.2.2, lease' $(OUT)/smoke-net.log \
		&& grep -aq '\[virtionet\] INFO: 10.0.2.2 is at' $(OUT)/smoke-net.log \
		&& echo "VIRTIO NET PASS (virtio-net's eth0 took 10.0.2.15/24 from DHCP)" \
		|| { echo "VIRTIO NET FAIL: no virtio-net card, lease or ARP answer in build/smoke-net.log"; exit 1; }
	rm -f $(OUT)/home-net.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-net.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=virtio-net-pci tests/smoke/net-serve.sh $(BUILD) $(BUILD)/go-dev-dhcp.img $(OUT)/home-net.img 240
# W28-S01: net-smoke's two parts once more on the 82574L (QEMU's e1000e,
# driven by drivers/e1000 on MSI), the address from DHCP.
nic-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory nic-smoke-run; \
	else echo "NIC SMOKE SKIP (make busybox ports builds what it needs)"; fi
nic-smoke-run: $(BUILD)/go-dev-dhcp.img
	SMOKE_NAME=net-e1000e MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=e1000e tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-dhcp.img net 120
	@grep -aq '\[e1000\] INFO: eth0: 82574L, 52:54:00:12:34:56, link up, msi line' $(OUT)/smoke-net-e1000e.log \
		&& grep -aq '\[net\] INFO: eth0 dhcp 10.0.2.15/24 via 10.0.2.2, lease' $(OUT)/smoke-net-e1000e.log \
		&& grep -aq '\[e1000\] INFO: 10.0.2.2 is at' $(OUT)/smoke-net-e1000e.log \
		&& echo "E1000E NET PASS (the 82574L's eth0 took 10.0.2.15/24 from DHCP, on MSI)" \
		|| { echo "E1000E NET FAIL: no 82574L, lease or ARP answer in build/smoke-net-e1000e.log"; exit 1; }
	rm -f $(OUT)/home-net.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-net.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" NIC_MODEL=e1000e tests/smoke/net-serve.sh $(BUILD) $(BUILD)/go-dev-dhcp.img $(OUT)/home-net.img 240

# W42-S01: net-smoke and net-serve on QEMU's usb-net behind an xHCI, the
# only card: usb.Choose sets its CDC-ECM configuration (it offers RNDIS
# too), and the card is eth0, cdc-ecm, by DHCP.
USB_NET_XHCI = -device qemu-xhci,id=netxhci
# W42-S02: the second boot's wired card, a user network of its own named
# "wired" for the keys' set_link, beside usb-net's
NET_TWO_WIRED = -netdev user,id=wired -device e1000e,netdev=wired,mac=52:54:00:12:34:57
# W42-S05: the hot-plug boots' hub on the xHCI's first port, usb-net on its
# port 1 with an id for the keys' device_del, and a 256 MiB sparse file to
# be downloaded while the card is pulled
USB_NET_HUB = $(USB_NET_XHCI) -device usb-hub,bus=netxhci.0,port=1,id=nethub
usb-net-hotplug-%: $(BUILD)/go-dev-%.img
	rm -rf $(OUT)/net-huge && mkdir -p $(OUT)/net-huge && truncate -s 256M $(OUT)/net-huge/huge.bin
	SMOKE_NAME=net-hotplug-$* MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_HUB)" NIC_MODEL=usb-net \
		NIC_USB_DEV=",bus=netxhci.0,port=1.1,id=usbnic" NET_WWW_MORE=$(OUT)/net-huge \
		tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-$*.img net-hotplug 240
	@echo "USB NET HOTPLUG PASS ($*: usb-net pulled twice and plugged in again; the route, the lease and the fetches followed it)"
# W42-S03: usb-net's RNDIS configuration, chosen by kargs usbnet=rndis
$(BUILD)/go-dev-rndis.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-dev.tar
	echo net=dhcp usbnet=rndis > $(BUILD)/kargs-rndis.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-dev.tar \
		-payload kargs=$(BUILD)/kargs-rndis.txt >/dev/null
usb-net-smoke:
	@if [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then $(MAKE) --no-print-directory usb-net-smoke-run; \
	else echo "USB NET SMOKE SKIP (make busybox ports builds what it needs)"; fi
usb-net-smoke-run: $(BUILD)/go-dev-dhcp.img $(BUILD)/go-dev-rndis.img
	SMOKE_NAME=net-usb-ecm MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI)" NIC_MODEL=usb-net tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-dhcp.img net 120
	@grep -aq '\[xhci\] INFO: eth0: cdc-ecm, MAC 52:54:00:12:34:56, MTU 1500' $(OUT)/smoke-net-usb-ecm.log \
		&& grep -aq 'interface 0: cdc-ecm eth0; interface 1: cdc data' $(OUT)/smoke-net-usb-ecm.log \
		&& grep -aq '\[net\] INFO: eth0 dhcp 10.0.2.15/24 via 10.0.2.2, lease' $(OUT)/smoke-net-usb-ecm.log \
		&& echo "USB NET ECM PASS (usb-net's CDC-ECM configuration is eth0, 10.0.2.15/24 from DHCP)" \
		|| { echo "USB NET ECM FAIL: no cdc-ecm card or lease in $(OUT)/smoke-net-usb-ecm.log"; exit 1; }
	rm -f $(OUT)/home-net.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-net.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI)" NIC_MODEL=usb-net tests/smoke/net-serve.sh $(BUILD) $(BUILD)/go-dev-dhcp.img $(OUT)/home-net.img 240
	SMOKE_NAME=net-two MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI) $(NET_TWO_WIRED)" NIC_MODEL=usb-net \
		tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-dhcp.img net-two 120
	@echo "USB NET TWO PASS (eth0 the e1000e, eth1 usb-net; the route moved to eth1 with eth0's link cut and back; netmon heard it)"
	SMOKE_NAME=net-usb-rndis MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI)" NIC_MODEL=usb-net tests/smoke/net-smoke.sh $(BUILD) $(BUILD)/go-dev-rndis.img net 120
	@grep -aq '\[xhci\] INFO: eth0: rndis, MAC 52:54:00:12:34:56, MTU 1500' $(OUT)/smoke-net-usb-rndis.log \
		&& grep -aq 'interface 0: rndis eth0; interface 1: cdc data' $(OUT)/smoke-net-usb-rndis.log \
		&& grep -aq '\[net\] INFO: eth0 dhcp 10.0.2.15/24 via 10.0.2.2, lease' $(OUT)/smoke-net-usb-rndis.log \
		&& echo "USB NET RNDIS PASS (usbnet=rndis: usb-net's RNDIS configuration is eth0, 10.0.2.15/24 from DHCP)" \
		|| { echo "USB NET RNDIS FAIL: no rndis card or lease in $(OUT)/smoke-net-usb-rndis.log"; exit 1; }
	rm -f $(OUT)/home-net.img
	cd kernel && $(GO) run ./cmd/mkfat -o ../$(OUT)/home-net.img -label burrowhome -size 64 ../workbench
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI)" NIC_MODEL=usb-net tests/smoke/net-serve.sh $(BUILD) $(BUILD)/go-dev-rndis.img $(OUT)/home-net.img 240
	$(MAKE) --no-print-directory usb-net-hotplug-dhcp usb-net-hotplug-rndis
# W42-S07, the M42 demo: online through a phone, as QEMU shows it. The
# all-programs stick (its partitions, a boot partition whose kargs ask for
# usbnet=rndis) boots on q35 under OVMF from usb-storage alone with a USB
# keyboard, an e1000e whose link is cut before the firmware starts (the
# E73's port with no cable) and usb-net in RNDIS mode behind a hub, the
# phone. tests/smoke/tether-demo.sh: burrow fetches over HTTPS, clones with
# git, pip- and npm-installs from the host, runs a command over ssh; the
# phone is pulled and plugged in again and git fetches; the wired link
# comes back and takes the route. e2fsck of the stick's root afterwards
# (skips without ovmf, make busybox git node python net-ports npm-packages).
$(BUILD)/kargs-tether.txt: | $(BUILD)
	echo login net=dhcp usbnet=rndis > $@
$(BUILD)/go-tether-uefi.img: $(UEFI_PARTS) $(BUILD)/initrd.tar $(BUILD)/kargs-tether.txt
	$(call uefi_go_image,go-tether-uefi,-payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar -payload kargs=$(BUILD)/kargs-tether.txt)
TETHER_QEMU = $(USB_HID) $(USB_NET_HUB) -netdev user,id=wired -device e1000e,netdev=wired,mac=52:54:00:12:34:57
tether-demo-smoke:
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "TETHER DEMO SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; \
	elif [ -f $(BUILD)/busybox ] && [ -x $(BUILD)/dev-root/bin/git ] && [ -x $(BUILD)/node-root/bin/node ] && \
	   [ -f $(BUILD)/python-root/bin/python3 ] && [ -x $(BUILD)/net-root/bin/dbclient ] && \
	   ls $(HOME)/.cache/burrow-node/npm/semver-*.tgz >/dev/null 2>&1; then $(MAKE) --no-print-directory tether-demo-smoke-run; \
	else echo "TETHER DEMO SMOKE SKIP (make busybox git node python net-ports npm-packages builds what it needs)"; fi
tether-demo-smoke-run: $(BUILD)/go-tether-uefi.img $(USB_ALL_IMG)
	$(BUILD)/mkimage -gpt $(BUILD)/esp/go-tether-uefi.fat $(USB_ALL_PARTS) -o $(OUT)/tether-test.img >/dev/null
	ROOT_FS=$(KEPT_FS) MACHINE=q35,i8042=off BOOT_IF=usb MEM=$(GCC_MEM) POWEROFF=acpi $(OVMF_ENV) QEMU_EXTRA="$(TETHER_QEMU)" \
		tests/smoke/tether-demo.sh $(BUILD) $(OUT)/tether-test.img 900
	python3 tests/smoke/gptpart.py $(OUT)/tether-test.img "Burrow root" $(OUT)/tether-root.img
	@PATH="$$PATH:/usr/sbin:/sbin" e2fsck -fn $(OUT)/tether-root.img >/dev/null \
		&& echo "TETHER DISK PASS (e2fsck of the stick's root after the demo)" \
		|| { echo "TETHER DEMO FAIL: e2fsck rejects the stick's root ($(OUT)/tether-root.img)"; exit 1; }
	rm -f $(OUT)/tether-test.img $(OUT)/tether-root.img
# make tether-bench (W42-S07, not in make test): 10 MB down with gofetch and
# 10 MB up through busybox nc to tests/smoke/tether-sink.py, over an e1000e
# and then over usb-net in RNDIS mode in one QEMU (tests/smoke/tether-bench.sh);
# tests/smoke/tether-budgets.py wants each rate over its budget for ACCEL.
tether-bench: $(BUILD)/go-dev-rndis.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(USB_NET_XHCI) -netdev user,id=wired -device e1000e,netdev=wired,mac=52:54:00:12:34:57" \
		tests/smoke/tether-bench.sh $(BUILD) $(BUILD)/go-dev-rndis.img 300

# The disks' speed (W23-S04, not in make test): the kernel writes and reads
# 64 MiB of a scratch disk at boot (kargs diskbench=), on IDE then virtio,
# AHCI and NVMe (W27-S02); tests/smoke/disk-budgets.py wants each no slower than IDE.
# W47-S03: each boot also times single 4 KiB commands; IDE's boot gets 900 s
# (its writes took 6 minutes for the 64 MiB under KVM in December, BUG-0066).
$(BUILD)/go-diskbench-%.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd.tar
	echo diskbench=$* > $(BUILD)/kargs-diskbench-$*.txt
	$(MKIMAGE_GO) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd.tar \
		-payload kargs=$(BUILD)/kargs-diskbench-$*.txt >/dev/null
disk-bench: $(BUILD)/go-diskbench-hdb.img $(BUILD)/go-diskbench-vda.img $(BUILD)/go-diskbench-sda.img $(BUILD)/go-diskbench-nvme0n1.img
	rm -f $(BUILD)/bench.img && truncate -s 80M $(BUILD)/bench.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call ide_drive,$(BUILD)/bench.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-diskbench-hdb.img tests/smoke/expect/disk-bench.txt 900 tests/smoke/keys/disk-bench.keys
	cp $(OUT)/smoke-disk-bench.log $(BUILD)/disk-bench-ide.log
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call virtio_drive,$(BUILD)/bench.img)" \
		tests/smoke/smoke.sh $(BUILD)/go-diskbench-vda.img tests/smoke/expect/disk-bench.txt 300 tests/smoke/keys/disk-bench.keys
	cp $(OUT)/smoke-disk-bench.log $(BUILD)/disk-bench-virtio.log
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call ahci_drive,$(BUILD)/bench.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-diskbench-sda.img tests/smoke/expect/disk-bench.txt 300 tests/smoke/keys/disk-bench.keys
	cp $(OUT)/smoke-disk-bench.log $(BUILD)/disk-bench-ahci.log
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call nvme_drive,$(BUILD)/bench.img,1)" \
		tests/smoke/smoke.sh $(BUILD)/go-diskbench-nvme0n1.img tests/smoke/expect/disk-bench.txt 300 tests/smoke/keys/disk-bench.keys
	cp $(OUT)/smoke-disk-bench.log $(BUILD)/disk-bench-nvme.log
	python3 tests/smoke/disk-budgets.py $(BUILD)/disk-bench-ide.log $(BUILD)/disk-bench-virtio.log $(BUILD)/disk-bench-ahci.log $(BUILD)/disk-bench-nvme.log
$(BUILD)/virtio-expect/%.txt: tests/smoke/expect/%.txt tests/smoke/virtio-expect.py
	@mkdir -p $(dir $@)
	python3 tests/smoke/virtio-expect.py $< $@
	@if [ -f tests/smoke/expect/$*.screen ]; then cp tests/smoke/expect/$*.screen $(BUILD)/virtio-expect/$*.screen; fi
$(BUILD)/ahci-expect/%.txt: tests/smoke/expect/%.txt tests/smoke/virtio-expect.py
	@mkdir -p $(dir $@)
	python3 tests/smoke/virtio-expect.py --if ahci $< $@
	@if [ -f tests/smoke/expect/$*.screen ]; then cp tests/smoke/expect/$*.screen $(BUILD)/ahci-expect/$*.screen; fi
$(BUILD)/nvme-expect/%.txt: tests/smoke/expect/%.txt tests/smoke/virtio-expect.py
	@mkdir -p $(dir $@)
	python3 tests/smoke/virtio-expect.py --if nvme $< $@
	@if [ -f tests/smoke/expect/$*.screen ]; then cp tests/smoke/expect/$*.screen $(BUILD)/nvme-expect/$*.screen; fi
$(BUILD)/usb-expect/%.txt: tests/smoke/expect/%.txt tests/smoke/virtio-expect.py
	@mkdir -p $(dir $@)
	python3 tests/smoke/virtio-expect.py --if usb $< $@
	@if [ -f tests/smoke/expect/$*.screen ]; then cp tests/smoke/expect/$*.screen $(BUILD)/usb-expect/$*.screen; fi

# W27-S02: disk-smoke and dev-smoke with their data disks on AHCI (sda..),
# then on NVMe (nvme0n1..), against expect files virtio-expect.py derives;
# the boot disk stays on IDE.
storage-smoke:
	$(MAKE) --no-print-directory DISK_IF=ahci disk-smoke dev-smoke
	$(MAKE) --no-print-directory DISK_IF=nvme disk-smoke dev-smoke

# The Go console and drivers on simulated hardware, as a host program (kernel/hostsim).
hostsim:
	cd kernel && $(GO) run ./cmd/hostsim

# Boot the Go image interactively: the console reads the serial line (Ctrl-A X
# quits). GO_DISPLAY=gtk (or sdl) also shows the screen and takes the keyboard.
GO_DISPLAY ?= none
run-go: $(call run_img,go) $(RUN_FW_DEP) $(BUILD)/data.img
	$(QEMU) $(call run_common,go) -m $(RUN_MEM) $(DATA_DRIVE) -serial mon:stdio -display $(GO_DISPLAY)

# busybox, interactive (W10-S08, vi since W13-S01): needs `make busybox`
# first. At burrow> type `run /bin/busybox sh`; vi draws on the screen
# console (VT100 since W13-S02) and on this terminal (the serial line).
run-busybox: $(call run_img,go-busybox) $(RUN_FW_DEP) $(BUILD)/data.img
	$(QEMU) $(call run_common,go-busybox) -m $(RUN_MEM) $(DATA_DRIVE) -serial mon:stdio -display $(GO_DISPLAY)

# Doom, interactive (W11): needs `make doom` first. At burrow> type
#   run /bin/doom -iwad /mnt/freedoom1.wad
run-doom: $(call run_img,go-doom) $(RUN_FW_DEP) $(BUILD)/doom-data.img
	$(QEMU) $(call run_common,go-doom) -m $(RUN_MEM) $(DOOM_DRIVE) -serial mon:stdio -display $(GO_DISPLAY)

# W20-S06: every suite on one CPU and on four (smp only on four). W27-S01:
# the irq suite once more with kargs irq=pic, the 8259 kept (irq-pic.txt).
# BUG-0127: smt only on four CPUs as two cores of two hyperthreads.
ktest: $(patsubst %,$(BUILD)/ktest-%.img,$(KTEST_SUITES)) $(BUILD)/ktest-irq-pic.img
	@for s in $(KTEST_SUITES) irq-pic; do for n in 1 4; do test $$s = smp -a $$n = 1 && continue; \
		test $$s = smt -a $$n = 1 && continue; cpus=$$n; test $$s = smt && cpus=4,cores=2,threads=2; \
		SMP=$$cpus QEMU="$(QEMU)" tests/smoke/smoke.sh $(BUILD)/ktest-$$s.img tests/ktest/expect/$$s.txt || exit 1; done; done
$(BUILD)/ktest-irq-pic.img: tests/ktest/irq.txt $(BOOT_PARTS)
	echo irq=pic > $(BUILD)/kargs-irq-pic.txt
	$(MKIMAGE_BOOT) -payload ktest=$< -payload kargs=$(BUILD)/kargs-irq-pic.txt >/dev/null

regress: $(BUILD)/disk.img $(BUILD)/go.img $(BUILD)/uefi.img
	QEMU="$(QEMU)" tests/regression/run_all.sh $(BUILD)/disk.img

# PIT-09: the Go runtime's syscall set (host strace) vs the pinned census.
census:
	GO="$(GO)" tests/regression/census.sh $(BUILD)

# W21-S01: stage2 sets a VBE mode from a "video" payload: an odd one with a
# padded scanline (4F06), and one the BIOS does not have (reported, boots on).
vbe-smoke: $(BOOT_PARTS)
	@mkdir -p $(OUT)/vbe
	$(BUILD)/mkimage -o $(OUT)/vbe/odd.img -stage1 $(BUILD)/stage1.bin -stage2 $(BUILD)/stage2.bin \
		-payload loader=$(BUILD)/loader.bin -payload nucleus=$(BUILD)/nucleus.disk.elf -video 1280x1024x32,5248 >/dev/null
	$(BUILD)/mkimage -o $(OUT)/vbe/none.img -stage1 $(BUILD)/stage1.bin -stage2 $(BUILD)/stage2.bin \
		-payload loader=$(BUILD)/loader.bin -payload nucleus=$(BUILD)/nucleus.disk.elf -video 1000x700x32 >/dev/null
	QEMU="$(QEMU)" tests/smoke/smoke.sh $(OUT)/vbe/odd.img tests/smoke/expect/vbe-odd.txt
	QEMU="$(QEMU)" tests/smoke/smoke.sh $(OUT)/vbe/none.img tests/smoke/expect/vbe-none.txt

# kernel/fs/fat against mkfs.fat/fsck.fat/mtools, both ways (skips without them).
# W22-S02: sound. go.img with an AC'97 whose output QEMU records in a WAV
# file; tone plays 440 Hz then 880 Hz through /dev/dsp, and
# tests/smoke/checkwav.py measures both.
SOUND_WAV := $(OUT)/sound-smoke.wav
sound-smoke: $(BUILD)/go.img
	rm -f $(SOUND_WAV)
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="-audiodev wav,id=snd0,path=$(SOUND_WAV) -device AC97,audiodev=snd0" \
		tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/sound.txt 120 tests/smoke/keys/sound.keys
	python3 tests/smoke/checkwav.py $(SOUND_WAV) tone
	python3 tests/smoke/checkwav.py $(SOUND_WAV) chord 1 440 660

# W60-S04: make record-smoke (in make test): what the microphone hears,
# through AC'97 and HD Audio (tests/smoke/record-smoke.sh; skips without
# PulseAudio on the host)
record-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" bash tests/smoke/record-smoke.sh $(BUILD)/go.img $(OUT)/record

# W61-S03: make libdrm (scripts/libdrm.sh): libdrm's own test program in
# build/drm-root. make drm-smoke (in make test; tests/smoke/drm-smoke.sh):
# /dev/dri on QEMU's VGA and on a virtio-vga, modetest too when it is there.
libdrm: | $(BUILD)
	scripts/libdrm.sh $(BUILD)/drm-root
drm-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" GO="$(GO)" bash tests/smoke/drm-smoke.sh $(BUILD)/go.img $(OUT)/drm $(BUILD)/drm-root

# W61-S04: make gl-smoke (in make test; tests/smoke/gl-smoke.sh): one scene by
# Mesa on a virtio card that draws (virgl) and on the CPU (llvmpipe), and on a
# machine with no graphics card; skips without make mesa or a QEMU with GL
gl-smoke:
	@if [ -x $(BUILD)/emu-root/bin/gltest ] && [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory gl-smoke-run; else echo "GL SMOKE SKIP (make sdl mesa busybox)"; fi
gl-smoke-run: $(BUILD)/go-dev.img $(BUILD)/emu-data.img
	MEM=1G QEMU="$(QEMU)" bash tests/smoke/gl-smoke.sh $(BUILD)/go-dev.img $(BUILD)/emu-data.img $(OUT)/gl
# W61-S05: make x11-gl-smoke (in make test; tests/smoke/x11-gl-smoke.sh): Xorg
# on a graphics card: programs' OpenGL in windows, xrandr, the card's pointer.
x11-gl-smoke:
	@if [ -x $(BUILD)/emu-root/bin/dosbox ] && [ -f $(BUILD)/x11-root/lib/xorg/modules/drivers/modesetting_drv.so ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ] && [ -f $(BUILD)/doom-root/freedoom1.wad ]; then \
		$(MAKE) --no-print-directory x11-gl-smoke-run; else echo "X11 GL SMOKE SKIP (make sdl mesa xorg dosbox busybox ports doom)"; fi
x11-gl-smoke-run: $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img
	MEM=1G QEMU="$(QEMU)" bash tests/smoke/x11-gl-smoke.sh $(BUILD)/go-dev.img $(BUILD)/x11-data.img $(BUILD)/emu-data.img $(OUT)/x11-gl

# W61-S02: make real-sound-smoke (not in make test): go.img on this PC's own
# sound card, lent by scripts/realhw.sh, its speaker heard by its microphone
# (docs/05-testing/REAL_HARDWARE_BENCH.md; skips when no card is lent)
real-sound-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" bash tests/smoke/real-sound.sh $(BUILD)/go.img $(OUT)/real-sound

# W61-S06: make real-gpu-smoke (not in make test): go.img on this PC's own
# Intel graphics chip, lent by scripts/realhw.sh (tests/smoke/real-gpu.sh);
# W61-S07: then Mesa's pictures on it, after make sdl mesa busybox
REAL_GL = $(if $(and $(wildcard $(BUILD)/emu-root/bin/gltest),$(wildcard $(BUILD)/busybox)),$(BUILD)/go-dev.img $(BUILD)/emu-data.img)
real-gpu-smoke: $(BUILD)/go.img $(REAL_GL)
	MEM=$(GO_MEM) QEMU="$(QEMU)" bash tests/smoke/real-gpu.sh $(BUILD)/go.img $(REAL_GL)

# W61-S07: make gl-cts (scripts/glcts.sh; after make mesa): Khronos' OpenGL
# ES tests; make gl-tests: thousands of them on the lent chip, each ending as
# it does under Linux on a UHD Graphics 630 (tests/smoke/real-gl-tests.sh)
gl-cts: | $(BUILD)
	scripts/glcts.sh $(BUILD)/gl-cts
$(BUILD)/glcts-data.img: $(wildcard $(BUILD)/gl-cts/gles2/deqp-gles2) $(wildcard tests/gl/*) scripts/mkext2.py
	cp tests/gl/run.sh $(BUILD)/gl-cts/
	for m in 2 3; do gzip -dc tests/gl/uhd630-gles$$m.txt.gz > $(BUILD)/gl-cts/linux-gles$$m.txt; done
	python3 scripts/mkext2.py $(BUILD)/gl-cts GLCTS $@ 512M
gl-tests: $(BUILD)/go-dev.img $(BUILD)/emu-data.img $(BUILD)/glcts-data.img
	QEMU="$(QEMU)" bash tests/smoke/real-gl-tests.sh $^

# W60-S06: make headset-smoke (in make test): USB headsets and speakers take
# over /dev/dsp and give it back (tests/smoke/headset-smoke.sh; QEMU's
# usb-audio, and devices written for usb-redir)
headset-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" bash tests/smoke/headset-smoke.sh $(BUILD)/go.img $(OUT)/headset

# W60-S07: make webcam-smoke (in make test): /dev/video0 with software
# webcams over usb-redir (tests/smoke/webcam-smoke.sh)
webcam-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" bash tests/smoke/webcam-smoke.sh $(BUILD)/go.img $(OUT)/webcam

# W28-S03: sound-smoke's tone on Intel HD Audio with QEMU's output codec
# (drivers/hda): go.img on pc with intel-hda, go-uefi.img on q35 with the
# ICH9's (skipped without ovmf), then doom-smoke's recording on intel-hda
# (skipped without make doom); checkwav.py measures each.
HDA_SOUND = -audiodev wav,id=snd0,path=$(1) -device $(2) -device hda-output,audiodev=snd0
# W61-S01, BUG-0345: a controller with nothing on it comes first
HDA_SECOND = -audiodev wav,id=snd0,path=$(1) -device intel-hda,id=cable -device intel-hda,id=board \
	-device hda-output,bus=board.0,audiodev=snd0
HDA_WAV  := $(OUT)/hda-smoke.wav
hda-smoke: $(BUILD)/go.img $(BUILD)/go-uefi.img
	rm -f $(HDA_WAV)
	SMOKE_NAME=sound-hda MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call HDA_SOUND,$(HDA_WAV),intel-hda)" \
		tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/sound-hda.txt 120 tests/smoke/keys/sound.keys
	python3 tests/smoke/checkwav.py $(HDA_WAV) tone
	python3 tests/smoke/checkwav.py $(HDA_WAV) chord 1 440 660
	rm -f $(HDA_WAV)
	SMOKE_NAME=sound-hda-second MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(call HDA_SECOND,$(HDA_WAV))" \
		tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/sound-hda-second.txt 120 tests/smoke/keys/sound-hda-second.keys
	python3 tests/smoke/checkwav.py $(HDA_WAV) tone
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "HDA Q35 SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	rm -f $(HDA_WAV) && SMOKE_NAME=sound-hda-q35 MACHINE=q35 MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) \
		QEMU_EXTRA="$(call HDA_SOUND,$(HDA_WAV),ich9-intel-hda)" \
		tests/smoke/smoke.sh $(BUILD)/go-uefi.img tests/smoke/expect/sound-hda.txt 120 tests/smoke/keys/sound.keys && \
	python3 tests/smoke/checkwav.py $(HDA_WAV) tone && python3 tests/smoke/checkwav.py $(HDA_WAV) chord 1 440 660; fi
	$(MAKE) --no-print-directory hda-smoke-doom
hda-smoke-doom:
	@if [ -f $(BUILD)/doom-root/doom ]; then $(MAKE) --no-print-directory hda-smoke-doom-run; \
	else echo "HDA DOOM SMOKE SKIP (make doom)"; fi
hda-smoke-doom-run: $(BUILD)/go-doom.img $(BUILD)/doom-data.img
	rm -f $(HDA_WAV)
	SMOKE_NAME=doom-hda MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOOM_DRIVE) $(call HDA_SOUND,$(HDA_WAV),intel-hda)" \
		tests/smoke/smoke.sh $(BUILD)/go-doom.img tests/smoke/expect/doom.txt 120 tests/smoke/keys/doom.keys
	python3 tests/smoke/checkwav.py $(HDA_WAV) sounds 4

# W28-S04: restarting. go-busybox.img on pc is restarted five ways in one
# run (the console's reboot, busybox's reboot and reboot -f, then the
# keyboard controller and a triple fault by name; QEMU boots the disk again
# with ALLOW_REBOOT) and powered off by busybox; then go-uefi.img on q35
# through the FADT's reset register and OVMF again (skipped without ovmf).
reboot-smoke: $(BUILD)/go-uefi.img
	@if [ -f $(BUILD)/busybox ]; then $(MAKE) --no-print-directory reboot-smoke-pc; \
	else echo "REBOOT SMOKE SKIP (make busybox)"; fi
	@if [ ! -f "$(OVMF_CODE)" ] || [ ! -f "$(OVMF_VARS)" ]; then echo "REBOOT Q35 SMOKE SKIP (no $(OVMF_CODE): apt install ovmf)"; else \
	ALLOW_REBOOT=1 SMOKE_NAME=reboot-q35 MACHINE=q35 MEM=$(GO_MEM) POWEROFF=acpi $(OVMF_ENV) \
		tests/smoke/smoke.sh $(BUILD)/go-uefi.img tests/smoke/expect/reboot-q35.txt 300 tests/smoke/keys/reboot-q35.keys; fi
reboot-smoke-pc: $(BUILD)/go-busybox.img
	ALLOW_REBOOT=1 MEM=$(GO_MEM) QEMU="$(QEMU)" \
		tests/smoke/smoke.sh $(BUILD)/go-busybox.img tests/smoke/expect/reboot.txt 480 tests/smoke/keys/reboot.keys

# W22-S04: go.img with QEMU's virtio tablet: the driver names it and its
# axes, and a click reaches it as EV_KEY BTN_LEFT. S05: the pointer put on
# exact pixels by absolute steps (QMP): paint's swatch and a drag
# (/dev/input/event2), xhello clicked at (400,200) under Xfbdev (moves
# through /dev/input/mice, xaccel), qtdemo's button and menu (Qt's evdev
# "abs"). The X and Qt halves skip without their disks.
tablet-smoke: $(BUILD)/go.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(TABLET_DEV_INTX)" 		tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/tablet.txt 90 tests/smoke/keys/tablet.keys
	@if [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ]; then 		$(MAKE) --no-print-directory tablet-smoke-x11; else echo "TABLET X11 SKIP (make x11 busybox)"; fi
	@if [ -f $(BUILD)/qt-root/bin/qthello ]; then 		$(MAKE) --no-print-directory tablet-smoke-qt; else echo "TABLET QT SKIP (make qt)"; fi
tablet-smoke-x11: $(BUILD)/go-dev.img $(BUILD)/x11-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE) $(TABLET_DEV)" 		tests/smoke/smoke.sh $(BUILD)/go-dev.img tests/smoke/expect/tablet-x11.txt 180 tests/smoke/keys/tablet-x11.keys
tablet-smoke-qt: $(BUILD)/go.img $(BUILD)/qt-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(QT_DRIVE) $(TABLET_DEV)" 		tests/smoke/smoke.sh $(BUILD)/go.img tests/smoke/expect/tablet-qt.txt 150 tests/smoke/keys/tablet-qt.keys

# W21-S05: a geometry no program hard-codes. VIDEO_ODD is asked of stage2 by
# two images: go-doom's (the console, fbtest, paint, Doom's title) and
# go-dev's with the X disk (Xfbdev and xhello). Screens checked at the edges
# (tests/smoke/expect/fb-odd.screen, fb-x11.screen). Each half skips without
# its downloads, as doom-smoke and x11-smoke do.
VIDEO_ODD ?= 1280x1024x32,5248
$(BUILD)/go-doom-odd.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-doom.tar
	$(MKIMAGE_BOOT) -video $(VIDEO_ODD) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-doom.tar >/dev/null
$(BUILD)/go-dev-odd.img: $(BOOT_PARTS) $(BUILD)/kernel.elf $(BUILD)/initrd-dev.tar
	$(MKIMAGE_BOOT) -video $(VIDEO_ODD) -payload kernel=$(BUILD)/kernel.elf -payload initrd=$(BUILD)/initrd-dev.tar >/dev/null
fb-smoke:
	@if [ -f $(BUILD)/doom-root/doom ]; then $(MAKE) --no-print-directory fb-smoke-doom; \
	else echo "FB SMOKE SKIP doom half (make doom)"; fi
	@if [ -f $(BUILD)/x11-root/bin/Xorg ] && [ -f $(BUILD)/busybox ] && [ -f $(BUILD)/ports-root/bin/lua ]; then \
		$(MAKE) --no-print-directory fb-smoke-x11; else echo "FB SMOKE SKIP X half (make x11 busybox ports)"; fi
fb-smoke-doom: $(BUILD)/go-doom-odd.img $(BUILD)/doom-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(DOOM_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-doom-odd.img tests/smoke/expect/fb-odd.txt 180 tests/smoke/keys/fb-odd.keys
fb-smoke-x11: $(BUILD)/go-dev-odd.img $(BUILD)/x11-data.img
	MEM=$(GO_MEM) QEMU="$(QEMU)" QEMU_EXTRA="$(X11_DRIVE)" tests/smoke/smoke.sh $(BUILD)/go-dev-odd.img tests/smoke/expect/fb-x11.txt 180 tests/smoke/keys/fb-x11.keys

# W20-S04: the machine's ACPI tables on four CPUs, and a real power-off
# (ACPI S5, with no debug-exit device: QEMU must turn itself off).
acpi-smoke: $(BUILD)/disk.img
	@mkdir -p $(OUT)/acpi && cp $(BUILD)/disk.img $(OUT)/acpi/disk.img
	SMP=4 QEMU="$(QEMU)" tests/smoke/smoke.sh $(OUT)/acpi/disk.img tests/smoke/expect/acpi-smp.txt
poweroff-smoke: $(BUILD)/go.img
	QEMU="$(QEMU)" QEMU_CPU="$(QEMU_CPU)" MEM=$(GO_MEM) python3 tests/smoke/poweroff.py $(BUILD)/go.img 90

fat-interop: $(BUILD)/data.img
	GO="$(GO)" tests/regression/fat_interop.sh $(BUILD)

# kernel/fs/ext2 against volumes e2fsprogs made (W19-S01); skips without e2fsprogs.
ext2-interop:
	GO="$(GO)" tests/regression/ext2_interop.sh

# kernel/fs/ext2 against ext3 and ext4 volumes Linux's driver filled (W57-S01).
ext4-interop:
	GO="$(GO)" tests/regression/ext4_interop.sh $(BUILD)

# kernel/fs/exfat against exfatprogs and Linux's driver, both ways (W56-S03);
# skips without exfatprogs.
exfat-interop:
	GO="$(GO)" tests/regression/exfat_interop.sh $(BUILD)
# kernel/fs/ntfs against mkntfs, ntfscp, Linux's drivers and a volume Windows
# made (W56-S04); says which of them it did without.
ntfs-interop:
	GO="$(GO)" tests/regression/ntfs_interop.sh $(BUILD)

sizes: $(BUILD)/stage1.bin $(BUILD)/stage2.bin $(BUILD)/loader.bin $(BUILD)/nucleus.disk.elf
	@scripts/sizes.sh $(BUILD)

$(BUILD) $(BUILD)/loader $(BUILD)/nucleus $(BUILD)/user:
	mkdir -p $@

# The site's screenshot gallery: docs/gallery from the smoke tests' latest
# build/screen-*.ppm (scripts/screens_to_gallery.py; commit what changes).
gallery:
	python3 scripts/screens_to_gallery.py

docs-check:
	cd tools/doccheck && npm install --silent && node check.mjs $(addprefix ../../,$(shell find . -name '*.md' -not -path '*/node_modules/*' -not -path './build/*'))

# The documentation website (docs/06-guides/PUBLISHING_THE_SITE.md): every
# Markdown file, the plan's progress and the source tree, in build/site.
site:
	cd tools/site && npm install --silent && node build.mjs ../../$(BUILD)/site && node check-links.mjs ../../$(BUILD)/site

clean:
	rm -rf $(BUILD)
