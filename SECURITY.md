# Security Policy

## Scope

pellicle installs six hooks. Three run on a whole class of events in every
Claude Code session on the machine, including projects that have not adopted
pellicle: `pellicle hook tool-count` (every tool call), `pellicle hook
bash-gate` (every `Bash` call) and `pellicle hook content-gate` (every `Edit`
or `Write`). `values inject` (session start), `hook prompt` (every prompt) and
`hook stop` (every turn) run too. Every hook except `values inject` returns at
once, with no output and exit 0, when the working directory has no
`status-input.json` (or, with `PELLICLE_ALL_PROJECTS=1`, is on the
`PELLICLE_VALUES_SKIP` list; with that switch on, `hook prompt` asks Claude to
create the file). Hooks exit 0 on any internal error so they never block a
turn; the exception is an unknown hook name, which exits 1. The realistic
report is therefore "this hook does something in a project it shouldn't," not
"this hook is slow everywhere." See each hook's doc comment in
`internal/hook/hook.go`.

## Reporting

If you discover a security vulnerability, please email justin@justinstimatze.com directly rather than opening a public issue or PR.

I'll acknowledge receipt within 7 days and aim to provide an initial assessment within 30 days. We can coordinate on a disclosure timeline — defaulting to 90 days from initial report unless circumstances warrant otherwise.

Thanks for helping keep this project and its users safe.
