package normalize

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func reasonOf(t *testing.T, err error) string {
	t.Helper()
	var f *Fallthrough
	if !errors.As(err, &f) {
		t.Fatalf("error %v is not a Fallthrough", err)
	}
	return f.Reason
}

func TestWebFetchKeys(t *testing.T) {
	cases := map[string]string{
		"https://example.com/docs?q=1":          "WebFetch:example.com",
		"http://Docs.Example.COM./a":            "WebFetch:docs.example.com",
		"https://user:pw@example.org:8443/x":    "WebFetch:example.org",
		"https://[2001:db8::1]/":                "WebFetch:2001:db8::1",
		"https://api.example.net/v1#frag":       "WebFetch:api.example.net",
		"https://sub.domain.example.com:443/xy": "WebFetch:sub.domain.example.com",
	}
	for raw, want := range cases {
		in, _ := json.Marshal(map[string]string{"url": raw, "prompt": "summarize"})
		call, err := Normalize("WebFetch", in, "/w", nil)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if len(call.Units) != 1 || call.Units[0].Key != want || call.Units[0].Argv[0] != raw || call.Command != raw {
			t.Errorf("%s: %+v", raw, call)
		}
	}
}

func TestWebFetchInvalidURLFallsThrough(t *testing.T) {
	for _, in := range []string{
		`{"url":"not a url"}`,
		`{"url":"ftp://example.com/x"}`,
		`{"url":"https://"}`,
		`{"url":"https:///path"}`,
		`{"url":"mailto:a@example.com"}`,
		`{"url":"https://exa mple.com/"}`,
		`{"url":"%zz"}`,
		`{"url":""}`,
		`{}`,
		`{"url":5}`,
		`[1]`,
	} {
		_, err := Normalize("WebFetch", json.RawMessage(in), "/w", nil)
		if got := reasonOf(t, err); got != ReasonInvalidURL {
			t.Errorf("%s: reason %q, want %q", in, got, ReasonInvalidURL)
		}
	}
}

func TestMCPKeys(t *testing.T) {
	call, err := Normalize("mcp__github__create_issue", json.RawMessage(`{"title":"x","repo":"o/r"}`), "/w", nil)
	if err != nil {
		t.Fatal(err)
	}
	if call.Units[0].Key != "mcp:github/create_issue" || call.Units[0].Argv[0] != `{"repo":"o/r","title":"x"}` {
		t.Fatalf("%+v", call.Units)
	}
	call, err = Normalize("mcp__claude_ai_Gmail__send_message", json.RawMessage(`{}`), "/w", nil)
	if err != nil || call.Units[0].Key != "mcp:claude_ai_Gmail/send_message" {
		t.Fatalf("%+v %v", call, err)
	}
	call, err = Normalize("mcp__srv__tool__with__parts", nil, "/w", nil)
	if err != nil || call.Units[0].Key != "mcp:srv/tool__with__parts" || call.Units[0].Argv[0] != "{}" {
		t.Fatalf("%+v %v", call, err)
	}
}

func TestMCPSizeLimit(t *testing.T) {
	// The canonical form is what is measured: whitespace does not count.
	pad := strings.Repeat("a", MaxMCPInput-len(`{"v":""}`))
	in := []byte(`{ "v" : "` + pad + `" }`)
	if _, err := Normalize("mcp__s__t", in, "/w", nil); err != nil {
		t.Fatalf("exactly %d bytes: %v", MaxMCPInput, err)
	}
	in = []byte(`{"v":"` + pad + `a"}`)
	_, err := Normalize("mcp__s__t", in, "/w", nil)
	if got := reasonOf(t, err); got != ReasonInputTooLarge {
		t.Fatalf("reason %q", got)
	}
}

func TestMCPBadInput(t *testing.T) {
	if _, err := Normalize("mcp__s__t", json.RawMessage(`{`), "/w", nil); reasonOf(t, err) != ReasonInvalidInput {
		t.Fatal(err)
	}
	for _, name := range []string{"mcp__", "mcp__server", "mcp____tool", "mcp__server__"} {
		if _, err := Normalize(name, json.RawMessage(`{}`), "/w", nil); reasonOf(t, err) != ReasonNoKey {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOtherToolsHaveNoKey(t *testing.T) {
	for _, name := range []string{"Edit", "Write", "Read", "Glob", "NotebookEdit", "Task", ""} {
		_, err := Normalize(name, json.RawMessage(`{"file_path":"/x"}`), "/w", nil)
		if got := reasonOf(t, err); got != ReasonNoKey {
			t.Errorf("%s: reason %q", name, got)
		}
	}
}

func TestBash(t *testing.T) {
	call, err := Normalize("Bash", json.RawMessage(`{"command":"cd sub && git -C .. push","description":"Push"}`), "/w", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(call.Units) != 2 || call.Units[1].Key != "git push" || call.Units[1].EffCwd != "/w/sub" || call.Command != "cd sub && git -C .. push" {
		t.Fatalf("%+v", call)
	}
	_, err = Normalize("Bash", json.RawMessage(`{"command":"for f in *; do rm $f; done"}`), "/w", nil)
	if reasonOf(t, err) != ReasonUnsupportedSyntax {
		t.Fatal(err)
	}
	for _, in := range []string{`{}`, `{"command":5}`, `nope`} {
		if _, err := Normalize("Bash", json.RawMessage(in), "/w", nil); reasonOf(t, err) != ReasonInvalidInput {
			t.Errorf("%s: %v", in, err)
		}
	}
	call, err = Normalize("Bash", json.RawMessage(`{"command":""}`), "/w", nil)
	if err != nil || len(call.Units) != 0 {
		t.Fatalf("%+v %v", call, err)
	}
}
