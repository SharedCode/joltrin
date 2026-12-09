package main

import (
	"encoding/json"
	"strings"
	"testing"
)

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

func TestStructuredData(t *testing.T) {
	p := &page{Slug: "a", Title: `A <b> & "c"`, Desc: "</script><script>alert(1)</script>"}
	js, err := structuredData(p, "https://joltrinhq.com/docs/a/")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), "</script>") || strings.Contains(string(js), "<b>") {
		t.Fatalf("json can break out of the script element: %s", js)
	}
	sep, err := structuredData(&page{Title: "a\u2028b\u2029c"}, "https://joltrinhq.com/docs/a/")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(sep), "\u2028\u2029") {
		t.Fatalf("raw line separator in json: %q", sep)
	}
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(js), &doc); err != nil {
		t.Fatalf("not valid json: %v", err)
	}
	if len(doc.Graph) != 2 || doc.Graph[0]["headline"] != p.Title || doc.Graph[0]["url"] != "https://joltrinhq.com/docs/a/" {
		t.Fatalf("unexpected graph: %v", doc.Graph)
	}
	items := doc.Graph[1]["itemListElement"].([]any)
	if len(items) != 3 || items[2].(map[string]any)["item"] != "https://joltrinhq.com/docs/a/" {
		t.Fatalf("breadcrumb: %v", items)
	}
}
