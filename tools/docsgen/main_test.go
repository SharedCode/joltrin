package main

import (
	"bytes"
	"encoding/json"
	"html/template"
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

func TestStructuredDataRendersAsSafeJSON(t *testing.T) {
	tpl, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		t.Fatal(err)
	}
	p := &page{Slug: "a", Title: "A <b> & \"c\" \u2028 d", Desc: "</script><script>alert(1)</script>"}
	url := "https://joltrinhq.com/docs/a/"
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, view{Page: p, URL: url, LD: structuredData(p, url)}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "<script>alert(1)") {
		t.Fatal("description injected a script element")
	}
	start := strings.Index(out, `<script type="application/ld+json">`)
	end := strings.Index(out[start:], "</script>")
	if start < 0 || end < 0 {
		t.Fatal("no ld+json block")
	}
	block := out[start+len(`<script type="application/ld+json">`) : start+end]
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(block), &doc); err != nil {
		t.Fatalf("not valid json: %v\n%s", err, block)
	}
	if len(doc.Graph) != 2 || doc.Graph[0]["headline"] != p.Title || doc.Graph[0]["url"] != url {
		t.Fatalf("unexpected graph: %v", doc.Graph)
	}
	items := doc.Graph[1]["itemListElement"].([]any)
	if len(items) != 3 || items[2].(map[string]any)["item"] != url {
		t.Fatalf("breadcrumb: %v", items)
	}
	if strings.ContainsAny(block, "\u2028\u2029") {
		t.Fatalf("raw line separator in json: %q", block)
	}
}

func TestDescFromNavSurvivesRender(t *testing.T) {
	p := &page{Slug: "a", File: "A.md", Desc: "Written by hand."}
	if err := render(p, []byte("# Title\n\nDate: January 1\n"), map[string]*page{"a.md": p}); err != nil {
		t.Fatal(err)
	}
	if p.Desc != "Written by hand." {
		t.Errorf("desc = %q, want the one from nav.json", p.Desc)
	}
	q := &page{Slug: "b", File: "B.md"}
	if err := render(q, []byte("# Title\n\nFirst paragraph.\n"), map[string]*page{"b.md": q}); err != nil {
		t.Fatal(err)
	}
	if q.Desc != "First paragraph." {
		t.Errorf("desc = %q, want the first paragraph", q.Desc)
	}
}
