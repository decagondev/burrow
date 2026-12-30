# Burrow's manual: how a page is written

The pages in `man2` to `man8` are Burrow's own; `scripts/mkroot.py` puts them on every root disk, where `man` reads them (W58, [WAVE-58-manual.md](../04-plan/waves/WAVE-58-manual.md)). They are in `mdoc(7)`; `man 7 mdoc` on Burrow explains it.

**A new system call needs a page.** `kernel/proc`'s `TestManualHasEveryCall` fails without one. Start it with `python3 scripts/man-skeleton.py <call>...` (Linux or WSL), which fills in the names and quotes `POSIX_COVERAGE.md` in comments; replace each TODO, and remove the quotes.

- **Say what Burrow does, from the handler's code.** Which flags it takes, which errors it gives and when. Not from memory, and not from Linux's page.
- **Short.** Someone reads it in a terminal while writing a program. One example if the call is hard to use without one, and then one that compiles.
- **How it differs from Linux** goes under STANDARDS, the only section that may say "Linux" (else `linux-allowed.txt` needs a line with the reason). If nothing differs, say "As on Linux."
- **HISTORY** is one line: `In Burrow since W12.`
- **BUGS** says what it should do and does not.
- Sections stand in `mdoc`'s order: NAME, SYNOPSIS, DESCRIPTION, RETURN VALUES, FILES, EXAMPLES, ERRORS, SEE ALSO, STANDARDS, HISTORY, BUGS.
- Text taken from someone else's page keeps its notice at the top of the file, and an AUTHORS section says so.

**Devices, settings and programs too** (W58-S06): a device the kernel registers, a karg, a console command, a setting of `svc`, `auditshipd` or `/etc/net.conf`, and each program of our own must be in a page. `scripts/man-lint.py` finds them in the source (`TOLD`, `OWN`) and names what no page mentions.

`make man-lint` checks the form and compiles each page's example; `build/man/bin/mandoc docs/man/man2/pledge.2 | less` shows a page on the host after `make man`.
