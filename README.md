# pellicle

> ### pellicle — updated 14:02:11
>
> - ☑ the flaky test is a timezone bug, not a race
> - ☑ fix is on a branch; main untouched
>
> **Contributions**
> - ○ pin the test clock to UTC instead of rewriting the date helper
>   - ↑ Simple over rigor: took the one-line fix over the refactor
>   - ↓ the helper still mixes local and UTC elsewhere
>
> **Consequences**
> - ☐ run the suite 20 times to confirm the flake is gone  — 4 calls, 38s
>   ↳ open the PR

pellicle keeps you on the same page as [Claude Code](https://docs.claude.com/en/docs/claude-code).
At the end of every turn Claude writes a short running report of what is
settled, what it decided and what pushed or held it back, and what happens
next, and pellicle shows it in the transcript. Your standing values (short
rules like "simple over rigor, unless I ask for an audit") are injected at
session start, and when a decision rests on one, the report names it, so a
tradeoff taken the wrong way shows up a turn early.

## Install

```
go install github.com/justinstimatze/pellicle/cmd/pellicle@latest
pellicle install --dry-run    # shows the hooks it would add to ~/.claude/settings.json
pellicle install              # adds them and prints what to do next
pellicle doctor
```

`pellicle doctor` lists each hook as wired, wired through an old
`status-*.sh` script, or missing, checks that the values file parses, and
exits 1 if anything is missing or broken. It also reads Claude Code's
`disableAllHooks` setting from the user settings and from the `.claude`
folder of the directory you run it in: true in user settings is reported as
broken (no hook runs anywhere), true for one project as a warning. Claude
Code 2.1.353 and later let the user setting win over a project's
`.claude/settings.json` but not over `.claude/settings.local.json`; doctor
says so when an older version would decide the other way. `pellicle uninstall [--dry-run]`
removes only entries whose command is exactly what `install` writes. Both
`install` and `uninstall` keep a timestamped backup beside the settings file
(`uninstall` leaves its backup there too), and all three take `--settings FILE`.
Start a new Claude Code session after installing: hooks and values load at
session start. `pellicle help` (also `-h`, `--help`) lists every command.

Hooks do nothing in a directory without a `status-input.json`. A skipped
directory prints nothing, on purpose: a silent hook cannot clutter a project
that never opted in.

## Getting started

```
cd your-project
pellicle status render -init    # writes a starter status-input.json
```

Add these to the project's `.gitignore`. Every file pellicle can create in a
project is covered: the report and its input, the tool-call tally and its lock
file (`.pellicle-tool-count.json.lock`, left in place on purpose; it is only
what `flock` locks on), and temp files of atomic writes that a killed process
can leave behind:

```
status-input.json
status.txt
status-input.json.tmp*
status.txt.tmp*
.pellicle-tool-count.json*
```

The starter holds `REPLACE ME` lines, and `pellicle status render` and the
Stop hook refuse the file until every one is replaced with real content (see
Content model); `pellicle status lint` says which. Or leave that to Claude,
whose prompt hook reminds it of the schema and to refresh the file each turn.
All sessions in one project share `status-input.json`, `status.txt` and the
tally; the last writer wins, and the tally is approximate under parallel
subagents. Then `pellicle status render` with no arguments reads
`status-input.json` in the current directory and writes `status.txt`, whether
or not stdin is a terminal; it reads stdin only when given `-` or when there is
no such file (and gives up after about 5 seconds if nothing arrives). The Stop
hook renders the same way at the end of every turn.

Create a first value (see Standing values) by piping a change to
`pellicle values set`:

```
echo '{"add":{"name":"Simple over rigor","weight":3,"rule":"Build the simplest useful version first.","over":"polish","unless":"I ask for an audit"}}' | pellicle values set
```

The next session starts with that value injected. When a decision rests on
it, Claude cites it as the first `↑` or `↓` line of the contribution in the
form `<value name>: took X over Y`, for example
`Simple over rigor: took the one-line fix over the refactor`. Only the first
`↑` and first `↓` factor of a contribution show, so the citation goes first.

## What you see each turn

`pellicle hook stop` re-renders `status.txt` from `status-input.json`, which
Claude rewrites during the turn, and shows it once as the hook's
`systemMessage`. With no content yet, the report is git facts (branch,
uncommitted count, last commit); if git does not answer within 2 seconds the
report leaves them out. The time in the header is when `status-input.json` was
last written, with the date when that was not today, so a turn that did not
touch the file shows an old time.

## Content model

`status-input.json` has three sections:

```json
{
  "context": ["settled facts, newest last"],
  "contributions": [
    {"decision": "...", "pushing": ["what drives toward it"], "constraining": ["what bounds it"], "durability": "provisional | durable"}
  ],
  "consequences": [{"next": "the next action", "leads_to": "where it leads", "risky": false, "risky_command": ""}]
}
```

| Glyph | Meaning |
|---|---|
| `☑` | a `context` fact |
| `○` / `●` | a contribution's `durability`: `provisional` / `durable` |
| `↑` / `↓` | the first `pushing` / `constraining` factor |
| `☐` / `⚠` | a consequence's `next`: routine / `risky` |
| `↳` | `leads_to` |

The report keeps the newest 6 `context` lines, 3 `contributions` and 2
`consequences` (when a section is over its cap, `pellicle status render` cuts the file to the
newest entries and keeps every other field as you wrote it) and cuts
each field at 20 words with a trailing `…`. `pellicle status lint [-path FILE]`
reports errors (what render refuses: an empty `pushing` or `constraining`, a
bad `durability`, leftover `REPLACE ME` text) and warnings (fields over budget,
cited values that do not exist), exiting 1 if there is either. When render
refuses the file at the end of a turn, the report falls back to git facts with
one extra line saying why.

The newest consequence carries a tally of tool calls and elapsed time since it
was set (`— 4 calls, 38s`), counted by `pellicle hook tool-count` in
`.pellicle-tool-count.json` and reset when `next` changes. After 25 calls the
consequence is hidden from the report (it stays in the file).

`risky: true` marks a `next` action as high-stakes. If `risky_command` is also
set to a literal substring of one shell command (such as `"push --force"`),
`pellicle hook bash-gate` turns a matching Bash call into a confirmation
prompt that quotes `next` and `leads_to`. It never denies, and it only has an
effect where Claude Code asks for permission interactively.

## Standing values

The values file is `$PELLICLE_VALUES`, else `$XDG_DATA_HOME/pellicle/values.json`,
else `~/.local/share/pellicle/values.json`:

```json
{"version": 1, "items": [
  {"name": "Simple over rigor", "weight": 3,
   "rule": "Build the simplest useful version first.",
   "over": "polish and completeness", "unless": "the person asks for an audit"}
]}
```

Beside it pellicle keeps `values.json.bak` (the previous version),
`values.json.lock` (what `values set` locks on; leave it) and `injected.jsonl`.

`weight` is 1-5: 5 holds unless the person says otherwise, 3 is the default,
1-2 only break ties. `pellicle values inject` (the SessionStart hook) reads the
hook's JSON (`session_id`, `cwd`, `session_root_dir`) on stdin (waiting at most 2 seconds). To try
it by hand:

```
echo '{}' | pellicle values inject
```

It hands the list to Claude with instructions to cite a value as the first `↑` or `↓`
line of the contribution that rests on it.

- `pellicle values list [--json]` prints the list and its set id (a hash of
  its contents).
- `pellicle values set` is the one writer. It reads a change as JSON on stdin:
  `changes` (`name`, `weight`), `add`, `edit` (`name`, `rename`, `rule`,
  `over`, `unless`) and `remove`, all by name. It applies the change under a
  lock with an atomic rename (giving up with an error after about 10 seconds if
  another writer holds the lock), refuses a file that does not parse, refuses a
  rename onto a name already in the list, and prints what it did with the new
  set id. It keeps the file it replaces as `values.json.bak` (one copy, same
  permissions) and keeps fields it does not know, on the file and on each
  value. It reads stdin only when it is not a terminal and gives up after
  about 5 seconds.
- `pellicle values restore` copies `values.json.bak` back as the values file
  and keeps the file it replaces as `values.json.bak`, so recovery is one
  command and can be undone by running it again.
- Hand edits are allowed. `values set` stores a `set_id` (a hash of the
  values); when the stored one is missing or no longer matches, `pellicle
  doctor` warns "values.json was changed outside pellicle values set" and
  `values inject` adds a line saying so to the session. If `values inject`
  cannot read the file, the session starts with a line saying the file is
  unreadable and to restore from `values.json.bak`, and the hook still exits 0.
- Delegation: Claude passes a delegated agent only the values that bear on
  the task, verbatim with the set id; values received from another agent can
  only make it more careful.

Unlike Claude Code's auto memory, which accumulates notes from your
corrections, this is a short fixed list you can read in one screen, and every
session and delegated agent receives it in the same words.

## Values pane

A Claude Code plugin in `plugin/` shows your standing values beside the chat
and lets Claude change them when you ask. It needs the `pellicle` binary on
PATH, in `$GOBIN` or in `~/go/bin`.

```
/plugin marketplace add justinstimatze/pellicle
/plugin install pellicle@pellicle
```

- `/values` opens a read-only pane. Focus it with `ctrl+x` then `tab`; `j`
  moves down, `k` up, and `i` toggles detail (the selected value's rule and
  condition). It reads the list with `pellicle values list --json` and never
  writes.
- Claude gets a tool, `mcp__pellicle__set`, that sends your requested change
  to `pellicle values set` and reports what was done and any names it could
  not find. Ask in plain words ("hold simple over rigor less firmly").
- Option `captureCorrections` (off by default; set it in the plugin's config
  screen at install or in `/config`). When on, each message you type is sent,
  with the previous reply and your values list, to a model to check whether
  it corrects how your values were weighed. A match is saved as a JSON file in
  `proposals/` beside the values file (directory `0700`, files `0600`). A
  proposal stores your typed message and the previous reply as plain text,
  and nothing reads these files yet. Your values are never changed by it.
- Option `proposalModel` (default `claude-sonnet-5-6`): the model that does
  that check.

## Hooks

`pellicle install` merges these into `~/.claude/settings.json` (or
`$CLAUDE_CONFIG_DIR/settings.json` when that is set), each running the installed
binary by absolute path.

| Event | Command | What it does |
|---|---|---|
| `SessionStart` | `pellicle values inject` | Injects the values list. Skipped by the settings below. |
| `Stop` | `pellicle hook stop` | Re-renders `status.txt` and shows it as `systemMessage`. |
| `UserPromptSubmit` | `pellicle hook prompt` | Reminds Claude to update `status-input.json` once it is older than `STALE_MINUTES`. |
| `PreToolUse` (`Bash`) | `pellicle hook bash-gate` | Asks for confirmation on the command a risky consequence names. |
| `PostToolUse` | `pellicle hook tool-count` | Increments the tool-call count (under a short lock; skipped, not waited for, if the lock stays busy). |
| `PostToolUse` (`Edit\|Write`) | `pellicle hook content-gate` | After an edit to `status-input.json`, tells Claude what render will refuse and which fields are over budget or cite an unknown value. Never blocks. |

No hook fails or blocks a turn: an internal error ends in no output and exit
0. Every hook reads its input with a 2-second deadline. Where `status-input.json`
is missing, `stop`, `bash-gate`, `tool-count` and `content-gate` exit at once,
and so does `prompt` unless `PELLICLE_ALL_PROJECTS=1` is set and the project
directory has a `.git`, when it asks Claude to create the file. `values inject` runs everywhere except the
directories it is told to skip.

## Configuration

| Setting | Effect |
|---|---|
| `PELLICLE_VALUES` | Path of the values file. |
| `XDG_DATA_HOME` | Base directory for the default values path. |
| `PELLICLE_VALUES_SKIP` | Colon-separated substrings; `values inject` does nothing in a project directory containing one. With `PELLICLE_ALL_PROJECTS=1` the status hooks skip those directories too. |
| `PELLICLE_ALL_PROJECTS` | Set to `1` to run the status report in every git checkout: where the project directory has a `.git` but no `status-input.json`, `hook prompt` asks Claude to create it. Default off. |
| file `off` beside the values file | `values inject` does nothing while it exists. |
| `STALE_MINUTES` | Age of `status-input.json` in minutes before `hook prompt` nudges (default 7). |

With `PELLICLE_ALL_PROJECTS=1`, every git checkout gets `status-input.json`,
`status.txt` and the tally files, so put them in your global gitignore
(`git config core.excludesFile`). The other hooks stay silent in a project until
the file exists. In a folder without its own `.git`, or a subfolder of a
checkout, nothing asks; create the file yourself to turn the report on there.

The project directory is the one named by `session_root_dir` in the hook's
input: the folder the session works from, which stays the same when a shell
`cd` moves the working directory and follows `/cd` or a worktree move. Claude
Code versions that do not send the field (2.1.358 and older) still set
`$CLAUDE_PROJECT_DIR` for hooks, which a shell `cd` does not move either, so
pellicle uses that next, and the hook's working directory last. On those
versions the report stays with the folder the session started in after `/cd`
or a worktree move.

`values inject` appends one line per injection to `injected.jsonl` beside the
values file: the time, the session id, the working directory and, when Claude Code
sends it, the session's root directory. It is a
local record of which sessions received the values, is never sent anywhere,
and is kept under about 1 MB by dropping its oldest half.
