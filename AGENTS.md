# Working on ios-fp4

This is the Fairphone 4 fork of ios-sweet. The work happens on branch `fp4`;
`main` tracks upstream (dipa-studio/ios-sweet) unchanged.

- Read `FP4.md` first: status, what has and has not been observed on a real
  phone, and the next action. `NOTES.md` is upstream's history for the Redmi
  Note 10 Pro: useful background, but its hardware facts, addresses and
  approvals are about a different phone.
- Update the handoff section at the end of `FP4.md` after each milestone and
  before stopping. Record commits, CI run numbers, exact build and boot
  results, and unfinished work. Distinguish observations from guesses.
- Commit completed changes. Kernel builds run in `.github/workflows/fp4.yml`
  on every push to `fp4`; read the outcome with
  `git fetch origin ci-results && git show FETCH_HEAD:latest/summary.txt`.
  FP4-only kernel changes go in new patches numbered from 0900, never by
  editing upstream's patch files.
- Device bring-up uses temporary `fastboot boot` images. **Nothing has been
  approved to be written to this phone's storage.** Upstream's notes mention an
  approval to overwrite `userdata`; that was its author's Redmi, not this
  phone. Images are built without the `/sweet-ufs` device-tree node unless
  `tools/mkadt.py --ufs` is passed, so the kernel has no storage driver. Ask
  the user before any step that flashes, erases or enables `--ufs`.
- Keep device dumps, serial numbers and downloaded Apple artifacts out of git.
