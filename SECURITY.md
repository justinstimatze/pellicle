# Security Policy

## Scope

Two of pellicle's five hooks (`pellicle hook tool-count` and
`pellicle hook bash-gate`) run on every tool call, or every `Bash` call, in
every Claude Code session on the machine, including projects that have not
adopted pellicle. Each exits immediately when the project has no
`status-input.json` or the input does not parse. The realistic report is
therefore "this hook does something in a project it shouldn't," not "this
hook is slow everywhere." See each hook's doc comment in
`internal/hook/hook.go`.

## Reporting

If you discover a security vulnerability, please email justin@justinstimatze.com directly rather than opening a public issue or PR.

I'll acknowledge receipt within 7 days and aim to provide an initial assessment within 30 days. We can coordinate on a disclosure timeline — defaulting to 90 days from initial report unless circumstances warrant otherwise.

Thanks for helping keep this project and its users safe.
