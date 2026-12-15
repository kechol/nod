# Glossary

> **Rules** (read before editing)
> - Each category is a `## <category>` section that holds one table. One term per row
> - The columns are fixed: `| Term | Definition | Code | Avoid | Former name |`. Don't add or remove columns. Write `-` in an empty cell
>   - Code: the name in code (type, table, file, key and so on)
>   - Avoid: paraphrases that must not be used. Always fill it for terms whose wording tends to drift. Separate several with commas
>   - Former name: the name before a rename, kept so that old commits and code stay searchable
> - **Don't align columns with spaces.** Write cells tightly as `| a | b |` (alignment turns a one-row addition into a whole-table diff)
> - Don't write `|` inside a cell. Rephrase instead
> - A definition is one sentence. State the condition that tells the term apart from others
> - Put each term in one category only. When it spans several, put it in the central one
> - Don't rename categories. Sort rows alphabetically within a category, ignoring case, and insert new rows at their sorted position
> - Before naming a new concept, check here. Use the existing term if there is one; otherwise add it **before** using it
> - Don't create two terms for the same thing. When a similar term exists, revise its definition instead of adding a row
> - Definitions may change and terms may be renamed (unlike decisions.md, this file always shows the current state). However:
>   - Give the reason in the commit message. A rename that reaches a public API or the data model also needs a line in decisions.md and a `Decision:` trailer
>   - After a rename, keep the old name in Former name and replace it in code and ledgers in the same commit
> - Don't write background, history or usage examples. Put them in commit messages
>
> Example:
> ```
> ## Domain
>
> | Term | Definition | Code | Avoid | Former name |
> |---|---|---|---|---|
> | workspace | The organization that is the unit of billing and member management | `Workspace` | team, tenant | project |
>
> ## Development process
>
> | Term | Definition | Code | Avoid | Former name |
> |---|---|---|---|---|
> | Epic | A group of tasks that achieves one goal, one section of backlog.md | - | theme, phase | - |
> ```
>
> **Split signals** (if any applies, split into `docs/glossary/` with one file per category; the procedure is in AGENTS.md):
> more than 300 terms / more than 350 lines excluding the rules / a category with more than 80 terms

---

## Claude Code

| Term | Definition | Code | Avoid | Former name |
|---|---|---|---|---|
| ask | The agent's permission prompt that waits for the user's answer | - | confirmation, dialog | - |
| permission mode | The agent's own mode for handling permissions, received in the hook input | `permission_mode` | mode | - |
| transcript | The session log file whose path the agent passes to the hook, which Codex calls the rollout | `transcript_path`, `internal/transcript` | session log | - |

## nod

| Term | Definition | Code | Avoid | Former name |
|---|---|---|---|---|
| agent | The coding agent whose calls nod judges, Claude Code or Codex CLI, chosen by `--agent` on every command; a subagent of Claude Code is not an agent in this sense | `--agent`, `claude`, `codex` | harness, client, assistant | - |
| backend | How nod reaches the model for the judge and learning, either the user's own `claude -p` or the Messages API with an API key | `backend`, `internal/backend` | provider, transport | - |
| card | The YAML file for one key that holds its allow rules, ask rules, notes and examples | `internal/card`, `cards/<slug>.yaml` | rule file, policy | - |
| example | A past command with its context and decision, kept in a card | `examples` | sample, case | - |
| data directory | The directory that holds one agent's `config.yaml`, cards, proposals, events, pending and state, `~/.claude/nod` for Claude Code and `~/.agents/nod` for Codex | `store.Dir`, `store.DefaultRoot` | data dir, state directory | - |
| fact | A deterministic observation about a unit that the judge receives with it, such as the zone of a path or an option no allowed request used before; a fact never decides on its own | `Fact` | signal, hint | - |
| fallthrough | The hook returning no decision, so that the agent shows its normal ask | `fallthrough` | pass, skip, defer | - |
| flag | A human report, made in `nod review`, that an automatic allow was wrong | `flag` | - | - |
| hard rule | A deterministic check in Go that runs before cards and the judge and that nothing can override | `internal/hard`, `hard:` | fixed rule, static rule | - |
| judge | The LLM call that decides allow or ask for every unit against its card | `internal/judge` | classifier, evaluator | - |
| key | The name that represents a unit and selects its card, such as `git push` or `WebFetch:example.com` | `Unit.Key` | - | - |
| mode | nod's operating mode, one of `record`, `shadow` and `enforce`, set in `config.yaml` | `mode` | permission mode | - |
| option | A word starting with `-` that changes how a command runs, such as `--force` or `-o out`; a value option takes the following word as its value | `value_flags`, `bool_flags` (config.yaml keys), `ValueFlags`, `BoolFlags` | flag (the config keys and their Go fields keep it) | - |
| outcome | The event that records how the user's answer to a request was settled | `outcome` | result | - |
| pending | The file kept for a request that fell through until its outcome is settled | `pending/<session_id>/<hash>.json` | - | - |
| proposal | A card change generated by learning that waits for approval in `nod review` | `proposals/<slug>.yaml` | suggestion | - |
| request | The event recorded for each PermissionRequest together with its units and decision | `request` | - | - |
| retention | How long events are kept before their monthly file is removed, set by `retention_days` and applied by `nod gc` and the SessionEnd hook | `retention_days`, `RemoveOldEvents` | expiry, TTL, purge | - |
| setup prompt | The text `nod init` prints on stdout for the user to give the agent, which asks it to merge nod's hooks, and for Claude Code the `permissions.deny` entries, into the agent's settings file | `setupPrompt` | install prompt, init message | - |
| unit | The smallest part of one tool call that nod judges, such as one simple command | `Unit` | - | - |
| user context | The recent text typed by the human, excluding tool results, that the judge receives | `user_context` | - | - |
| zone | The class of location a path points to: scratch, project, home, sensitive, system or unknown | `Zone` | area, region | - |

## Development process

| Term | Definition | Code | Avoid | Former name |
|---|---|---|---|---|
| coding rule | An instruction to coding agents in `.claude/rules/`, identified by an `R-NNN` ID and backed by a path, a spec section or a decision | `.claude/rules/*.md`, `R-NNN` | rule (alone), rule file, guideline | - |
