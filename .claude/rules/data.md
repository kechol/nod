---
paths:
  - "internal/**"
  - "cmd/nod/**"
---

# Data directory and files

The layout is in `docs/spec.md` §8, and how hooks share it is in `docs/architecture.md` ("Files and concurrency").

- **R-026** (Retired, see R-097) Keep every file under the data directory, `.claude/nod` under `os.UserHomeDir()`, with no other variable to move it. Files are 0600 and directories 0700. (D-008, D-016; internal/store/store.go)
- **R-027** Append an event only through `store.Dir.AppendEvent`: one JSON line to the file of its UTC month, with `O_APPEND` under an exclusive flock. Never rewrite an event file. (D-008, D-017; internal/store/store.go)
- **R-028** Write a whole file through `store.WriteFileAtomic`, which writes a temporary file next to the target and renames it into place. (docs/architecture.md "Files and concurrency"; internal/store/pending.go)
- **R-029** Read and change cards, proposals and `state.json` only inside `store.WithLock(store.CardsLockPath(root), …)`, and call the `…Locked` variants while the lock is held. (D-034, D-038; internal/store/lock.go, internal/card/card.go)
- **R-030** Take a pending with `store.Dir.TakePending`, which renames it away before reading, so that two hooks never settle the same pending. (docs/architecture.md "Files and concurrency"; internal/store/pending.go)
- **R-031** Make IDs with `store.NewID` (ULID), and order events and positions by comparing IDs as strings. Move `learn_position` and `review_position` only forward. (D-008, D-073, D-087; internal/store/id.go, internal/learn/collect.go, internal/review/allows.go)
- **R-032** Write event times with `store.FormatTime` (UTC, RFC 3339 with milliseconds), and card and example dates with `card.DateFormat` (`YYYY-MM-DD`). (D-034; internal/store/events.go, internal/card/card.go)
- **R-033** Skip and count an event line that does not decode, and report what was skipped; never stop a command on one bad line. A pending that does not decode still expires after 24 hours. (docs/architecture.md "Errors"; D-075; internal/store/read.go, internal/store/pending.go)
- **R-034** Record the sha256 of every card nod writes, and of the `config.yaml` that `nod init` creates, with `store.Dir.RecordHash` or `RecordHashLocked`. Proposals are not hashed. (D-090; internal/store/tamper.go, internal/card/card.go)
- **R-035** Decode cards and `config.yaml` strictly, so that an unknown field is an error, and decide whether a card belongs to a key by its `key` field, never by its file name. (D-032, D-034, D-062; internal/card/card.go, internal/config/config.go)
- **R-036** Store unit fields in events under the snake_case names of the `Unit` fields, omitting false and empty optional fields. (D-019; internal/store/events.go)
- **R-037** Let retention remove only whole monthly event files whose UTC month ended more than `retention_days` ago, and nothing else. (D-059; internal/store/store.go)
- **R-097** Keep every file under the data directory of its agent, which `store.DefaultRoot(agent)` gives: `.claude/nod` for Claude Code and `.agents/nod` for Codex under `os.UserHomeDir()`, with no other variable to move it. Take the agent from `--agent` through `addAgentFlag` and `checkAgent`, never read one agent's directory for the other, and give the hard rules every agent's directory through `store.DataRoots`. Files are 0600 and directories 0700. (D-008, D-016, D-099; internal/store/store.go, cmd/nod/usage.go)
