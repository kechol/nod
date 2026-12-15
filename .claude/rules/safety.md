# Safety invariants

The principles are P1–P7 in `docs/spec.md` §2, and the threat model is in §10. A change that weakens one of these
contradicts an accepted decision, so report it instead of making it.

- **R-007** Output only an allow decision or nothing. Never return deny, `updatedInput` or `updatedPermissions`; a call that must always be refused belongs in Claude Code's `permissions.deny`. (spec §4.3; D-014, D-063; internal/hookio/hookio.go)
- **R-008** Send a key without a card to the normal ask. Never let a default, the judge or the model's general knowledge allow it. (P1; D-003; internal/hookio/flow.go)
- **R-009** Accept only allow or ask from the judge. A malformed answer, an unknown decision, or an allow whose `matched_allow` is not an allow rule of that unit's card ends in ask. (P2; D-039; internal/judge/check.go)
- **R-010** Evaluate hard rules as deterministic Go code before cards and the judge, and let nothing (configuration, a card, learning or the judge) override a match. (P3; D-004, D-063; internal/hookio/flow.go)
- **R-011** Let learning only write proposals. A change that adds an allow reaches a card only through the user's approval in `nod review`. A tightening change, such as an ask example from a user's denial or a flag, may go straight to the card through `card.Store.AddAskExample`. (P4; D-005, D-043, D-073; internal/learn/learner.go, internal/card/card.go)
- **R-012** Keep every new allow rule of a proposal behind `learn.PostCheck`: it must rest on at least one allow example whose command matches no built-in or configured hard rule. (D-048; internal/learn/postcheck.go)
- **R-013** Give the model only the command, where it runs, the user's own messages and cards, plus facts for the judge. Never give it tool output, assistant messages, tool descriptions or file contents. (P5; D-006, D-047, D-065, D-080; the `Input` type in internal/judge/prompt.go, internal/learn/prompt.go)
- **R-014** Put everything a prompt carries from a command, a card or a user message inside the one `<data>`…`</data>` block as JSON, which the system prompt declares to be data. (D-065; internal/judge/prompt.go, internal/learn/prompt.go)
- **R-015** Fall through on every failure: log the error and return no decision. Never let an error, a timeout or unreadable input become an allow. (P6; D-002; spec §4.3)
- **R-016** Learn a denial only from positive evidence. A call that the transcript does not show as rejected by the user is "not found", never a denial. (P7; D-074, D-099; internal/transcript/transcript.go, internal/transcript/codex.go)
- **R-017** Never write `settings.json`; `nod init` only prints the snippet. Never read configuration from inside a repository: configuration and data live only in the data directory. (D-012, D-013, D-016; cmd/nod/init.go)
- **R-018** Never read, store or send a Claude plan's OAuth token. Reach the plan only by running the user's own `claude -p`. (D-054; internal/backend/cli.go)
- **R-019** Assume the agent being judged may rewrite the data directory. Record the hash of every card and `config.yaml` nod writes, and let only output to a terminal settle a "changed outside nod" warning or record a file as the user's. Output an agent reads settles nothing. (spec §10.2; D-090; internal/store/tamper.go, cmd/nod/init.go)
- **R-020** Never write the value of a secret or of an API key variable to a file, a log or a prompt. Record only whether such a variable is set. (D-057; cmd/nod/debugdump.go)
