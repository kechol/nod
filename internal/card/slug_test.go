package card

import "testing"

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"git push":                "git-push",
		"gh pr create":            "gh-pr-create",
		"WebFetch:example.com":    "webfetch--example.com",
		"mcp:github/create_issue": "mcp--github--create_issue",
		"find -exec":              "find--exec",
		"npm --userconfig":        "npm---userconfig",
		"..":                      "_.",
		".hidden":                 "_hidden",
		"a/../../b":               "a--..--..--b",
		"日本":                      "__",
		"":                        "_",
		"[":                       "_",
	}
	for key, want := range cases {
		if got := Slug(key); got != want {
			t.Errorf("Slug(%q) = %q, want %q", key, got, want)
		}
	}
	if got := Path("/d", "git push"); got != "/d/cards/git-push.yaml" {
		t.Errorf("Path = %q", got)
	}
}
