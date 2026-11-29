# Decisions

> **Rules** (read before editing)
> - One decision per line: `- **D-NNN** (YYYY-MM-DD, Status) decision`. **Append only, at the end**
> - The status is `Proposed`, `Accepted` or `Superseded by D-NNN`. Append as `Proposed` and change it to `Accepted` once approved
> - Never rewrite or delete an existing line. Only the status may change
> - To overturn a decision, append a new line and change the old line's status to `Superseded by D-NNN`
> - Numbers are consecutive from D-001 with no gaps. Never renumber
> - **Don't write reasons, rejected options or impact.** Put them in the commit message with a `Decision: D-NNN` trailer,
>   and look up the history with `git log --grep='Decision: D-NNN'`
> - Write: choices of language, framework, database and external services / the shape of public APIs and the data model / authentication and authorization /
>   error handling and retry policy / directory layout principles / **options deliberately not adopted**
> - Don't write: variable names / changes confined to one file that can be reverted at any time / patch version updates
>
> **Split signals** (if any applies, split into `docs/decisions/`; the procedure is in AGENTS.md):
> more than 200 decisions / more than 1000 lines excluding the rules / more than 20 superseded decisions

---

- **D-001** (2026-11-30, Accepted) Target Claude Code only, on macOS and Linux, shipped as a single Go binary
- **D-002** (2026-11-30, Accepted) nod is a PermissionRequest hook that only reduces asks; it is not a security boundary, and every failure falls through to the normal ask
- **D-003** (2026-11-30, Accepted) A key without a card always asks, and the judge can return only allow or ask
- **D-004** (2026-11-30, Accepted) Hard rules are deterministic Go code evaluated before cards and the judge, and nothing can override them
- **D-005** (2026-11-30, Accepted) Loosening a card (adding allow) requires human approval; tightening it may apply automatically
- **D-006** (2026-11-30, Accepted) LLM input is limited to the command, the user's own messages and cards; tool output, assistant messages and file contents are never sent
- **D-007** (2026-11-30, Accepted) Parse Bash with `mvdan.cc/sh/v3` and walk an allowlist of node types; any other node makes the whole call fall through
- **D-008** (2026-11-30, Accepted) Keep all data under `~/.claude/nod/` (files 0600, directories 0700), with events as monthly JSONL and ULID identifiers
- **D-009** (2026-11-30, Accepted) Call the Anthropic API through `anthropic-sdk-go` with forced tool use; default models are `claude-haiku-5-5` for the judge and `claude-sonnet-5-5` for learning
- **D-010** (2026-11-30, Accepted) Depend only on `mvdan.cc/sh/v3`, `gopkg.in/yaml.v3` and `anthropic-sdk-go` besides the standard library, using the standard `flag` package and no TUI library
- **D-011** (2026-11-30, Accepted) Roll out through the modes `record` (default), `shadow` and `enforce`
- **D-012** (2026-11-30, Accepted) Not adopted: reading configuration placed inside a repository
- **D-013** (2026-11-30, Accepted) Not adopted: writing `settings.json`; `nod init` only prints the snippet
- **D-014** (2026-11-30, Accepted) Not adopted: `updatedInput` and `updatedPermissions` in hook output
- **D-015** (2026-11-30, Accepted) Not adopted in v1: auto-allowing Edit, Write and Read, and per-project cards
- **D-016** (2026-11-30, Proposed) Resolve the data directory as `.claude/nod` under `os.UserHomeDir()` with no separate override variable; tests isolate it by pointing `HOME` at a temporary directory
- **D-017** (2026-11-30, Proposed) Name monthly event files by the UTC month, and serialize each append with an exclusive flock on the open file in addition to `O_APPEND`
- **D-018** (2026-11-30, Proposed) The project root is the nearest directory upward from `cwd` that holds `.git`, and the branch is read from its `HEAD` (following a worktree's `gitdir:`), by reading files without running git; request events store them as `repo` and `branch`
- **D-019** (2026-11-30, Proposed) Events store units with the snake_case names of the `Unit` fields (`key`, `argv`, `dynamic`, `stdin_pipe`, `redirects`, `env`, `background`, `via`, `eff_cwd`), omitting false and empty optional fields
- **D-020** (2026-11-30, Proposed) A pending file holds `request_id`, `ts`, `agent_id`, `tool_name`, `units` and `reason`; a pending closed because a request with the same hash replaced it gets an `unknown` outcome with source `replaced`, and PostToolUseFailure settles `user_allowed` like PostToolUse
- **D-021** (2026-11-30, Proposed) Parse Bash with the `LangBash` variant of mvdan/sh; besides the constructs spec §5.1 lists as unsupported, `[[ ]]`, `let`, `coproc`, declaration builtins other than `export`, array assignments and named file-descriptor redirections also fall through as `unsupported_syntax`
- **D-022** (2026-11-30, Proposed) In the subcommand table, depth counts subcommand words after the command name (a command outside the table is keyed by its name alone); key words stop at `--` or a dynamic word, and an entry under `keys:` in `config.yaml` replaces the built-in entry for that command as a whole
- **D-023** (2026-11-30, Proposed) Fail closed on Bash constructs that evaluate data as code: arithmetic contexts accept only numeric literals and operators, indirect expansion and `@` transformation operators are unsupported, and an argument holding an array subscript makes a name-taking builtin (`printf`, `test`, `[`, `read`, `unset`, `export` and similar) unsupported; patterns are detected over the whole word with quoted parts masked, and a `~user`, `~+` or `~-` prefix makes a word dynamic while `~` and `~/` stay literal for hard rules to resolve
- **D-024** (2026-11-30, Proposed) A flag met before the last key word that is neither a known value flag, a known boolean flag, a `--flag=value` form nor a value flag with its value attached ends the key with that flag (`npm --userconfig`); `keys:` entries in `config.yaml` may list `bool_flags` next to `depth` and `value_flags`
- **D-025** (2026-11-30, Proposed) Wrapper handling fails closed: an unknown or dynamic option of `env`, `timeout`, `nice`, `nohup`, `time`, `command`, `exec` or `xargs` is `unsupported_syntax`; `bash -c` re-parsing stops at four levels; units inside `bash -c` inherit the outer prefix assignments and redirections; `find -fprint`, `-fprint0`, `-fprintf` and `-fls` are recorded as write redirections; and a `cd` reached through a wrapper or `pushd`/`popd` makes the effective directory unknown
- **D-026** (2026-11-30, Proposed) Builtins that take variable names (`read`, `unset`, `export`, `declare`, `local`, `readonly`, `mapfile`, `wait`, `getopts`, `let` and similar) accept only static arguments, and the operand of `printf -v` and `test -v` must be a static plain name, even behind `builtin` or `command`; anything else is `unsupported_syntax`
- **D-027** (2026-11-30, Proposed) Tool-level normalization lives in `internal/normalize`; a call that cannot be normalized falls through before hard rules with reason `invalid_url` (WebFetch URL without an http(s) host), `input_too_large` (MCP `tool_input` over 2048 bytes as canonical JSON), `invalid_input` (malformed `tool_input`), `no_key` (tools without a key) or `unsupported_syntax`; the MCP unit carries the canonical `tool_input` as its single argument
- **D-028** (2026-11-30, Proposed) A `cd` sets the effective directory only for what follows it through `&&` (or as the last statement of a list); after `;`, a newline or `||`, and for `cd -P`, extra arguments, `builtin`, or a bare relative name while `CDPATH` is set, the directory is unknown; `sh -c`/`bash -c` scripts reached through `xargs` or `find -exec` and all `zsh -c` scripts are not re-parsed, and commands run by `xargs` or `find -exec` are never trivial
- **D-029** (2026-11-30, Proposed) Built-in hard rules apply to Bash units only and read them conservatively: `sensitive-path` matches a path component named `.ssh`, `.aws`, `.gnupg`, `.netrc`, `.claude`, `.env*` or `.config/gcloud` as well as resolved paths; `rm-outside` counts the project root itself as outside; `dynamic-exec` covers every shell unit with `-c` that was not re-parsed and shells with a dynamic script operand; `force-protected` treats `+refspec` and `--mirror` as force and `HEAD` as naming no branch; `risky-env` also covers loader, interpreter, git, pager and editor variables such as `LD_*`, `PYTHONPATH`, `GIT_CONFIG*`, `PAGER` and `HOME`
- **D-030** (2026-11-30, Proposed) `config.yaml` is decoded strictly (unknown fields and out-of-range values are errors) and an invalid file is replaced as a whole by the defaults (mode `record`, built-in hard rules only) after logging; in `hard.ask`/`hard.deny`, `key` is a glob over the unit key where `*` matches any run of characters, `match` is a regular expression over the unit's arguments joined by spaces (a rule without `key` also runs over the whole command), ids are lowercase with hyphens and may not reuse a built-in id, and deny matches take precedence over ask matches
- **D-031** (2026-11-30, Proposed) Requests in permission mode `plan` record reason `plan_mode` without normalizing, and calls made only of trivial units record reason `trivial`; among hard rules a configured deny comes first, then built-in rules, then configured asks, and the reason names the first match; the hook takes the home directory and `TMPDIR` for hard rules from its own environment
- **D-032** (2026-11-30, Proposed) A card's file name is the key lowercased with `:` and `/` written as `--`, spaces as `-`, any other character outside `[a-z0-9._-]` as `_` and a leading `.` as `_`; since different keys may share a slug, the card's own `key` field decides whether it belongs to a key
- **D-033** (2026-11-30, Proposed) `nod stats` lives in `internal/stats`, re-normalizes each stored request with the current key table, counts a request once for each distinct non-trivial key (requests without one under `(no key)`), groups `no_card:<key>` and `card_ask:<key>` reasons by their prefix, and reads `--since` as `Nm`, `Nh`, `Nd`, `Nw` or an RFC 3339 date or time
- **D-034** (2026-11-30, Proposed) Cards are decoded strictly (unknown fields are errors), may be at most 64 KiB, and record dates as `YYYY-MM-DD`; nod stamps `updated_at` on every write; when the example limit is exceeded the allow example with the oldest `at` (then the earliest in the list) is dropped, and an ask example only when no allow example remains; every card read-modify-write holds the flock on `cards/.lock`
