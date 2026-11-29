// Package shell turns a Bash command into units and keys.
package shell

// Unit is the smallest part of one tool call that nod judges (spec §5.1).
type Unit struct {
	Key        string   `json:"key"`
	Argv       []string `json:"argv"`
	Dynamic    bool     `json:"dynamic,omitempty"`
	StdinPipe  bool     `json:"stdin_pipe,omitempty"`
	Redirects  []Redir  `json:"redirects,omitempty"`
	Env        []string `json:"env,omitempty"`
	Background bool     `json:"background,omitempty"`
	Via        []string `json:"via,omitempty"`
	EffCwd     string   `json:"eff_cwd,omitempty"`
}

// Redir is one redirection of a unit.
type Redir struct {
	Op      string `json:"op"`
	Target  string `json:"target"`
	Dynamic bool   `json:"dynamic,omitempty"`
}
