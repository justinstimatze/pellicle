# Changelog

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions come from `git describe --tags` (see `Makefile`).

## [Unreleased]

## [0.1.0] - 2026-12-16

First release.

### Added

- `pellicle status render` turns `status-input.json` (settled context,
  decisions with what pushed for and against them, next actions) into a short
  report that `pellicle hook stop` shows in the transcript at the end of each
  turn. Sections are capped and each field is cut at 20 words; the newest
  next action carries a tally of tool calls and time since it was set.
  `-init` writes a starter file.
- `pellicle values inject|list|set`: your standing values, injected at session
  start, listed with a set id, and edited by name under a lock. Claude names
  the value a decision rests on in the report.
- `pellicle status lint` reports fields over the 20-word budget and value
  citations that name no value; `pellicle hook content-gate` tells Claude the
  same right after it edits the file.
- `pellicle hook bash-gate` asks for confirmation before a shell command that
  a next action marked risky.
- `pellicle install`, `uninstall` and `doctor` add the six hooks to Claude
  Code settings (keeping a backup and any entries you already have), remove
  them, and check them.
- A Claude Code plugin (`/plugin marketplace add justinstimatze/pellicle`): a
  read-only `/values` pane, a tool Claude uses to change a value when you ask,
  and `captureCorrections`, off by default, which saves proposals from your
  corrections without changing your values.
