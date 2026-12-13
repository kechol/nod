# Package boundaries

The packages and their roles are described in `docs/architecture.md` ("Packages", "Dependency direction").

- **R-001** Keep imports pointing from `cmd/nod` down to `store` and `shell`, as the dependency diagram draws them: `store` imports only `shell`, and `shell` imports no nod package. Add a new edge to the diagram in the same commit. (docs/architecture.md "Dependency direction")
- **R-002** Define what nod writes to the data directory and reads back in `internal/store`: event types, decisions, fact kinds, outcomes and their sources, reason codes other than normalization's, the attribution of an outcome to keys and the cards lock path. Use those names in other packages instead of spelling the strings again. (D-067; internal/store/events.go, internal/store/reason.go, internal/store/attribute.go, internal/store/lock.go)
- **R-003** Call a model only from `internal/backend`. `judge` and `learn` hand it a prompt and the tool the model must call, and read back the tool's input as JSON; they use the SDK only for schema types. (D-068; internal/backend/backend.go)
- **R-004** Import no nod package in the non-test code of `internal/transcript`. Have the caller pass in what it needs, such as the input canonicalizer, as a value. (docs/architecture.md "Dependency direction"; internal/hookio/app.go)
- **R-005** Keep `judge`, `normalize`, `shell` and `stats` free of process I/O (`os`, `os/exec`, the network), and give them their inputs as values. Do file and process access in `store`, `card`, `config`, `hard` (path resolution and git for facts), `hookio/project.go`, `learn/proposal.go`, `review`, `backend` and `cmd/nod`. (imports of internal/judge, internal/normalize, internal/shell and internal/stats)
- **R-006** Add no module besides `mvdan.cc/sh/v3`, `gopkg.in/yaml.v3` and `github.com/anthropics/anthropic-sdk-go/v2`. Write the rest with the standard library: the `flag` package for flags, and no TUI library. (D-010, D-037; go.mod)
