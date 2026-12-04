# Sandbox and Tool Approvals

## The Simple Idea

Neo trusts its execution environment for security. A VM or sandbox decides
which files, processes, networks, credentials, and external services an agent
can reach.

Interactive users can add confirmation prompts for selected tools or Bash
command prefixes. These prompts help prevent accidental execution. They are not
a security boundary.

## Why Neo Does Not Classify Risk

Shell commands can be expressed through wrappers, scripts, aliases, variables,
substitutions, or indirect tools. A command classifier can look reassuring
without reliably containing an agent.

Code mode is a capability choice, not a permission model, and it gives up one
hook: `tool_approvals` can name `bash` and match a command prefix, but a script's
`run()` starts a program Neo never parses, so no rule can match it. The surface
exists so a session can act by writing code instead of issuing one call per
step; it does not make that code safer, and it assumes the environment contains
what runs. Measured cost and errors are recorded in #91.

Neo therefore does not maintain trusted, ask, or read-only permission modes. It
does not classify destructive commands or infer paths from shell text. The
runtime environment owns containment.

Filesystem isolation alone may not be enough. A sandbox that exposes Git
credentials, cloud credentials, unrestricted network access, or authenticated
external services still allows changes outside its filesystem.

## Optional Interactive Confirmations

Configure a default-empty list in `neo.yaml`:

```yaml
tool_approvals:
  - git
  - rm -rf
  - write_file
```

Each entry has two independent meanings:

- An exact tool-name match confirms every call to that tool.
- A Bash-prefix match confirms a command that starts with that literal text.

The next Bash character must be whitespace or the end of the command. `git`
matches `git status`, but not `github`. Matching is case-sensitive.

Neo trims entries when loading configuration, rejects empty entries, and keeps
the first exact duplicate. It does not parse command chains or attempt to find
equivalent commands.

Each match prompts unless it has a matching session allowance. Press `y` or `n` to select an answer, then Enter
to confirm it. Escape rejects immediately. Direct `!` commands use the same
matcher.

## What the Prompt Shows

The approval card shows what the call would do, not only which tool it is:

- `write_file` and `edit_file` show the path and a summary of the change. A
  `write_file` preview shows the first lines of the content and the line count;
  an `edit_file` preview shows the removed lines prefixed with `-` and the added
  lines prefixed with `+`. A preview longer than twelve lines says how many
  lines it left out, so a partial preview never reads like the whole change.
- `bash` shows the command verbatim.
- A call a script makes still names the script as the requester.

The preview is generated for the prompt and shown only in it. It is not added
to the transcript, to a tool result, or to a saved session, and nothing in the
agent loop writes it.

## Allowing a Call for the Rest of the Session

Press `a` then Enter to remember the approval for matching calls for the rest
of the session. `y`, `n`, and Escape behave as before.

The allowance is process memory and nothing else. It is not written to
`neo.yaml`, to a session file, or to any other allow list, so a restart asks
again. `bash` matches the same command string. `read_file`, `write_file`, and
`edit_file` match the same tool name and path string, even if other arguments
change. Other tools match the same tool name and arguments. A different command
or a different path does not reuse the allowance.

This does not change what `tool_approvals` matches. The rules stay literal user
preferences, and the matcher is the same one every call consults.

## Scope

Confirmations apply only to the interactive coordinator, where a human can
answer the prompt.

They do not apply to:

- `neo run`
- work subagents
- inspect subagents

Add `agent` to `tool_approvals` if you want confirmation before interactive
delegation.

Inspect subagents are limited through capability selection rather than
permissions. Their tool registry contains only `read_file`, `grep`, and `glob`.

## Migration

The old `permissions:` configuration and `--permission` CLI option have been
removed. Neo rejects them with migration guidance instead of silently changing
their meaning.

Remove the old mode and add `tool_approvals` only for calls you want to confirm.
Run Neo inside a suitable VM or sandbox.

## Why Not Replace Bash With a Sandboxed Script

Running model-written JavaScript instead of shell commands does not remove the
need for this boundary, and cannot substitute for it. An embedded runtime can
confine its own file access and network, but a process it starts is outside that
confinement: the child has its own credentials, working directory, and path
resolution, and the only things that can contain it are the kernel, a container,
or a VM.

[Script as a Bash replacement](../../design/script-vs-bash.md) records the
evidence and the two arrangements that remain.

## Where To Look

- `internal/approval/matcher.go`: literal matching.
- `internal/agent/agent.go`: serial confirmation barrier.
- `internal/tui/approvals.go`: interactive yes/no prompt.
- `internal/subagent/supervisor.go`: inspect tool selection.
