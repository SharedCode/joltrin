package main

import "testing"

func TestRewrite(t *testing.T) {
	by := map[string]*page{"getting_started.md": {Slug: "getting-started"}}
	cases := map[string]string{
		"GETTING_STARTED.md#run":      "/docs/getting-started/#run",
		"getting_started.md":          "/docs/getting-started/",
		"./GETTING_STARTED.md":        "/docs/getting-started/",
		"../examples/README.md":       "https://github.com/SharedCode/joltrin/blob/master/examples/README.md",
		"../examples/verify_barrier/": "https://github.com/SharedCode/joltrin/tree/master/examples/verify_barrier",
		"https://example.com/a.md":    "https://example.com/a.md",
		"../../outside.md":            "../../outside.md",
		"#local":                      "#local",
		"mailto:a@b.co":               "mailto:a@b.co",
		"OTHER.md":                    "https://github.com/SharedCode/joltrin/blob/master/docs/OTHER.md",
	}
	for in, want := range cases {
		if got := rewrite(in, by, false); got != want {
			t.Errorf("rewrite(%q) = %q, want %q", in, got, want)
		}
	}
	if got := rewrite("img/a.png", by, true); got != "https://raw.githubusercontent.com/SharedCode/joltrin/master/docs/img/a.png" {
		t.Errorf("image: %q", got)
	}
}
