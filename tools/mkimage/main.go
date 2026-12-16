// mkimage assembles the Burrow boot disk.
//
//	mkimage -o build/disk.img -stage1 build/stage1.bin -stage2 build/stage2.bin \
//	        -payload loader=build/loader.bin [-payload kernel=build/kernel.elf ...] [-video 1024x768x32]
//	mkimage -inspect build/disk.img
//
// W26 (UEFI): -efi-app loader.elf -o BOOTX64.EFI makes the EFI application,
// -esp-dir dir -efi BOOTX64.EFI -payload ... writes the boot partition's
// files, and -gpt esp.img -o disk.img wraps the FAT32 partition in a GPT disk.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type payloadFlags []string

func (p *payloadFlags) String() string     { return strings.Join(*p, ",") }
func (p *payloadFlags) Set(v string) error { *p = append(*p, v); return nil }

func main() {
	out := flag.String("o", "", "output disk image")
	s1 := flag.String("stage1", "", "stage1 binary (512 bytes)")
	s2 := flag.String("stage2", "", "stage2 binary (<= 16 KiB)")
	minMiB := flag.Int("min-mib", 4, "pad image to at least this many MiB")
	inspect := flag.String("inspect", "", "print the manifest of an existing image and exit")
	video := flag.String("video", "", "WxHxB[,pitch]: a \"video\" payload asking stage2 for that VBE mode (W21-S01); native: the monitor's own size, UEFI images only (W51-S02)")
	efiApp := flag.String("efi-app", "", "W26: a static-PIE ELF to write as the PE32+ EFI application -o")
	espDir := flag.String("esp-dir", "", "W26: write the boot partition's files (the -efi loader, the manifest, the payloads) into this directory")
	efi := flag.String("efi", "", "W26: the EFI application -esp-dir puts at "+ESPLoaderPath)
	gpt := flag.String("gpt", "", "W26: a FAT32 partition image to wrap in a GPT disk -o as its EFI system partition")
	var payloads, parts payloadFlags
	flag.Var(&payloads, "payload", "name=path (repeatable, order = disk order)")
	flag.Var(&parts, "part", "W26-S05: name=path, a data volume -gpt puts after the EFI system partition (repeatable)")
	flag.Parse()

	switch {
	case *inspect != "":
		if err := doInspect(*inspect); err != nil {
			fail(err)
		}
		return
	case *efiApp != "" && *out != "":
		writeOut(*out, must(ELFToPE(mustRead(*efiApp))))
		return
	case *gpt != "" && *out != "":
		writeOut(*out, must(BuildGPT(mustRead(*gpt), readParts(parts)...)))
		return
	case *espDir != "" && *efi != "":
		if err := writeESP(*espDir, mustRead(*efi), readPayloads(payloads, *video)); err != nil {
			fail(err)
		}
		return
	}
	if *out == "" || *s1 == "" || *s2 == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *video == VideoNative {
		fail(fmt.Errorf("-video native is for UEFI images (-esp-dir): stage2's VBE has no such mode"))
	}
	stage1 := mustRead(*s1)
	stage2 := mustRead(*s2)
	img, m, err := BuildImage(stage1, stage2, readPayloads(payloads, *video), *minMiB<<20)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*out, img, 0o644); err != nil {
		fail(err)
	}
	printManifest(m)
	fmt.Printf("wrote %s (%d bytes)\n", *out, len(img))
}

// readParts reads each -part name=path.
func readParts(specs []string) []GPTPart {
	var out []GPTPart
	for _, s := range specs {
		name, path, ok := strings.Cut(s, "=")
		if !ok {
			fail(fmt.Errorf("-part %q: want name=path", s))
		}
		out = append(out, GPTPart{name, mustRead(path)})
	}
	return out
}

// readPayloads reads each -payload name=path, then adds the -video request.
func readPayloads(specs []string, video string) []Payload {
	var ps []Payload
	for _, spec := range specs {
		name, path, ok := strings.Cut(spec, "=")
		if !ok {
			fail(fmt.Errorf("bad -payload %q, want name=path", spec))
		}
		ps = append(ps, Payload{Name: name, Data: mustRead(path)})
	}
	if video != "" {
		v, err := ParseVideo(video)
		if err != nil {
			fail(err)
		}
		b, _ := v.MarshalBinary()
		ps = append(ps, Payload{Name: VideoPayloadName, Data: b})
	}
	return ps
}

// writeESP replaces dir with the boot partition's files (esp.go).
func writeESP(dir string, efiApp []byte, ps []Payload) error {
	files, m, err := ESPFiles(efiApp, ps)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
	printManifest(m)
	return nil
}

func writeOut(path string, b []byte) {
	if err := os.WriteFile(path, b, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, len(b))
}

func must(b []byte, err error) []byte {
	if err != nil {
		fail(err)
	}
	return b
}

func doInspect(path string) error {
	b := mustRead(path)
	if len(b) < 2*SectorSize {
		return fmt.Errorf("%s too small", path)
	}
	var m Manifest
	if err := m.UnmarshalBinary(b[SectorSize : 2*SectorSize]); err != nil {
		return err
	}
	printManifest(m)
	return nil
}

func printManifest(m Manifest) {
	fmt.Printf("%-16s %8s %8s %10s %8s\n", "NAME", "LBA", "SECTORS", "BYTES", "CRC32")
	for _, e := range m.Entries {
		fmt.Printf("%-16s %8d %8d %10d %08x\n", e.Name, e.LBA, e.Sectors, e.SizeBytes, e.CRC32)
	}
}

func mustRead(p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		fail(err)
	}
	return b
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "mkimage:", err)
	os.Exit(1)
}
