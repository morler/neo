---
title: Quick start
description: Get from a fresh install to your first Neo chat.
editUrl: false
---

Follow this once and you should reach your first chat.

## 1. Choose a chat backend

Neo defaults to Anthropic. Set `provider` when you want OpenAI, OpenRouter, or Google Gemini.

| Backend | What you need | Config | Extra step |
|------|------|------|------|
| Anthropic | `ANTHROPIC_API_KEY` | No config required | None |
| OpenAI API key | `OPENAI_API_KEY` | `provider: openai` | None |
| OpenAI subscription | ChatGPT/Codex subscription | `provider: openai` and `openai_auth: subscription` | Run `neo login` once |
| OpenRouter | `OPENROUTER_API_KEY` | `provider: openrouter` | None |
| Google Gemini | `GOOGLE_API_KEY` | `provider: google` | None |

If you are using OpenAI with an API key, you do not need `neo login`. `neo login` is only for the
device-code subscription flow.

## 2. Set credentials

Anthropic:

```bash
export ANTHROPIC_API_KEY="sk-ant-..."
```

OpenAI API key:

```bash
export OPENAI_API_KEY="sk-..."
```

OpenAI subscription:

```bash
neo login
```

`neo login` prints a device-code URL and one-time code, then stores the subscription credentials
in `~/.neo/auth.json`.

OpenRouter:

```bash
export OPENROUTER_API_KEY="sk-or-..."
```

Google Gemini:

```bash
export GOOGLE_API_KEY="..."
```

## 3. Create `neo.yaml` if you need to change the defaults

You can skip this step if you use Anthropic and do not need any other settings.

```yaml
provider: openai
openai_auth: api_key
```

For an OpenAI subscription, use `openai_auth: subscription`. For OpenRouter or Gemini, set
`provider: openrouter` or `provider: google` respectively.

If you would rather not edit the file, start chat and run `/provider`. The picker lists every
configured backend, switches the running session, and writes `provider:` and `model:` back to the
config file Neo loaded — `~/.neo/config.yaml` when you were running on embedded defaults.

Neo reads the first config file it finds in this order:

1. `./neo.yaml`
2. `~/.neo/config.yaml`
3. Embedded defaults

See the [configuration reference](/docs/reference/config/) for the full set of options.

## 4. Start your first chat

```bash
neo
```

`neo` and `neo chat` open the same interactive terminal UI. Once it starts, try a first prompt
like:

```text
Summarize this repository and suggest a good first change.
```

If you built Neo locally but did not install it onto your `PATH`, run `./neo` instead.

## Optional: connect a decision model

The `decide` tool accepts named choice, noul (probability that a statement is
true), and score questions. The tool is off by default. Keep your existing
chat `provider` and `model`, and add a separate section to the config Neo loads.
For example, to use OpenRouter with `liquid/d1.2`:

```yaml
decision_model:
  provider: openrouter
  model: liquid/d1.2
```

Set `OPENROUTER_API_KEY` in the environment before starting Neo. Leave
`endpoint` unset to use OpenRouter's System One endpoint. Restart Neo after
editing the config. To test it, ask Neo: “Use `decide` to tell whether the
fruit in ‘The fruit is a pear’ is a pear or an apple, then show the result.”
A successful call returns `pear` and a confidence value. The request may be
billed by your decision provider.

See [decision model configuration](/docs/reference/config/#decision-models)
and [the tool reference](/docs/reference/tools/#decision-model-tool) for other
backends and what data the tool sends.

## Built-in skills

Neo includes four named prompts that appear as slash commands and as the active
label beside normal workflow progress:

| Skill | What it does |
|------|------|
| `/design <goal>` | Design a product change, feature, or bug fix without implementing it |
| `/plan <goal>` | Break accepted work into small tasks with checks |
| `/build <goal>` | Implement, test, self-review, and verify the change |
| `/review [scope]` | Review code, PR feedback, or CI results and report findings |

Skills activate only through these slash commands or a `$name` mention.
Ordinary prose containing a skill name is sent unchanged.

Add a skill, or replace a built-in one, with `.neo/skills/<name>/SKILL.md` in
the project or `~/.neo/skills/<name>/SKILL.md` globally. Neo also reads
`~/.agents/skills/<name>/SKILL.md`, the shared directory other agent tools use;
Neo's own global directory wins when both define the same name.

## Common commands

| Command | What it does |
|------|------|
| `neo` | Open interactive chat mode |
| `neo chat` | Open interactive chat mode explicitly |
| `neo run <prompt>` | Run one prompt without saving a session |
| `/diff` | Summarize file writes made by tools in the current chat session |
| `neo sessions` | List saved chats |
| `neo doctor` | Check local config, credentials, sessions, git, and workspace |
| `neo sessions search <query>` | Search saved chat transcripts |
| `neo resume <id>` | Resume a saved chat |
| `neo fork <id> [--at <turn>]` | Copy a saved chat and print the new session ID |
| `neo export <id>` | Print a saved chat as Markdown |
| `neo login` / `neo logout` | Set up or remove OpenAI subscription auth |

`neo fork` defaults to the last saved turn. An earlier turn requires a saved
usage checkpoint. Review exported dialogue before sharing it: Markdown omits
opaque provider data and tool payloads, but does not redact conversation text.

For interactive tool approvals, the prompt previews writes and shows Bash
commands. Press `a` then Enter to remember the approval for this session:
matching file-tool calls reuse it for the same tool and path, and matching Bash
calls reuse it for the same command. Restarting Neo clears these approvals.

`neo doctor` also shows the effective subagent limits. Set
`subagents.max_agents` for the total per session and `subagents.max_wall` for
the timeout per subagent. See the [configuration reference](/docs/reference/config/#subagent-budget).

See the full [CLI reference](/docs/reference/cli/) for every command and flag.
