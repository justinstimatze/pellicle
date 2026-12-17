# Changelog

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions come from `git describe --tags` (see `Makefile`).

## [Unreleased]

No tagged release yet.

### Added

- Claude Code plugin in `plugin/` (marketplace `pellicle`): a read-only `/values`
  pane, a `mcp__pellicle__set` tool that changes values through
  `pellicle values set`, and an opt-in `captureCorrections` option that saves
  proposals beside the values file.
- `pellicle status render` renders `status-input.json` (context, contributions
  with pushing and constraining factors, consequences) into `status.txt`, with
  per-section caps, a 20-word field budget, a tool-call tally on the newest
  consequence, and `-init` to scaffold a starter file.
- `pellicle status lint` reports over-budget fields and value citations that
  name no value.
- `pellicle hook stop|prompt|bash-gate|tool-count|content-gate`: the five
  Claude Code hooks. They exit 0 with no output on any internal error and act
  only in a project that has a `status-input.json`.
- `pellicle values inject|list|set`: standing values injected at session
  start, listed with a set id, and edited under a lock.
- `pellicle install`, `pellicle uninstall` and `pellicle doctor`: merge the
  hooks into Claude Code settings by the installed binary's absolute path,
  remove them, and check the wiring. Install keeps a timestamped backup and
  leaves existing entries alone.
