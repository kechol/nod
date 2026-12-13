---
paths:
  - "internal/shell/**"
  - "internal/normalize/**"
  - "internal/hard/**"
---

# Reading commands and hard rules

How nod reads a call is in `docs/spec.md` §5, the hard rules in §6.1 and the facts in §6.2.

- **R-060** Walk only the AST node types the walker knows. Return `unsupported(…)` (`*shell.UnsupportedError`) for any other node, so that `normalize` records `unsupported_syntax` and the whole call falls through. (D-007, D-021; internal/shell/parse.go, internal/normalize/normalize.go)
- **R-061** Fail closed on syntax that evaluates data as code: arithmetic other than numeric literals and operators, indirect expansion, `@` operators, and name-taking builtins with dynamic or subscripted arguments. (D-023, D-026; internal/shell/words.go, internal/shell/parse.go)
- **R-062** Mark expansions, globs, braces, `$'…'`, `$"…"` and `~user`, `~+`, `~-` as dynamic, and keep the word's spelling. Detect patterns over the whole word with its quoted parts masked; plain `~` and `~/` stay literal for hard rules to resolve. (D-023; internal/shell/words.go)
- **R-063** Never let a dynamic word become part of a key; key words stop at `--` or at a dynamic word. (D-022; internal/shell/keys.go)
- **R-064** Make an unknown or dynamic option of a wrapper unsupported. Re-parse `bash -c` up to four levels, but never `zsh -c` or a shell reached through `xargs` or `find -exec`. (D-025, D-028; internal/shell/wrappers.go)
- **R-065** Parse with the bash grammar, and at the place that handles a zsh-only form, say so in a comment and make the form unsupported, dynamic, or a wrapper stripped with `Via` recorded. (spec §10.1; internal/shell/wrappers.go, internal/shell/words.go)
- **R-066** When the shell differential test finds a difference, make nod's reading fail closed or match the shell. List it in `shellDiffKnown` only as `CONTRIBUTING.md` ("Tests") describes. (spec §10.1; internal/hookio/shelldiff_test.go)
- **R-067** Add a built-in hard rule as a `Rule…` constant with a kebab-case id and an entry in `builtins`. Put a scan over the whole command text in `CheckCommand`. Built-in rules run before configured ones, in the order written, and the first match names the reason. (D-063; internal/hard/hard.go)
- **R-068** Apply built-in hard rules to Bash units only, and read units conservatively, as D-029, D-051, D-082 and D-085 spell out. (D-029, D-051, D-082, D-085; internal/hard/hard.go)
- **R-069** Return facts as `store.Fact` values, never let a fact make a call fall through on its own, and turn any failure while computing one (git included) into `unknown` or `outside` instead of an error. (D-080, D-083, D-084; internal/hard/facts.go)
- **R-070** Run git for facts only as D-084 allows: `git ls-tree HEAD` and `git hash-object --no-filters` under `--no-optional-locks` and `-c core.fsmonitor=false`. Never run a git command that reads the work tree through filters, diff drivers or hooks. (D-084; internal/hard/facts.go)
- **R-071** Define the reasons for a call that cannot be normalized in `internal/normalize` (`invalid_url`, `input_too_large`, `invalid_input`, `no_key`, `unsupported_syntax`). (D-027; internal/normalize/normalize.go)
