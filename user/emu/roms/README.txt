Your own ROMs for Burrow's emulators
====================================

Burrow ships no ROM it may not give away. Some machines need one anyway:
put ROMs you legally own here, and Burrow finds them on the USERROMS disk
at /opt/roms.

  pc/                        86Box's ROM set, in its own layout (`make
                             pc-roms` fetches 86Box's release of it): the
                             machines' BIOSes and pc/video/vga/ibm_vga.bin,
                             IBM's VGA BIOS, which every machine's VGA needs
                             (86box-run xi8088, ibmxt, pc1640, ibmat, 386dx,
                             486, pentium)
  disks/tinyos-hdd.img       a hard disk image of your own, for 86box-run
                             tinyos (Deca-Tiny-OS on the Pentium)
  nvr/<machine>/             each 86Box machine's CMOS, kept here by
                             86box-run so BIOS setup lasts like a real
                             board's battery (made on the first run; an
                             empty one makes the BIOS ask for setup: F1 or
                             its setup's defaults, then save)
  amiga/kick13.rom           Kickstart 1.3, for amiberry-run a500-kick13
  amiga/kick205.rom          Kickstart 2.05, for amiberry-run a600-kick205
  amiga/kick31.rom           Kickstart 3.1, for amiberry-run a1200-kick31
  amiga/kick35.rom           Kickstart 3.x, for amiberry-run a4000t-kick35

The pc/ folder follows 86Box's own ROM layout: anything 86Box looks for
under roms/ goes under pc/. The Kickstarts must be plain ROM
images (not Cloanto's encrypted ones without their rom.key).

On the build machine this folder is $(USER_ROMS), by default
~/.cache/burrow-emu/roms; `make user-roms` makes it with this file, and
build/user-roms.img (the USERROMS disk) is made from it. The tests that
need these ROMs skip when they are missing. Nothing here is ever copied
into Burrow's repository or the images it publishes.
