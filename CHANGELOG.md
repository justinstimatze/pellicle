# Changelog

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions come from `git describe --tags` (see `Makefile`).

## [Unreleased]

### Fixed

- `hook prompt` measures the age of `status-input.json`, not of `status.txt`.
  The Stop hook rewrites `status.txt` every turn, so a session with short gaps
  between turns was never reminded, however old the content was. The reminder
  now repeats on each prompt until the file is updated.
- The report header shows when `status-input.json` was last written, with the
  date when that was not today. It used to show the time of the render, so old
  content read as this turn's report.
- `pellicle install`, `uninstall` and `doctor` use the settings file in
  `$CLAUDE_CONFIG_DIR` when it is set, as Claude Code does. They always used
  `~/.claude/settings.json`, so hooks installed there never ran. To remove
  those, run `pellicle uninstall --settings ~/.claude/settings.json`.

### Changed

- The status hooks keep `status-input.json`, `status.txt` and the tally in
  the directory named by `session_root_dir` in the hook's input when Claude
  Code sends it, and `values inject` matches `PELLICLE_VALUES_SKIP` against
  it. A shell `cd` into a subdirectory no longer makes a session lose its
  report. Without the field (Claude Code 2.1.358 and older), or when it is
  not an absolute path to a directory, `$CLAUDE_PROJECT_DIR` is used on the
  same terms, and the working directory only after that. In those versions
  the report stays with the starting folder after `/cd` or a worktree move.
  Every hook now reads its stdin to find the field.
- With `PELLICLE_ALL_PROJECTS=1`, `hook prompt` asks Claude to create
  `status-input.json` only where the project directory holds a `.git`. It
  used to ask on every prompt in any folder, including one that only holds
  other projects.
- `injected.jsonl` records `session_root_dir` when present.

### Added

- `pellicle doctor` reports Claude Code's `disableAllHooks` setting across
  user settings, `.claude/settings.local.json` and `.claude/settings.json`,
  with the order Claude Code 2.1.353 uses, and exits 1 when user settings
  turn every hook off.
- `pellicle status render -dir DIR` names the directory holding the tally
  file; the Stop hook uses it.

## [0.1.3] - 2026-12-16

### Fixed

- No command waits forever on stdin: hooks and `values inject` give up after
  about 2 seconds, `values set` and `status render` after about 5.
- `pellicle status render` with no arguments renders `status-input.json` to
  `status.txt` whether or not stdin is a terminal; it reads stdin only for `-`
  or when there is no file. It used to hang in a non-terminal shell.
- The end-of-turn git facts no longer count pellicle's own files
  (`status-input.json`, `status.txt`, the tally and temp files) as uncommitted
  work, and git runs with `core.fsmonitor=false`.
- `pellicle values set` keeps fields it does not know, on the file and on each
  value, instead of dropping them.
- A values file that cannot be read now shows as a line at session start, not
  only on stderr.
- The README `.gitignore` list covers every file pellicle can create in a
  project, and the lock files are documented.
- The README no longer says every hook but `values inject` exits at once
  (`prompt` does not with `PELLICLE_ALL_PROJECTS=1`); `SECURITY.md` covers the
  plugin's capture, git in the project directory and the missing Windows lock.

### Changed

- `pellicle install` prints "Added 6 hooks to <path> (0 were already there)."
  followed by what to do next.
- `values set` refuses to run at a terminal with no input instead of waiting.

### Added

- `pellicle values set` keeps the file it replaces as `values.json.bak`, and
  `pellicle values restore` puts it back.
- `pellicle doctor` warns, and `values inject` adds a line to the session,
  when the values file was changed outside `pellicle values set`.

## [0.1.2] - 2026-12-16

### Fixed

- When `status-input.json` could not be rendered (an empty `constraining`, a
  bad `durability`, leftover `-init` text, or invalid JSON), the end-of-turn
  report showed only git facts with no reason. It now adds a line such as
  `status-input.json not rendered: contributions[0].constraining is empty`.
- `pellicle status lint` and `pellicle status render` disagreed about what
  was wrong. One validator now backs both and the content-gate hook: lint
  reports errors (render refuses the file) and warnings (over budget, bad
  value citation), and the hook tells Claude about both right after it edits
  `status-input.json`.
- The tool-call tally no longer loses increments when hooks run in parallel
  (40 simultaneous calls count 40). A busy lock is skipped after about a
  second, never waited on.
- Plugin: with capture on, an existing `proposals/` directory and its files
  (written readable by others by v0.1.0) are made `0700` and `0600` at
  session start.
- `pellicle help`, `-h`, `--help` and unknown commands print the full usage.
- Docs: `SECURITY.md` matches the hook count and exit behaviour; the README
  covers shared status files, `.gitignore` leftovers and restarting Claude Code
  after install.

### Changed

- `pellicle hook prompt` now includes a one-line schema reminder (keys and
  the `<value name>: took X over Y` citation form), and the `-init` starter
  text says what each line should hold. `pellicle status lint` on an
  unedited starter now reports errors.
- New `PELLICLE_ALL_PROJECTS=1` switch (off by default): the status report
  runs in every project, and `hook prompt` asks Claude to create a missing
  `status-input.json`. `PELLICLE_VALUES_SKIP` then also skips the status
  hooks in matching directories.

## [0.1.1] - 2026-12-16

### Fixed

- The Stop hook no longer rewrites `status-input.json` every turn. It now
  changes the file only when a section is over its cap, keeps fields it does
  not know, leaves empty lists as `[]`, keeps the file's permissions and
  symlink, and no longer deletes a next action that has only expired from the
  report.
- A hung `git` can no longer stall the end of a turn: the Stop hook gives git
  2 seconds and then shows the report without git facts.
- `pellicle values set` gives up with a clear error after about 10 seconds
  instead of waiting forever on another writer, and refuses to rename a value
  to a name already in the list.
- `injected.jsonl` no longer grows without limit; past about 1 MB the oldest
  half is dropped.
- Plugin: proposals are saved readable only by you (directory `0700`, files
  `0600`), and the plugin finds `pellicle` in `$GOBIN` as well as on PATH and
  in `~/go/bin`.
- `pellicle install` warns about a temporary build only for a `go run` or
  `go test` binary, not for any binary under the temp directory.

### Changed

- `pellicle status render` with no arguments at a terminal reads
  `status-input.json` and writes `status.txt` in the current directory.
- Plugin: the model that checks your corrections is now the `proposalModel`
  option (default unchanged), and the option text says plainly that proposals
  store your typed message and the previous reply as plain text and that
  nothing reads them yet.
- README: a Getting started section, how to cite a value, and the pane keys.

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
