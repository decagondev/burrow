# Boot Protocol

The exact contracts between boot components. If code and this document disagree, the code is wrong *or* this document is stale: fix one of them in the same commit and add a DEVLOG line.

## 1. Disk layout

| LBA | Sectors | Contents | Written by |
|---|---|---|---|
| 0 | 1 | stage1 (MBR), ends `0x55 0xAA` | `mkimage` from `build/stage1.bin` |
| 1 | 1 | manifest (`BRWMNFST`) | `mkimage` |
| 2 | 32 | stage2 slot (16 KiB, zero padded) | `mkimage` from `build/stage2.bin` |
| 34.. | n | payloads in `-payload` order: `loader`, later `nucleus`, `kernel`, `initrd` | `mkimage` |

The image is padded to at least 4 MiB. Inspect any image with `build/mkimage -inspect build/disk.img`. This is the BIOS images' layout; the UEFI images are GPT disks (§8).

## 2. Manifest (LBA 1)

Defined in `include/burrow/manifest.h`, mirrored in `boot/boot_abi.inc` and `tools/mkimage/manifest.go`.

| Offset | Size | Field | Notes |
|---|---|---|---|
| 0 | 8 | magic | ASCII `BRWMNFST`, no NUL |
| 8 | 2 | version | `1` |
| 10 | 2 | count | 1..11 |
| 12 | 4 | reserved | 0 |
| 16 + 40*i | 40 | entry i | see below |

Entry: `name[16]` (NUL padded, must end in NUL), `lba u32`, `sectors u32`, `size_bytes u64`, `crc32 u32` (IEEE, same as Go `hash/crc32.ChecksumIEEE`), `flags u32` (0).

Validation rules (`loader/manifest.c`, unit-tested): magic, version, count range, name terminated, `sectors*512 >= size_bytes`, every non-stage2 entry starts at LBA >= 34.

**The `video` payload (W21-S01).** `mkimage -video WxHxB[,pitch]` adds a 16-byte payload named `video`, `struct video_request` in `manifest.h` (mirrored by `VR_*` in `boot_abi.inc` and `tools/mkimage/video.go`): magic `VIDR` at 0, width u16 at 4, height u16 at 6, bpp u8 at 8, three reserved bytes, pitch_bytes u32 at 12 (0 = the mode's own scanline). stage2 reads it, as its last real-mode step, and sets a VBE mode: 4F00 for the mode list (`VBE2` in), 4F01 for each mode until one is linear (attributes bits 0, 4 and 7), direct colour (memory model 6) and of the requested width, height and depth, 4F02 with bit 14 (linear) to set it, then 4F06 BL=2 for a requested pitch, keeping what the card answers (it may round: 1700 bytes at 800x600x16 became 1696). It prints `[stage2] vbe: WxHxB pitch P at BASE (mode 0xM)`, or `[stage2] vbe: no WxHxB mode` and sets nothing; both go to COM1 only, because after 4F02 the BIOS teletype has no text mode to write to. Its scratch is at 0xC000-0xC5FF (MEMORY_MAP.md); the chosen ModeInfoBlock stays at 0xC200 for boot_info (S02). The loader reads `video` like any payload, so it also arrives as a 16-byte boot module. The Go images ask for 1024x768x32 (`VIDEO ?=` in the Makefile); `disk.img` and the ktest images ask for nothing.

## 3. `struct boot_info` (physical 0x1000)

On the BIOS path always at 0x1000; the UEFI loader puts the same two-page block (the module table at +0x100, the E820 records at +0x1000) elsewhere when the firmware keeps 0x1000 (BUG-0072), so the nucleus takes `boot_info` from `RDI` and checks only that it is a page-aligned physmap address below 4 GiB.

Defined in `include/burrow/boot_info.h` with `_Static_assert` offsets.

| Offset | Field | Filled by | Meaning |
|---|---|---|---|
| 0x00 | magic u64 | stage2 | `"BOOTINFO"` little-endian |
| 0x08 | version u32 | stage2, loader | 2 from stage2; the loader sets 4 just before the nucleus hand-off (3 before W26-S02; 1 and 2 before W21-S02) |
| 0x0C | size u32 | stage2 | 0x80 |
| 0x10 | boot_drive u32 | stage2 | BIOS DL, e.g. 0x80 |
| 0x14 | e820_count u32 | stage2 | entries at e820_addr |
| 0x18 | e820_addr u64 | stage2 | 0x2000 |
| 0x20 | manifest_addr u64 | stage2 | 0x0600 |
| 0x28 | loader_base u64 | stage2 | 0x10000 |
| 0x30 | fb_addr u64 | stage2 (W21-S02) | the VBE mode's linear framebuffer (physical), 0 = none |
| 0x38..0x44 | fb_width, fb_height, fb_pitch (bytes per scanline, as the card accepted it), fb_bpp, u32 each | stage2 (W21-S02) | |
| 0x48 | physmap_base u64 | loader (v2) | virtual address of physical 0 (`0xFFFF800000000000`) |
| 0x50 | modules_addr u64 | loader (v2) | physical address of `struct boot_module[]` (`0x1100`) |
| 0x58 | module_count u32 | loader (v2) | valid entries, at most 16 |
| 0x5C | reserved0 u32 | â€” | 0 |
| 0x60..0x65 | fb_red_size, fb_red_pos, fb_green_size, fb_green_pos, fb_blue_size, fb_blue_pos, u8 each | stage2 (v3) | the colour fields, in the ModeInfoBlock's order |
| 0x66 | fb_source u8 | stage2, nucleus | 0 none, 1 VBE, 2 GOP (the UEFI loader, W26-S04); the nucleus clears it when the descriptor fails `nucleus/fbdesc.c`'s check |
| 0x67 | fb_reserved u8 | â€” | 0 |
| 0x68 | rsdp_addr u64 | loader (v4, W26-S02) | the ACPI RSDP UEFI firmware named in its configuration table (physical); 0 on the BIOS path, where the nucleus scans the EBDA and 0xE0000-0xFFFFF |
| 0x70 | reserved[2] | â€” | grow here, bump version |

`struct boot_module` (32 bytes): `name[16]` (NUL padded), `phys_start u64`, `size_bytes u64`, both 4 KiB multiples. The loader reports: one module per manifest payload that is not a boot stage (e.g. `ktest`; `kernel` = the Go kernel ELF; `kargs` = a text file whose whitespace-separated words the nucleus appends to the Go kernel's `argv` (W7); `initrd` = a ustar archive the Go kernel mounts at `/` (W8)), read into fresh frames and CRC-checked, with `size_bytes` = the exact payload size; then `nucleus` (the loaded segments at 1 MiB) and `loader-frames` (every frame `loader/palloc.c` handed out, which includes the payload modules' frames and the page tables now in CR3). The nucleus must treat both as in use. All addresses inside boot_info stay **physical**; the nucleus reaches them through `physmap_base + addr`.

**Versioning rule:** add fields only into `reserved`; bump `BOOTINFO_VERSION`; the consumer rejects versions it does not know. Stage2 writes version 2 (`BOOTINFO_VERSION_STAGE2`; the loader's fields zero; the framebuffer filled if it set a VBE mode); the loader checks for 2, fills its fields and writes 3 (`BOOTINFO_VERSION`). The nucleus and `kernel/bootinfo` accept only 3. W21-S02 bumped both (from 1 and 2) when the framebuffer fields began to carry data, so an image mixing old and new stages stops at the loader's check; the markers became `[loader] boot_info v3 ok` and `[nucleus] boot_info v3 ok`. W26-S02 bumped the loader's to 4 for `rsdp_addr` (stage2 still writes 2); the markers are `v4 ok` and `kernel/bootinfo` accepts only 4.

**The UEFI path (W26).** UEFI firmware runs `\EFI\BOOT\BOOTX64.EFI` from the GPT disk's EFI system partition (`BURROWBOOT`; `mkimage -esp-dir`, `kernel/cmd/mkfat`, `mkimage -gpt`). The UEFI loader (`loader/efi/`) fills the same `struct boot_info` stage2 fills, from the firmware: it claims the nucleus's fixed pages with `AllocatePages(AllocateAddress)` (0x1000-0x2FFF for `boot_info`, the modules and the E820 records; 0x8000 for the APs' trampoline; 1-4 MiB for the nucleus) and stops with `[efi] PANIC: the firmware owns ...` if one is taken (OVMF leaves all three free); turns `GetMemoryMap`'s descriptors into E820 records at 0x2000 (`loader/efi/efimap.c`: loader and boot-services memory usable, runtime services, MMIO and unknown types reserved, ACPI reclaim `E820_ACPI`, NVS `E820_NVS`; sorted, neighbours merged: OVMF's 126 descriptors become 20 records on 128 MiB); takes the RSDP from the configuration table (ACPI 2.0's GUID first, the signature checked) for `rsdp_addr`; and reads `burrow/manifest` (the BIOS disk's record) and each payload it lists from `burrow/<name>` into pages below 1 GiB, refusing a size or CRC that differs (`[efi] PANIC: <name> CRC mismatch`, REG-0010). Then (W26-S03) the BIOS loader's back half, shared as `loader/handoff.c`: the nucleus's segments into 1-4 MiB, page tables from one block of the firmware's pages below 1 GiB (reported as `loader-frames`), the identity map widened by the loader's own pages when the firmware put it above 1 GiB (OVMF does with 2 GiB of RAM or more), boot_info v4 with the payloads as modules where the firmware's pages hold them (`manifest_addr` is 0; `loader_base` is the image base). Last, `ExitBootServices` with the key of a map read into a buffer taken beforehand and converted silently (one more try on `EFI_INVALID_PARAMETER`), `cli`, the final map rewritten at 0x2000 (the physmap's size must not change), and the same jump as the BIOS path. The nucleus takes the RSDP from `rsdp_addr` when it checks out (`[nucleus] acpi: rsdp from boot_info at ...`), else scans.

**The screen from GOP (W26-S04).** Before leaving the boot services the UEFI loader finds the graphics output protocol (`loader/efi/gop.c`), sets the first mode with the `video` payload's width and height if the image has one (OVMF on QEMU's VGA offers 1024x768 as mode 7; without a payload the firmware's mode stays, 1280x800), and writes the framebuffer fields with `fb_source` 2 (GOP): base and size from the mode, the pitch as pixels per scan line times the pixel's bytes, the colour fields from the pixel format (`loader/efi/gopmode.c`, pure: RGB and BGR with 8 reserved bits are 32 bpp, a bit mask gives contiguous fields of at most 8 bits and 15, 16, 24 or 32 bpp; a blit-only mode, or masks boot_info cannot say, leave `fb_source` 0 and the Go kernel sets a DISPI mode). The nucleus checks it as it checks VBE's and names it (`(gop; ...)`); the Go kernel's display takes it as the firmware's mode (`(pitch P, gop)`). A video payload's bpp and padded pitch are stage2's to honour: GOP's pixels are what the mode says.

**The monitor's own size (W51-S02).** `mkimage -video native` writes a request of width and height 0 (bpp 32), for UEFI images only: mkimage refuses it for a BIOS image, as stage2's VBE has no such mode. The UEFI loader then asks `EFI_EDID_ACTIVE_PROTOCOL`, else `EFI_EDID_DISCOVERED_PROTOCOL`, for the monitor's EDID and reads the first detailed timing's active size from a base block whose header and checksum are good (`loader/efi/edid.c`, pure), and sets the GOP mode of that size through the same search as a fixed request. Without an EDID, or with no mode of that size, the firmware's mode stays (`[efi] screen: native: ...`): real firmware sets the panel's own size for its logo, and OVMF, which installs no EDID protocol, sets the preferred size of QEMU's VGA EDID (`-device VGA,edid=on,xres=,yres=`; 1280x800 without it). The sticks for real PCs ask for it (`VIDEO_STICK ?= native`: `burrow-initrd-usb.img`, `go-all-uefi.img` behind `usb-all` and `usb-mine`); every other image keeps `VIDEO`.

**Lines on the screen before the Go console (W26-S04).** A real PC rarely has a serial port, so once GOP has set a mode the UEFI loader and the nucleus draw every line they print on the framebuffer as well as COM1, in the Go console's 5x8 font (`common/font5x8.c`, checked against `kernel/gfx/font.go` by `TestCFontMatchesGo`), scaled 2x from 800 pixels wide and 3x from 1600, light grey on black (`common/fbcon.c`; cells by `common/textgrid.c`: no scrolling, a new line clears its row and the next, the bottom wraps to the top). The lines printed before a screen exists are kept (3 KiB) and drawn first. The nucleus maps the framebuffer write-combining after `pat_init` (as the Go kernel maps it later), stops drawing at `BURROW:NUCLEUS:OK` (`[nucleus] screen: handed to the Go kernel`), and draws again from a panic or a fatal trap on. The BIOS path's VBE screen is left to the Go kernel, as before.

**What OVMF leaves behind** (`[efi] machine: ...`, audited in W26-S03): CR0 `0x80010033` (PG, WP, NE, ET, MP, PE), CR4 `0x668` (OSXMMEXCPT, OSFXSR, MCE, PAE, DE), EFER `0xD00` (NXE, LMA, LME), the local APIC enabled in xAPIC mode at 0xFEE00000 (`IA32_APIC_BASE` `0xFEE00900`), both 8259s masked; the other CPUs parked by the firmware, woken by INIT-SIPI-SIPI as on SeaBIOS. The nucleus sets every one of these itself (its GDT and IDT, CR0.WP, CR4's bits, the 8259's ICWs and masks, the LAPIC's SVR and LINT0, the PIT for calibration), so none of it needed a change.

**The framebuffer.** The nucleus checks the descriptor before anything uses it (`fb_desc_from_bootinfo`, host-tested: a page-aligned base below 2^46, sides of 1..16384 pixels and at most 256 MiB in all, 15/16/24/32 bpp, a pitch of at least a row, three non-empty colour fields inside the pixel and apart) and prints `[nucleus] framebuffer WxHxB pitch P at BASE (vbe; red S@P green S@P blue S@P)` (`gop` for the UEFI loader's), `[nucleus] framebuffer: none (dispi fallback)`, or `[nucleus] framebuffer: refused, <why> (dispi fallback)`, clearing `fb_source` so the Go kernel never trusts a refused one.

## 4. Register hand-offs

| From | To | Mode | Registers | Stack |
|---|---|---|---|---|
| BIOS | stage1 | real 16 | `DL` = boot drive | BIOS's |
| stage1 | stage2 | real 16 | `DL` = boot drive | `0x7C00` |
| stage2 | loader | long 64 | `RDI` = &boot_info (SysV arg 1), interrupts OFF | `0x80000`, aligned per SysV at the call |
| loader | nucleus (W4) | long 64 | `RDI` = &boot_info v2 (physmap-relative address) | nucleus boot stack |
| UEFI firmware | `BOOTX64.EFI` (W26) | long 64, the firmware's paging | `RCX` = image handle, `RDX` = system table (Microsoft x64) | the firmware's |
| `BOOTX64.EFI` | nucleus (W26-S03) | long 64, after `ExitBootServices`, interrupts OFF | `RDI` = &boot_info v4 (physmap-relative), as from the BIOS loader | nucleus boot stack |
| nucleus | Go kernel (W6) | long 64, ring 0 | Linux process entry: `RSP` -> argc/argv/envp/auxv, `RDX` = 0 | built by `go_initial_stack.c` |

## 5. Failure codes

Every stage prints a one-letter code on COM1 and the screen (real mode only), then writes `0x11` to port `0xF4` (QEMU exits with status 35 in the harness; no-op on real hardware) and halts.

| Stage | Code | Meaning | First thing to check |
|---|---|---|---|
| stage1 | `X` | no INT 13h extensions | very old BIOS / wrong QEMU drive type |
| stage1 | `R` | reading stage2 failed | image too small, wrong `if=` |
| stage1 | `M` | stage2 magic `S2` missing | image built without stage2 |
| stage2 | `A` | A20 could not be enabled | try another machine type |
| stage2 | `E` | E820 unsupported / empty | BIOS bug |
| stage2 | `R` | disk read failed | manifest LBAs vs image size |
| stage2 | `F` | manifest magic wrong | mkimage version mismatch |
| stage2 | `L` | no `loader` entry | `-payload loader=` missing |
| stage2 | `B` | loader > 256 KiB | raise `LOADER_MAX_SECT` and the memory map |
| stage2 | `C` | CPU lacks long mode | use `-cpu qemu64` |
| stage2 | `K` | loader CRC mismatch | corrupted image / chunked read bug (REG-0001) |
| stage2 | `V` | the `video` payload is corrupt, or VBE would not set a mode it listed (W21) | rebuild with `mkimage -video`; another VGA device |
| loader | `PANIC: <text>` | see the message | `build/smoke-*.log` |
| UEFI loader | `[efi] the firmware keeps A-B (<what>):` and its descriptors, then `[efi] PANIC: a fixed address is taken` | the trampoline or the nucleus's window is held by something other than boot-services memory (BUG-0072); `boot_info` moves by itself (`[efi] boot_info moved to ...`) | report the firmware and the descriptors |
| UEFI loader | `[efi] PANIC: <name> CRC mismatch` | a payload file differs from `burrow/manifest` (REG-0010) | rebuild the image; the stick was written whole |
| UEFI loader | `[efi] PANIC: <call> (status S)` | a firmware call failed (`GetMemoryMap`, `ExitBootServices`, `OpenVolume`, ...) | the status is EFI's (high bit set: an error) |
| nucleus | `[nucleus] PANIC: <text>` | see the message | boot_info v2 fields; `make debug` + `add-symbol-file build/nucleus.elf` |

## 6. Serial markers

Markers are the test interface of the boot chain. Format: `[component] message`, and the final success line `BURROW:<STAGE>:OK`. Markers are append-only: once a smoke expect-file lists a marker, changing its text is a breaking change requiring a DEVLOG entry. Current ordered lists: `tests/smoke/expect/boot_to_loader.txt` and `boot_to_nucleus.txt`; `make smoke` checks every expect file against the same boot. The UEFI path's are `boot_to_efi.txt` (the UEFI loader to `BURROW:NUCLEUS:OK`) and `boot_to_go_uefi.txt`.

## 7. Nucleus GDT and TSS (W5)

The nucleus replaces stage2's GDT first thing (`nucleus/gdt.c`). The order is dictated by `SYSCALL`/`SYSRET`: `STAR[47:32] = 0x08` gives kernel CS 0x08 / SS 0x10; `STAR[63:48] = 0x18` makes `SYSRET` (64-bit) load CS = 0x18 + 16 = 0x28 and SS = 0x18 + 8 = 0x20, both with RPL 3.

| Selector | Descriptor | Notes |
|---|---|---|
| 0x00 | null | |
| 0x08 | kernel code, 64-bit, DPL 0 | `SEL_KCODE` |
| 0x10 | kernel data, DPL 0 | `SEL_KDATA`; DS/ES/SS |
| 0x18 | null placeholder | only fixes the SYSRET base (32-bit user code would go here) |
| 0x20 | user data, DPL 3 | used as 0x23 |
| 0x28 | user code, 64-bit, DPL 3 | used as 0x2B |
| 0x30 | 64-bit TSS (16 bytes) | `SEL_TSS`, loaded with `ltr` |

TSS: `RSP0` is the current thread's kernel stack top (ring 3 â†’ 0, W9). IST1 = every vector except #DF and NMI; IST2 = #DF; IST3 = NMI; 16 KiB each. FS and GS selectors are 0: their bases come from `FS_BASE`/`GS_BASE` MSRs.

## 8. The UEFI path (W26)

UEFI firmware boots a GPT disk, not the manifest disk of §1 ([ADR-0013](../03-decisions/ADR-0013-uefi-loader.md); `tools/mkimage/gpt.go`, `esp.go`, `pe.go`):

| LBA | Contents | Written by |
|---|---|---|
| 0 | protective MBR: one partition of type `0xEE` over the disk, no boot code | `mkimage -gpt` |
| 1 | GPT header (its CRC and the table's) | `mkimage -gpt` |
| 2..33 | 128 partition entries of 128 bytes | `mkimage -gpt` |
| 2048.. | partition 1, the EFI system partition: a FAT32 volume labelled `BURROWBOOT` (34 MiB at least) | `kernel/cmd/mkfat` from `mkimage -esp-dir` |
| next MiB.. | partitions 2.. (W26-S05, `mkimage -gpt -part name=path`): data volumes as Linux file system data (`0FC63DAF-8483-4772-8E79-3D69D8477DE4`), each at the next MiB | `mkimage -gpt` |
| last 33 | the backup table and header | `mkimage -gpt` |

GUIDs come from the partitions' bytes, so the same inputs give the same disk. The boot partition holds `EFI/BOOT/BOOTX64.EFI` (the loader, a PE32+ with base relocations: `mkimage -efi-app` turns the static-PIE ELF into it), `burrow/manifest` (the §2 record with the BIOS layout's LBAs, which nobody uses, and every payload's CRC) and `burrow/<name>` for each payload.

What the UEFI loader does, in order, and the markers it prints (`boot_to_efi.txt`), with the details in §3's notes: checks its relocations (`[efi] relocations ok`, `BURROW:EFI:OK`); claims the fixed pages (`[efi] claimed ...`); reads the memory map into E820 records and finds the RSDP (`[efi] memory map ok`, `[efi] acpi rsdp at ...`); reads the manifest and each payload with its CRC (`[efi] manifest ok`, `[efi] <name> image crc ok`, `[efi] payloads ok`); sets GOP's mode (`[efi] screen: gop mode ...`); hands the payloads to `loader/handoff.c` (`[efi] nucleus loaded`, `[efi] page tables ok`, `[efi] boot_info v4 ok`); leaves the boot services (`[efi] leaving boot services`, `[efi] boot services exited`); prints the machine's state as the firmware left it (`[efi] machine: cr0=... cr4=... efer=... apic_base=... pic masks=...`) and jumps (`[efi] jumping to nucleus`). The nucleus's markers are the BIOS path's, with `[nucleus] acpi: rsdp from boot_info at ...` and, with a GOP screen, `[nucleus] screen: text on the gop framebuffer` and `[nucleus] screen: handed to the Go kernel`.

The Go kernel tells the two boot disks apart (`kernel/cmd/kernel/disks.go`): `hda` with a manifest in sector 1 is a BIOS boot disk; `hda` with a GPT and an EFI system partition is a UEFI one, its FAT volume named and never mounted (`[block] INFO: hda: GPT, boot partition "BURROWBOOT" (FAT32, LBA ...; not mounted)`), whose other partitions are mounted by label like separate disks, as `hda2`.. (`bootparts.go`), before the other disks.
