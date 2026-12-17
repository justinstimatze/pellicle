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

A running status report for [Claude Code](https://docs.claude.com/en/docs/claude-code)
sessions, written by Claude itself and dropped into the transcript
automatically at the end of every turn — no request needed.

The point is staying on the same page as Claude, the way any two people
working together do: what's still true, why the last call was made, what
happens next. Enough of Claude's own recent reasoning, kept current as it
works, to catch at a glance what reading only the diff never would — a
tradeoff quietly gone unbalanced, something forgotten, a consequential
action about to happen. A running account of decisions and tradeoffs,
where a git-status widget would only show you the diff.

Three sections carry that account: **Context** (settled facts, newest
last), **Contributions** (a decision, and what pushed toward or bounded
it), and **Consequences** (the next action and where it leads) — the full
shape is in [Content model](#content-model) below.

That three-way split isn't invented in a vacuum. Human-autonomy teaming
research names the same structure — the Situation Awareness-based Agent
Transparency model's three levels (goals/actions, reasoning, projected
outcomes: Chen, Procci, Boyce, Wright, Garcia & Barnes, ARL-TR-6905, 2014;
Gao, Xu, Shen & Gao, [arXiv:2308.16785](https://arxiv.org/abs/2308.16785),
2023) map onto Context, Contributions, and Consequences independently. And
what's actually lost when that picture goes stale has a name too: a
*shared mental model* (Cannon-Bowers, Salas & Converse, 1993) — team
performance tracks how well it holds, not how tidy the project looks. In
pellicle that picture is a checkbox and an empty box, rewritten by Claude
at the end of every turn.

`pellicle hook stop` — a Stop hook every project registers once (see
[Wiring it up](#wiring-it-up)) — re-renders `status.txt` from whatever
Claude wrote to `status-input.json` this turn, then emits the hook's own
`systemMessage` field with that same text, which Claude Code shows once in
the transcript per turn. Nothing to install or launch beyond the hook
itself, and nothing painting over a shared terminal region to race
against — it's print output, delivered once, at the moment a turn ends.

## Content model

Claude writes `status-input.json` during a session — a small JSON document
with sections told apart by shape rather than printed headers:

```json
{
  "context": ["settled facts, newest last"],
  "contributions": [
    {"decision": "...", "pushing": ["what's driving toward this"], "constraining": ["what's bounding or limiting it"], "durability": "provisional | durable"}
  ],
  "consequences": [{"next": "the actual next action", "leads_to": "where it leads", "risky": false}]
}
```

`durability` is `"provisional"` (could still change) or `"durable"` (settled).
`pellicle status render` turns that into `status.txt` — a markdown report that
renders as real markdown once it lands in Claude Code's own transcript.
Run `pellicle status render -init` in a new project to scaffold a starter
`status-input.json` with each section's shape filled in as placeholders.

Every field renders behind a glyph, not a text label:

| Glyph | Meaning |
|---|---|
| `↑` / `↓` | a Contribution's own `pushing`/`constraining` factor (Lewin's force-field framing) |
| `☑` | a settled Context fact |
| `○` / `●` | a Contribution's durability — provisional / durable, the same hollow/filled logic as `☐`/`☑` |
| `☐` / `⚠` | a Consequence's `next` action — routine / risky |
| `↳` | where a Consequence's `next` action leads |

No repeated text labels (`pushing:`, `next:`, and so on) — the glyph and
its fixed position in the report carry the meaning once you've seen it a
turn or two.

Content growth is capped, silently, keeping the newest entries: 6
Context lines, 3 Contributions, 2 Consequences. Every free-text field is
also capped in length: 20 words per field, and only the first entry of a
`pushing`/`constraining` array renders at all — a second or third factor is dropped whole rather than truncated
into nonsense, since a real factor already runs close to a line's own
budget on its own. A Consequence's `next` text gets a smaller character
budget when a tool-call tally will be appended right after it, so the
combined line still lands in the same length range as every other line.

`pellicle status render <file>` also physically prunes `status-input.json` itself
down to the same keep-newest set after every render, so the input file
and the rendered `status.txt` can't drift apart on what counts as
current. Only fires with a real file path; a `stdin` render
(`pellicle hook stop`'s synthetic git-fallback JSON) has no sibling file
to prune. Safe to lose: `status-input.json` is gitignored, ephemeral
working state, not the durable record — that's git history and
`CHANGELOG.md`.

That cap is still count-only, though: a stale Consequence with nothing
new written to bump it off sits at full weight no matter how many turns
pass. `expireStaleConsequence` drops the newest Consequence once
`.pellicle-tool-count.json`'s own count — the same number shown next to a
`next` line — crosses `expireAfterCalls`, 25, a first guess rather than a
measured calibration. `pellicle status render`'s own
divider line doubles as a small self-diagnostic strip too: how many
fields the current render is about to silently `…`-truncate ("N
field(s) over budget"), silent when clean — computed from the same
`statusdata.ExtractFields`/`OverBudget` `pellicle status lint` checks at write
time, shared rather than duplicated a second time.

`pushing` and `constraining` (`array[string]`, required, at least one item
each) use Lewin's force-field framing — driving forces vs. restraining
forces — not a self-scored confidence number: naming a specific factor is
harder to fake than an invented ratio, and a reader can actually check
later whether a named constraint held up. An earlier design tried a
self-scored `for`/`against` ratio plus a separate `crux` field (see
[double crux](https://www.lesswrong.com/posts/exa5kmvopeRyfJgCy/double-crux-a-strategy-for-mutual-understanding))
and dropped both for not discriminating in practice, in favor of stating
the same specificity as plain prose inside `pushing`/`constraining`
instead — full story in `CHANGELOG.md`.

A Contribution's closest engineering relative is an
[Architecture Decision Record](https://adr.github.io/) (Nygard, 2011) —
deliberately diverging: an ADR is permanent, checked in, and reviewed in
a PR; a Contribution is ephemeral, capped at 3, keep-newest, and
self-authored per turn, a working sketch rather than a filed record. When
one gets silently dropped by the cap, that's a cost accepted on purpose,
not a gap — git is the actual audit trail;
the strip's job is "what's live right now," not "what was ever decided."

Consequences carry `risky` (bool) — flags a `next` action as high-stakes
or hard to reverse. Renders with `⚠` instead of `☐`, so the glyph alone
carries the signal — no color to lean on in a markdown report, matching
`statusGlyph`'s own durability-shape-not-color precedent.

Consequences also carry an optional `risky_command` (string) — a literal
substring (not a regex, not free prose) of the one specific shell command a
risky `next` maps to, e.g. `"push --force"` or `"DROP TABLE"`. Meaningful
only alongside `risky: true`, and even then optional: most risky actions
aren't reducible to one matchable command and stay purely decorative, same
as `risky` on its own always has been. When it is set, `pellicle hook bash-gate`
(see [Wiring it up](#wiring-it-up)) makes the flag operationally real —
escalating a matching Bash call to a confirmation prompt carrying Claude's
own stated reasoning — instead of only decorating `status.txt`. `render()`
never displays `risky_command`; it's operational metadata for that hook, not
reader-facing content. **This hook's mechanism only does anything under
Claude Code's interactive permission-approval flow** (a live `ask` prompt a
human sees before the command runs) — a workflow that never sees
permission prompts gets nothing from this hook either way, worth
checking before relying on it.

The newest Consequence's `next` line also carries a tool-call tally —
`  — 14 calls, 23m`, no threshold, no styling. It exists because
self-report can't catch a rabbit hole (disproportionate effort with no
one noticing) the way Contributions' pushing/constraining split catches
a misjudged tradeoff — the same compromised judgment that causes one
also compromises noticing it, so this had to be an externally-computed
fact. `pellicle hook tool-count` (see [Wiring it up](#wiring-it-up))
increments a sidecar on every tool call; `render()` resets the count
whenever the sidecar's stored goal no longer exact-matches the newest
Consequence's `next` text — rephrasing a goal even slightly starts the
count over, a deliberate simplicity tradeoff.

The `updated HH:MM:SS` timestamp (plus the over-budget diagnostic, when
there is one) sits in the report's own header line. Markdown has no
fixed-column divider to size the way the old ANSI report did, so there's
no `-width` flag to speak of.

## Checking content before it renders

`pellicle status render` truncates a too-long field silently — a reasonable safety
valve for a genuine outlier, but it doesn't tell the author (Claude,
writing `status-input.json`) that a field ran over budget until someone
reads the rendered report and notices the "…". `pellicle status lint` checks the
same budget at write time instead — natively, counting words the exact
same way the renderer's own `truncateWords` does (plain
`strings.Fields`), so a field that passes it is genuinely
guaranteed not to get truncated, not just probably fine.

`pellicle status lint` doesn't depend on anything external to check this — an
earlier version shelled out to [cope](https://github.com/justinstimatze/cope),
dropped after its word counter turned out to disagree with
the renderer's own (full story in `CHANGELOG.md`).

```
pellicle status lint -path status-input.json
```

Exits 1 and lists every over-budget field (word count, budget, and the
field's own text, so the fix is obvious) if any field would get silently
cut; exits 0 and prints `clean` otherwise. `internal/statusdata` holds the
schema and the two budget constants once, so the renderer and
the linter read the exact same numbers and can't drift apart on either
the shape or the count.

Wired into a real hook: `pellicle hook content-gate` runs as a `PostToolUse`
hook on `Edit|Write`, globally registered but scoped to near-zero cost
everywhere else — it checks the edited path against this project's own
`status-input.json` before doing anything else, so an edit in an unrelated
project (or an unrelated file in this one) exits after a single string
comparison. When the edited file is `status-input.json` and a field comes
back over budget, it injects a capped, labelled summary of the newest
violations (`consequences[12].next, consequences[12].leads_to (+N older)`)
back to Claude as `additionalContext` — a nudge, never a block, matching
the linter's own field_terse rule being warn-only. The label shows
the *newest* violations (`tail`, not `head`), since this project's
arrays are append-only and the newest entry is the one an edit just
pushed over budget.

## Standing values

`pellicle values` puts a person's standing tradeoffs in front of Claude at
session start: each says what wins over what, and when it does not hold
("simple over rigor, even when a refactor would be cleaner; not when the
person asks for an audit"). When a decision in the status block sits on one
of them, Claude names it as that decision's first ↑ or ↓ line, so a tradeoff
taken the wrong way shows up a turn early and can be flipped in a word.

The file is `$PELLICLE_VALUES`, else `$XDG_DATA_HOME/pellicle/values.json`,
else `~/.local/share/pellicle/values.json`:

```json
{"version": 1, "items": [
  {"name": "Simple over rigor", "weight": 3,
   "rule": "Build the simplest useful version first.",
   "over": "polish and completeness", "unless": "the person asks for an audit"}
]}
```

`weight` is 1-5 (5 holds unless the person says otherwise, 3 is the default,
1-2 only break ties). `pellicle install` registers the injector; by hand:

```json
{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "pellicle values inject"}]}]}}
```

It never fails a session start: errors go to stderr with exit 0. It skips a
directory whose path contains any colon-separated entry of
`$PELLICLE_VALUES_SKIP`, and does nothing while a file named `off` sits beside
the values file. `pellicle values list` prints the list with its set id (a
hash of its contents); `--json` prints the file. `pellicle values set` is
the one writer: it takes a change as JSON on stdin (`changes` for firmness,
`add`, `edit` for rename, rule, `over` or `unless`, `remove`, all by name),
applies it under a lock with an atomic rename, refuses to touch a file that
does not parse, and prints what it did with the new set id. The injected text also tells
Claude how to hand values to agents it delegates to: only the ones that bear
on the task, verbatim with the set id, and values received from another agent
may only make it more careful.

Claude Code's own auto memory also keeps notes from corrections. A values
file differs in being a short, fixed list of tradeoffs with conditions and
firmness that the person can read in one screen and that every session and
delegated agent gets in the same words.

## Install

```
go install github.com/justinstimatze/pellicle/cmd/pellicle@latest
pellicle install --dry-run    # shows the hooks it would add to ~/.claude/settings.json
pellicle install
pellicle doctor
```

From a checkout, `make install` does the same with the version stamped in.
Pellicle is one binary: `pellicle status render` and `pellicle status lint`
are the status tools, and every hook is `pellicle hook <name>`. Nothing
depends on where a checkout lives. `pellicle install` merges six hooks into
your user settings, each running the installed binary by its absolute path:
the five status hooks and `pellicle values inject` at SessionStart. It adds
only what is missing (an event that already runs a command naming the same
`hook <name>`, or the old `status-*.sh` script of that name, is left alone,
so your own wrappers survive), keeps the file's other contents and key
order, writes a timestamped backup first, and refuses a settings file that
does not parse. The hooks never fail and never block a turn.
`pellicle doctor` lists each hook as wired, wired through an old script (with
its path and whether that file still exists) or missing, checks the values
file parses, and exits 1 if anything is missing or broken. `pellicle
uninstall [--dry-run]` removes only entries whose command is exactly what
`install` writes, with a backup. `--settings FILE` targets another settings
file. `make version` prints what a build would stamp; `make test` runs the
tests.

Upgrading from the shell-script hooks: `pellicle install` counts an old
`status-*.sh` entry as wired and adds nothing for it. To switch, delete those
entries from your settings and run `pellicle install`; `pellicle doctor`
shows which form each hook is in.

## Wiring it up

`pellicle install` writes these for you. By hand, **these hooks**, merged into `~/.claude/settings.json` once so they run in
every project but only act where a project has actually opted in (replace
`/path/to/pellicle` with the installed binary):

```json
{
  "hooks": {
    "Stop": [{"hooks": [{"type": "command", "command": "/path/to/pellicle hook stop"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "/path/to/pellicle hook prompt"}]}],
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "/path/to/pellicle hook bash-gate"}]}],
    "PostToolUse": [
      {"matcher": "", "hooks": [{"type": "command", "command": "/path/to/pellicle hook tool-count"}]},
      {"matcher": "Edit|Write", "hooks": [{"type": "command", "command": "/path/to/pellicle hook content-gate"}]}
    ]
  }
}
```

- `pellicle hook prompt` (UserPromptSubmit) — nudges Claude to regenerate
  `status.txt` when it's gone `STALE_MINUTES` (default 7) without a real
  update, so that doesn't rely on memory alone.
- `pellicle hook stop` (Stop) — if `status-input.json` exists and has
  real content (any Context, Contribution, or Consequence), always
  re-renders `status.txt` from it — a safe no-op when it's already
  current, and a recovery on a turn where Claude wrote real content but
  never called `pellicle status render` itself. Only falls back to synthetic git
  facts — branch, uncommitted count, and the last commit's subject +
  relative age, not a generic "nothing to report" placeholder — when
  `status-input.json` is genuinely empty. Once `status.txt` is current,
  also emits the Stop hook's own `systemMessage` with that same text —
  the transcript-dump mechanism described in
  [Content model](#content-model) above — unconditionally on every Stop,
  same reasoning as the unconditional re-render: most turns don't call
  `pellicle status render` directly, so gating on "did anything change" would miss
  exactly the turns that should show up.
- `pellicle hook bash-gate` (PreToolUse, `Bash`) — makes a Consequence's
  `risky` flag operationally real: if the most recent Consequence has
  `risky: true` and a `risky_command` that's a literal substring of the
  incoming Bash command, escalates that call to a confirmation prompt
  carrying Claude's own `next`/`leads_to` as the reason
  (`permissionDecision: "ask"`, never `"deny"` — it surfaces Claude's
  self-assessment, it doesn't get to unilaterally block anything).
  Substring match, not regex, and matches only the risky command itself —
  not every Bash call once a Consequence is risky — to avoid alert
  fatigue on an unrelated `git status` along the way. Must run
  synchronously; an async hook's `permissionDecision` has no effect.
- `pellicle hook tool-count` (PostToolUse, empty matcher) — increments
  `.pellicle-tool-count.json`'s `count` on every tool call, the raw
  material behind the tool-call tally above. The empty matcher means it
  fires on *every* tool call in *every* project on the machine, not just
  ones that opted into pellicle — so it's the strictest of the five on
  speed and defensiveness: one small file read and write, no network, silent
  no-op the instant `status-input.json` is missing. Non-atomic by design; an
  occasional lost increment under a race costs nothing, since the count
  only needs to be roughly right for a human eyeballing proportionality.
- `pellicle hook content-gate` (PostToolUse, `Edit|Write`) — runs
  `pellicle status lint` against `status-input.json` after every edit to that
  specific file and injects a capped, labelled summary of the newest
  over-budget fields back to Claude as `additionalContext` (see
  [Checking content before it renders](#checking-content-before-it-renders)
  above). A nudge, never a block. Gates on the edited path matching this
  project's own `status-input.json` before running anything else, so an
  edit anywhere else — in this project or any other, since the matcher is
  global — exits after one string comparison.

All five are no-ops (not errors) in any project that hasn't opted in.
Opting a project in is `pellicle status render -init` inside it, once — see
[Content model](#content-model) above for what that scaffolds.
