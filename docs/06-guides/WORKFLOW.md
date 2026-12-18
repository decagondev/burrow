# Working a Slice (manual, no AI required)

```mermaid
flowchart LR
    A["Pick next slice<br/>waves/WAVE-NN"] --> B["Read: slice, story,<br/>linked contract docs"]
    B --> C["Write the test first<br/>marker / unit / regression"]
    C --> D["Write the code<br/>small steps, build often"]
    D --> E{"make test"}
    E -- red --> F["Debug<br/>DEBUGGING.md"]
    F --> G["Log BUG-NNNN"]
    G --> D
    E -- green --> H["DEVLOG line,<br/>docs touched?"]
    H --> I["Commit: W4-S03 ..."]
    I --> A
```

## A session, step by step

1. `git pull && make clean test` — start from green.
2. Open the wave file; mark the slice `[~]`; move its card to In progress (`python scripts/board-sync.py --start Wnn-Snn`).
3. Re-read any contract the slice touches (BOOT_PROTOCOL, MEMORY_MAP, ABI).
4. Write the test or marker first; run it and **see it fail**.
5. Implement in the smallest steps you can build. Run `make` after each.
6. `make test`. Red? Use the debugging guide. Every surprise → BUGS entry.
7. Update docs and the DEVLOG; mark the slice `[x]`.
8. Commit with the slice ID, then close the card (`python scripts/board-sync.py --done Wnn-Snn`).

## Using an assistant (Claude Code, Codex, ...) safely
Optional. Give it exactly one slice file plus the contract docs it touches; ask for code *and* the test; run `make test` yourself; read every line before committing. The plan is written so a human can do every step without one.

## The board

The private GitHub project "Burrow" (https://github.com/users/decagondev/projects/19) mirrors the plan: epics (`[E32]`) own features (`[E32.F02]`), which own slices (`W51-S05`); bugs (`BUG-0223`) stand alone; each wave is a milestone. Statuses: Todo, Blocked, In progress, In review, Done. The docs stay the source of truth; the board is generated from them.

- New wave, slices or bugs written in the docs: `python scripts/board-sync.py --apply` creates the issues, links them and adds the cards (safe to repeat; `--only W52` limits it; with no `--apply` it only reports). State is kept in `build/board-state.json` (rebuilt from GitHub if lost).
- Several agents or machines: pick a Todo card, assign it, `--start` it, branch `<issue number>-<name>`, commit `Wnn-Snn: ...`, open a PR with a standalone `Closes #<number>`, move to In review, merge, `--done`. Blocked means a named dependency, written on the issue.
- Commits, PRs, issues and comments describe only the change: no tool, author or assistant attribution of any kind. The script refuses text that mentions one.
