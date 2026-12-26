package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	// The site ships docs/assets itself, so those images do not depend on GitHub's raw host.
	if got := rewrite("assets/a.gif", by, true); got != "/assets/a.gif" {
		t.Errorf("site image: %q", got)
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

// A relative link in a published page must name a file that exists. A link such
// as ../kubernetes-gate/ is a 404 both on the site and on GitHub.
func TestPublishedPagesLinkOnlyToFilesThatExist(t *testing.T) {
	// Anchor on this source file so the paths hold wherever the test is started from.
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test source file")
	}
	docs := filepath.Join(filepath.Dir(self), "..", "..", "docs")
	nav, err := os.ReadFile(filepath.Join(docs, "nav.json"))
	if err != nil {
		t.Fatal(err)
	}
	files := regexp.MustCompile(`"file":\s*"([^"]+)"`).FindAllSubmatch(nav, -1)
	if len(files) == 0 {
		t.Fatal("no pages found in docs/nav.json")
	}
	link := regexp.MustCompile(`\]\(([^)\s]+)`)
	fence := regexp.MustCompile("(?s)```.*?```")
	code := regexp.MustCompile("`[^`\n]*`")
	for _, f := range files {
		page := filepath.Join(docs, string(f[1]))
		src, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		text := code.ReplaceAll(fence.ReplaceAll(src, nil), nil)
		for _, m := range link.FindAllSubmatch(text, -1) {
			dest, _, _ := strings.Cut(string(m[1]), "#")
			if dest == "" || strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") || strings.HasPrefix(dest, "/") {
				continue
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(page), dest)); err != nil {
				t.Errorf("%s links to %s, which does not exist", f[1], m[1])
			}
		}
	}
}

// Every table gets one wrapper that a keyboard can scroll. Raw HTML in a doc is
// dropped and code is escaped, so neither can leave a wrapper open.
func TestTablesGetOneBalancedWrapper(t *testing.T) {
	src := "# T\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<table class=\"x\"><tr><td>raw</td></tr></table>\n\n`<table>` and `</table>`\n\n| c |\n|---|\n| 3 |\n"
	p := &page{}
	if err := render(p, []byte(src), map[string]*page{}); err != nil {
		t.Fatal(err)
	}
	body := string(p.Body)
	for tag, want := range map[string]int{
		`<div class="wide" tabindex="0"><table>`: 2, "</table></div>": 2,
		"<table": 2, "</table>": 2, "<div": 2, "</div>": 2, "&lt;table&gt;": 1,
	} {
		if got := strings.Count(body, tag); got != want {
			t.Errorf("%q: got %d, want %d in\n%s", tag, got, want, body)
		}
	}
}

func TestSearchTitleFitsInASearchResult(t *testing.T) {
	for title, want := range map[string]string{
		"Examples": "Examples | Joltrin docs",
		"Agent protocols: MCP, A2A, and the verification barrier":              "Agent protocols: MCP, A2A, and the verification barrier",
		"SOP Platform Tools: Accelerating Productivity on a Proven Foundation": "SOP Platform Tools | Joltrin docs",
	} {
		if got := (page{Title: title}).SearchTitle(); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}
