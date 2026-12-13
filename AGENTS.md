# nod

<!-- doc-setup:begin -->
## Documentation and ledgers

**Markdown ledgers record what exists; git commit messages hold the substance.**
The ledgers (`docs/backlog.md`, `docs/decisions.md`, `docs/glossary.md`) record what exists, one line per
entry. Commit messages hold the reasons, the deliberation and the implementation plans. Ledger entries and
commits are linked by IDs such as `T-012` and `D-003`.

### Files

| File | Contents | In git |
| --- | --- | --- |
| `README.md` | Overview for users: what nod is, install, set-up and links to the other documents | yes |
| `AGENTS.md` | Instructions for coding agents (`CLAUDE.md` only imports it with `@AGENTS.md`) | yes |
| `CONTRIBUTING.md` | For developers: build, checks, tests, where to make common changes, releases | yes |
| `SECURITY.md` | How to report a vulnerability privately, supported versions and what counts as a vulnerability | yes |
| `docs/spec.md` | Design spec: hook interface, normalization, judging flow, data layout and safety. Read before changing behavior | yes |
| `docs/architecture.md` | Internal architecture: packages, dependency direction, how a hook event and `nod review` move through the code | yes |
| `docs/commands.md` | Command reference: every command, flag, output and exit status | yes |
| `docs/manual.md` | User manual: overview, getting started, modes, review, cards, how nod reads a command (keys, hard rules, what the judge receives), configuration and troubleshooting (`docs/manual.ja.md` is its Japanese translation) | yes |
| `docs/decisions.md` | Decisions (`D-NNN`) | yes |
| `docs/glossary.md` | Terms and their names in code | yes |
| `docs/backlog.md` | Tasks (`T-NNN`) | no, maintainer-local |
| `.claude/rules/*.md` | Coding rules (`R-NNN`) for coding agents, one concern per file (see Coding rules) | yes |

- Keep operational documentation to the files in this table. At the repository root, the only Markdown
  files allowed are `README` (including translations such as `README.<lang>.md`), `AGENTS`, `CLAUDE`,
  `CONTRIBUTING`, `CHANGELOG`, `LICENSE`, `SECURITY` and `CODE_OF_CONDUCT`.
- When another Markdown file seems necessary, check that its role doesn't overlap a ledger or a file in the
  table, and ask before creating it. Once created, add a row to the table. Generic names such as
  `SUMMARY.md`, `NOTES.md`, `PLAN.md` and `TEST_RESULTS.md` are never allowed.
- Put local reports, screenshots and scratch artifacts in `.output/`, which git ignores.
- Don't `@import` a ledger, since it would load in full every session.
  **Read the rules at the top of a ledger before editing it.**
- The backlog is maintainer-local and ignored by git. `Task: T-NNN` trailers refer to it. When it is
  absent, skip the backlog steps below and never invent task IDs.
- Write repository documentation, ledgers, code comments and commit messages in English. Respond to the
  user in their preferred language.

### Workflow

- Before implementing, read `docs/decisions.md` and don't contradict an existing decision. If the work
  requires contradicting one, report it and wait for instructions.
- Before writing code for a choice about architecture, dependencies, the data model, a public API or
  authentication, append one line to `docs/decisions.md` with the status `Proposed`. Change it to
  `Accepted` once approved; until then, write no code that depends on it.
- When starting a task, mark it doing in `docs/backlog.md`, present an implementation plan, and
  **wait for approval before writing code**.
- Check `docs/glossary.md` before naming a new concept (see Terms).
- When asked about past reasons, check `git log --grep` instead of guessing.

### Terms

- `docs/glossary.md` holds every term definition. Code, ledgers, commit messages and conversation use its
  spellings.
- Check it before naming a new concept. Use the existing term when there is one; otherwise add the term
  **before** using it.
- Don't use the words in the Avoid column, and never create two terms for the same thing.
- If an instruction uses a spelling that differs from the glossary or a word from the Avoid column, point
  it out instead of silently replacing it.
- When renaming, keep the old name in the Former name column and replace it in code and ledgers in the
  same commit. A rename that reaches a public API or the data model needs a line in `docs/decisions.md`
  first.
- Follow the format rules at the top of the glossary.

### Coding rules

- `.claude/rules/*.md` holds the coding rules: conventions the code and documents already follow, one concern per
  file. Claude Code loads a file at the start of a session, or, when it has `paths:`, once a matching file is read.
  Other agents read the files whose `paths:` match before changing code.
- Each rule starts with an ID `R-NNN`, numbered from R-001 across all files. Give a new rule the next number after
  the highest in use. Never renumber or reuse an ID, since commits and conversations refer to rules by ID.
- To retire a rule, keep its line and mark it `(Retired)` or `(Retired, see R-NNN)`.
- Write a rule as an instruction and cite its basis: a path, a spec section, a principle P-n or a D-NNN. Refer to
  this file and to the checks CI runs instead of restating them.
- A new convention, or a change that contradicts a rule, follows the Workflow above.

### Commit messages

Use this format for every commit. Don't make summary-only commits such as `update`, `fix` or `wip`.

```text
<type>(<scope>): <one-line summary>

Why: <background in one to three sentences>
How: <the approach taken; the core of the decision, not implementation details>
Alternatives: <options considered and not taken, and why; omit if none>
Impact: <debt taken on or constraints this creates; omit if none>

Task: T-NNN
Decision: D-NNN
Assisted-by: <agent>:<model ID>
```

- Use Conventional Commits types such as `feat`, `fix`, `docs`, `refactor`, `test`, `chore` and `ci`,
  with an optional scope naming the module changed.
- `Task:`, `Decision:` and `Supersedes:` are git trailers with one reference per line; several are
  allowed.
- A change that involves a decision always carries `Decision:`. A change with a related task always
  carries `Task:`. A commit that overturns a decision also carries `Supersedes: D-NNN` for the old one.
- To settle a decision before any code depends on it, the commit that updates `docs/decisions.md`
  carries `Decision:` and gives the reasons in its body.
- An agent-assisted commit ends with exactly one `Assisted-by:` trailer, for example
  `Assisted-by: Claude:claude-opus-5-5`. Add no `Co-Authored-By:` trailer and no generated-by notice.
- A squash merge keeps the body and the trailers in the squashed message.

Look up history with:

```sh
git log --grep='Decision: D-003'          # everything about one decision
git log --grep='Task: T-012' --stat       # what one task changed
git log --oneline -- docs/decisions.md    # decisions in the order they were added
```

### Splitting a ledger

When a ledger meets a split signal in its header, report it instead of starting. After approval:

1. Do it in one go. A staged migration scatters information across two places.
2. Never renumber IDs, since commit trailers would stop resolving.
3. Create `INDEX.md` (one entry per line) in the new directory and move the ledger's rules there.
4. Rewrite this section, including the file table, for the new layout.
5. Keep the migration commit free of anything other than the move.

### OSS and information handling

This repository is published as public OSS. Treat source, examples, commit messages, issues and release
artifacts as public.

- Use fictional or sanitized examples. Never add employer or customer material, internal domains, private
  project names, credentials or tokens.
- Avoid personal email addresses, home-directory paths and machine details in fixtures and documentation.
  Use repository-relative paths, temporary directories and reserved example domains such as
  `example.com`.
- Only contribute code and assets whose redistribution rights are established, and check the license of a
  runtime dependency before adding it.
- Inspect staged changes before describing them as safe to publish. Don't rely on a developer's global
  ignore configuration.
<!-- doc-setup:end -->
