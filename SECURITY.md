# Security Policy

## Scope

pellicle installs six hooks. Three run on a whole class of events in every
Claude Code session on the machine, including projects that have not adopted
pellicle: `pellicle hook tool-count` (every tool call), `pellicle hook
bash-gate` (every `Bash` call) and `pellicle hook content-gate` (every `Edit`
or `Write`). `values inject` (session start), `hook prompt` (every prompt) and
`hook stop` (every turn) run too. Every hook except `values inject` returns at
once, with no output and exit 0, when the project directory (the hook
input's `session_root_dir`, else `$CLAUDE_PROJECT_DIR`, else the working
directory) has no
`status-input.json` (or, with `PELLICLE_ALL_PROJECTS=1`, is on the
`PELLICLE_VALUES_SKIP` list); the exception is `hook prompt` with
`PELLICLE_ALL_PROJECTS=1`, which asks Claude to create the file in a git
checkout. Hooks exit 0 on any internal error so they never block a
turn; the exception is an unknown hook name, which exits 1. The realistic
report is therefore "this hook does something in a project it shouldn't," not
"this hook is slow everywhere." See each hook's doc comment in
`internal/hook/hook.go`.

## What leaves the machine or runs outside pellicle

- **Plugin capture.** With the plugin's `captureCorrections` option on (off by
  default), every message you type is sent, with the previous reply and your
  values list, to a model (`proposalModel`) through Claude Code. Matches are
  saved as plaintext JSON in `proposals/` beside the values file (directory
  `0700`, files `0600`); they hold your typed message and the previous reply
  and are not encrypted. Nothing reads them yet, and deleting the directory
  removes them.
- **git in the project directory.** The Stop hook runs `git` in the working
  directory to build the fallback report (`rev-parse`, `status --porcelain`,
  `log`), with `core.fsmonitor=false` and a 2-second limit. git reads the
  repository's own configuration (which is why the file-system monitor is
  switched off), so treat a repository you do not trust as you would for any
  git command; the hook only runs where `status-input.json` exists (or with
  `PELLICLE_ALL_PROJECTS=1`).
- **Windows has no file lock.** The lock on `values.json` and on the tool-call
  tally uses `flock`, which is unix only. On Windows writes stay atomic (temp
  file and rename), but two writers at once can overwrite each other; the last
  one wins.
- **The values file is trusted input.** It is injected into every session as
  instructions. Anyone who can write it can steer Claude, so keep it
  `0600`; `pellicle doctor` warns when it was changed outside `pellicle values
  set`, and the previous version is kept as `values.json.bak`.

## Reporting

If you discover a security vulnerability, please email justin@justinstimatze.com directly rather than opening a public issue or PR.

I'll acknowledge receipt within 7 days and aim to provide an initial assessment within 30 days. We can coordinate on a disclosure timeline — defaulting to 90 days from initial report unless circumstances warrant otherwise.

Thanks for helping keep this project and its users safe.
