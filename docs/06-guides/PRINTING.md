# Printing

Burrow prints to network printers with CUPS 2.4, without drivers: any printer that speaks IPP Everywhere or AirPrint, which is nearly every network printer sold since about 2012. This guide is for whoever prints. The slice is [W56-S07](../04-plan/waves/WAVE-56-everyday-pieces.md).

## 1. Turn it on and add a printer

CUPS is on the EMUDATA disk (`/opt/emu`; built by `make cups` after `make sdl rdp`). Nothing of it runs until root asks:

```sh
printing on
printing add office 192.168.1.20      # its address; or a whole ipp://... or ipps://... address
printing status
printing remove office
printing off
```

The address is in the printer's own network menu, or in your router's list. The first printer added is where `lp` prints. A colour printer prints in colour; `lpadmin -p office -o ColorModel=Gray -o print-color-mode-default=monochrome` makes gray the rule.

It lasts across restarts on an image that boots with `svc` (SANDBOXING.md); on the others it says so and is off after a restart. Queues and jobs are kept on the root disk either way.

## 2. Print

```sh
lp letter.pdf                          # a PDF, a text file, a PNG, JPEG, GIF or TIFF
lp -d office -n 2 -o sides=two-sided-long-edge report.pdf
lp -o page-ranges=2-4 -o fit-to-page report.pdf
dmesg | lp                             # or whatever a program writes
lpstat -t                              # printers and jobs
cancel office-12
```

`http://localhost:631` on Burrow is CUPS's web page: printers, jobs, and, with root's password, their settings.

- **A page's size** is kept where it fits the paper; a larger page is shrunk, a landscape one turned.
- **Text** is set in a typewriter face with fonts for emoji, Chinese, Japanese and Korean.
- **A printer that is switched off** keeps its jobs waiting, and they print when it is back.

### From programs

With printing on, a program's own Print (Ctrl+P) lists the printers, the default one chosen:

- **gedit, geany and the other GTK programs** of the GTK disk, and **qtpad**, which prints in 10 points.
- **Alpine's programs** in `burrow-apk`'s container: LibreOffice, zathura (`:print`), Firefox and the rest. The container sees cupsd's socket whether printing was turned on before or after it was made. One made before W56-S08 does not: make it again with `burrow-apk rm` and `create`, which means adding its packages again.

The paper is the program's choice. gedit starts with A4 and LibreOffice with the document's own size; the print dialog changes it.

## 3. How it works

A PDF goes unchanged to a printer that takes PDF. For any other, and for text and pictures, `burrowtoraster` (`user/cups/burrowtoraster.c`) draws the pages with MuPDF and CUPS's own `rastertopwg` packs them for the printer. That is the only filter of ours; cups-filters is not needed. A small patch corrects how CUPS describes the back sides of two-sided pages (`user/cups/cups-backside.patch`).

GTK and Qt speak to cupsd themselves, through CUPS's client library built without the rest of CUPS (`scripts/libcups.sh`), and send it a PDF. In the container `CUPS_SERVER` names the socket under `/run/host`, which is Burrow's `/run`, read-only.

`cupsd` listens on `/run/cups/cups.sock` and on Burrow's own port 631 only, never on the network. It runs as root with the few capabilities it needs to start filters as the user `lp`, under the docker-default seccomp profile.

## 4. What it does not do

- USB printers, scanning and fax.
- Finding printers by itself (mDNS): give the address.
- PostScript files, several pages on a sheet (`number-up`), and 16-bit, AdobeRGB or CMYK colour.
- Sharing a printer with other machines.

## 5. When it does not print

| What you see | Why |
|---|---|
| `no queue for ipp://...` | the printer is off, at another address, or does not speak IPP; some want `ipp://<address>/ipp/printer` or `ipps://` |
| the job stays, `lpstat -p` says it waits | the printer does not answer; the job goes when it does |
| the printer is `disabled` | a job failed: read `/var/log/cups/error_log`, then `cupsenable office` as root |
| `ColorModel wants colour space ...` | the queue is set to a colour mode Burrow does not draw: choose Gray or RGB |

## 6. How it is tested

`make print-smoke`: the host runs two virtual printers (CUPS's `ippeveprinter`), one that takes PDF and one that takes only raster and prints on both sides. The PDF must arrive byte for byte; the raster's pages are read back (`tests/smoke/pwg.py`) and their coloured squares found by pixel, on fronts, turned backs, copies and page ranges. One printer is switched off and gets its job when it returns. `make print-programs-smoke` prints from the dialogs of gedit, qtpad, Writer and zathura and finds each document's bars and colours on the printer's pages. A real printer is a hand check (REAL_HARDWARE.md).
