// docsgen renders the Markdown files listed in docs/nav.json into static HTML
// pages under <site>/docs/<slug>/, with a section sidebar, previous and next
// links and a link back to the source on GitHub. It prints the page URLs, one
// per line, so the assemble script can add them to the sitemap.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

const (
	siteURL = "https://joltrinhq.com"
	repoURL = "https://github.com/SharedCode/joltrin"
)

type navSection struct {
	Section string  `json:"section"`
	Pages   []*page `json:"pages"`
}

type page struct {
	Slug, File  string
	Title, Desc string
	Body        template.HTML
	Section     string
	Prev, Next  *page
}

type view struct {
	Page *page
	Nav  []*navSection
	Repo string
	URL  string
	LD   any
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: docsgen <repo-root> <site-dir>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
}

func readDoc(docs *os.Root, name string) ([]byte, error) {
	f, err := docs.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func run(root, site string) error {
	docs, err := os.OpenRoot(filepath.Join(root, "docs"))
	if err != nil {
		return err
	}
	defer docs.Close()
	raw, err := readDoc(docs, "nav.json")
	if err != nil {
		return err
	}
	var nav []*navSection
	if err := json.Unmarshal(raw, &nav); err != nil {
		return fmt.Errorf("docs/nav.json: %w", err)
	}
	bySlug := map[string]*page{}
	byFile := map[string]*page{}
	var all []*page
	for _, s := range nav {
		for _, p := range s.Pages {
			if !filepath.IsLocal(p.Slug) || p.Slug == "." || filepath.Base(p.Slug) != p.Slug || p.File == "" || bySlug[p.Slug] != nil {
				return fmt.Errorf("docs/nav.json: bad or duplicate page %+v", p)
			}
			p.Section = s.Section
			bySlug[p.Slug], byFile[strings.ToLower(p.File)] = p, p
			all = append(all, p)
		}
	}
	for i, p := range all {
		if i > 0 {
			p.Prev = all[i-1]
		}
		if i+1 < len(all) {
			p.Next = all[i+1]
		}
	}
	tpl, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(site, 0700); err != nil {
		return err
	}
	out, err := os.OpenRoot(site)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := out.Mkdir("docs", 0700); err != nil && !os.IsExist(err) {
		return err
	}
	// Render every page first: the sidebar shows every page's title.
	for _, p := range all {
		src, err := readDoc(docs, p.File)
		if err != nil {
			return fmt.Errorf("%s is listed in docs/nav.json: %w", p.File, err)
		}
		if err := render(p, src, byFile); err != nil {
			return fmt.Errorf("%s: %w", p.File, err)
		}
	}
	for _, p := range all {
		dir := filepath.Join("docs", p.Slug)
		if err := out.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		var buf bytes.Buffer
		pageURL := siteURL + "/docs/" + p.Slug + "/"
		if err := tpl.Execute(&buf, view{Page: p, Nav: nav, Repo: repoURL, URL: pageURL, LD: structuredData(p, pageURL)}); err != nil {
			return err
		}
		f, err := out.OpenFile(filepath.Join(dir, "index.html"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err := buf.WriteTo(f); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Println(siteURL + "/docs/" + p.Slug + "/")
	}
	return nil
}

var h1 = regexp.MustCompile(`(?m)^#\s+(.+?)\s*$`)

// structuredData returns the page's schema.org data: a TechArticle and the
// breadcrumb Home, Docs, page. The template encodes it as JSON itself, so
// quotes, angle brackets and line separators in a title are escaped and the
// value cannot close the script element.
func structuredData(p *page, pageURL string) map[string]any {
	return map[string]any{
		"@context": "https://schema.org",
		"@graph": []any{
			map[string]any{
				"@type":       "TechArticle",
				"headline":    p.Title,
				"description": p.Desc,
				"url":         pageURL,
				"inLanguage":  "en",
				"image":       siteURL + "/og-image.png",
				"isPartOf":    map[string]any{"@type": "WebSite", "name": "Joltrin", "url": siteURL + "/"},
				"publisher":   map[string]any{"@type": "Organization", "name": "Joltrin", "url": siteURL + "/"},
			},
			map[string]any{
				"@type": "BreadcrumbList",
				"itemListElement": []any{
					map[string]any{"@type": "ListItem", "position": 1, "name": "Joltrin", "item": siteURL + "/"},
					map[string]any{"@type": "ListItem", "position": 2, "name": "Docs", "item": siteURL + "/docs/"},
					map[string]any{"@type": "ListItem", "position": 3, "name": p.Title, "item": pageURL},
				},
			},
		},
	}
}

func render(p *page, src []byte, byFile map[string]*page) error {
	if m := h1.FindSubmatch(src); m != nil {
		p.Title = strings.TrimSpace(strings.Trim(string(m[1]), "*`"))
	} else {
		p.Title = p.Slug
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	doc := md.Parser().Parse(text.NewReader(src))
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Link:
			v.Destination = []byte(rewrite(string(v.Destination), byFile, false))
		case *ast.Image:
			v.Destination = []byte(rewrite(string(v.Destination), byFile, true))
		case *ast.Paragraph:
			if p.Desc == "" {
				p.Desc = firstText(v, src)
			}
		}
		return ast.WalkContinue, nil
	})
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, src, doc); err != nil {
		return err
	}
	// A code block that scrolls must be reachable by keyboard.
	// Wide code and tables scroll sideways on a phone. tabindex lets a keyboard reach and scroll them.
	p.Body = template.HTML(strings.NewReplacer(
		"<pre>", `<pre tabindex="0">`,
		"<table>", `<div class="wide" tabindex="0"><table>`,
		"</table>", "</table></div>",
	).Replace(buf.String()))
	return nil
}

func firstText(n ast.Node, src []byte) string {
	var b strings.Builder
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(src))
			b.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	s := strings.Join(strings.Fields(b.String()), " ")
	if len(s) > 155 {
		s = s[:155]
		if i := strings.LastIndex(s, " "); i > 0 {
			s = s[:i]
		}
		s += "..."
	}
	return html.UnescapeString(s)
}

// rewrite points a link at another docs page when there is one, at the file on
// GitHub when the target is a repository file, and leaves absolute URLs and
// in-page anchors alone.
func rewrite(dest string, byFile map[string]*page, image bool) string {
	if dest == "" || strings.HasPrefix(dest, "#") || strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") || strings.HasPrefix(dest, "/") {
		return dest
	}
	file, frag, _ := strings.Cut(dest, "#")
	if frag != "" {
		frag = "#" + frag
	}
	repoPath := path.Clean(path.Join("docs", file))
	if repoPath == ".." || strings.HasPrefix(repoPath, "../") {
		return dest // points outside the repository, so there is no page to link to
	}
	if t := byFile[strings.ToLower(strings.TrimPrefix(repoPath, "docs/"))]; t != nil && strings.HasPrefix(repoPath, "docs/") {
		return "/docs/" + t.Slug + "/" + frag
	}
	if asset, ok := strings.CutPrefix(repoPath, "docs/assets/"); ok && image {
		return "/assets/" + asset
	}
	if image {
		return "https://raw.githubusercontent.com/SharedCode/joltrin/master/" + repoPath
	}
	kind := "blob"
	if strings.HasSuffix(file, "/") || path.Ext(file) == "" {
		kind = "tree"
	}
	return repoURL + "/" + kind + "/master/" + repoPath + frag
}

// SearchTitle is the page's name in a search result, which cuts text at about 60 characters.
// A long name drops the site's name first, then its subtitle.
func (p page) SearchTitle() string {
	const site, limit = " | Joltrin docs", 60
	if utf8.RuneCountInString(p.Title+site) <= limit {
		return p.Title + site
	}
	if utf8.RuneCountInString(p.Title) <= limit {
		return p.Title
	}
	name, _, _ := strings.Cut(p.Title, ": ")
	return name + site
}

const pageTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Page.SearchTitle}}</title>
<meta name="description" content="{{.Page.Desc}}">
<link rel="canonical" href="{{.URL}}">
<meta property="og:title" content="{{.Page.SearchTitle}}">
<meta property="og:description" content="{{.Page.Desc}}">
<meta property="og:url" content="{{.URL}}">
<meta property="og:image" content="https://joltrinhq.com/og-image.png">
<meta name="twitter:card" content="summary_large_image">
<script type="application/ld+json">{{.LD}}</script>
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<style>
:root{--bg:#fff;--fg:#0f172a;--mut:#475569;--line:#e2e8f0;--acc:#0b5fff;--code:#f1f5f9;--side:#f8fafc}
@media(prefers-color-scheme:dark){:root{--bg:#0b1020;--fg:#e2e8f0;--mut:#94a3b8;--line:#1e293b;--acc:#7aa7ff;--code:#111a30;--side:#0e1428}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%;scroll-padding-top:4.5rem}
@media(prefers-reduced-motion:no-preference){@supports not (-moz-appearance:none){@view-transition{navigation:auto}}::view-transition{pointer-events:none}::view-transition-group(root),::view-transition-old(root),::view-transition-new(root){animation-duration:.16s}}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.65 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
a{color:var(--acc)}a:focus-visible,summary:focus-visible,input:focus-visible,.wide:focus-visible,pre:focus-visible{outline:2px solid var(--acc);outline-offset:2px}
header{position:sticky;top:0;z-index:5;display:flex;gap:1rem;align-items:center;padding:.7rem 1.25rem;background:var(--bg);border-bottom:1px solid var(--line)}
header .brand{font-weight:700;color:var(--fg);text-decoration:none}header .sp{flex:1}
header a.link{color:var(--mut);text-decoration:none;font-size:.95rem}header a.link:hover{color:var(--fg)}
.layout{display:grid;grid-template-columns:17rem minmax(0,1fr);max-width:78rem;margin:0 auto}
aside{border-right:1px solid var(--line);background:var(--side);padding:1rem 1rem 3rem;position:sticky;top:3.2rem;align-self:start;height:calc(100vh - 3.2rem);overflow:auto}
aside h2{font-size:.72rem;text-transform:uppercase;letter-spacing:.07em;color:var(--mut);margin:1.2rem 0 .3rem}
aside ul{list-style:none;margin:0;padding:0}aside a{display:block;padding:.25rem .5rem;border-radius:6px;color:var(--fg);text-decoration:none;font-size:.93rem}
aside a:hover{background:var(--line)}aside a[aria-current=page]{background:var(--acc);color:var(--bg);font-weight:600}
#q{width:100%;padding:.45rem .6rem;border:1px solid var(--line);border-radius:6px;background:var(--bg);color:var(--fg);font:inherit;font-size:.9rem}
main{padding:2rem clamp(1rem,4vw,3rem) 4rem;min-width:0}article{max-width:48rem;overflow-wrap:break-word}
article h1{font-size:2rem;line-height:1.2;margin:.2rem 0 1rem}article h2{margin-top:2.2rem;padding-top:.4rem;border-top:1px solid var(--line)}
article img{max-width:100%;height:auto}.wide{overflow-x:auto;margin:1rem 0}article table{border-collapse:collapse}
article th,article td{border:1px solid var(--line);padding:.4rem .7rem;text-align:left}article th{background:var(--side)}
code{background:var(--code);padding:.1em .35em;border-radius:4px;font-size:.88em}
pre{background:var(--code);padding:1rem;border-radius:8px;overflow:auto;border:1px solid var(--line)}pre code{background:none;padding:0}
blockquote{margin:1rem 0;padding:.1rem 1rem;border-left:3px solid var(--acc);color:var(--mut)}
.crumb{font-size:.85rem;color:var(--mut)}.pn{display:flex;justify-content:space-between;gap:1rem;margin-top:3rem;padding-top:1rem;border-top:1px solid var(--line)}
.pn a{text-decoration:none;font-weight:600}.src{font-size:.9rem;margin-top:1.5rem}
details.mob{display:none}
@media(max-width:860px){.layout{display:block}aside{display:none}details.mob{display:block;margin:.5rem 1rem 0;border:1px solid var(--line);border-radius:8px;background:var(--side)}
details.mob summary{padding:.6rem .8rem;cursor:pointer;font-weight:600}details.mob nav{padding:0 .8rem .8rem}details.mob h2{font-size:.72rem;text-transform:uppercase;color:var(--mut);margin:.8rem 0 .2rem}
details.mob ul{list-style:none;margin:0;padding:0}details.mob a{display:block;padding:.3rem 0}}
.skip{position:absolute;left:-999px}.skip:focus{left:1rem;top:1rem;background:var(--bg);padding:.5rem;z-index:9}
</style>
</head>
<body>
<a class="skip" href="#content">Skip to content</a>
<header>
<a class="brand" href="/">Joltrin</a><a class="link" href="/docs/">Docs</a><span class="sp"></span>
<a class="link" href="/secure-agents/">Secure agents</a><a class="link" href="{{.Repo}}">GitHub</a>
</header>
<details class="mob"><summary>Documentation menu</summary><nav aria-label="Documentation">
{{range .Nav}}<h2>{{.Section}}</h2><ul>{{range .Pages}}<li><a href="/docs/{{.Slug}}/"{{if eq .Slug $.Page.Slug}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}</ul>{{end}}
</nav></details>
<div class="layout">
<aside><label class="crumb" for="q">Filter pages</label><input id="q" type="search" placeholder="Filter" autocomplete="off">
<nav aria-label="Documentation" id="side">
{{range .Nav}}<h2>{{.Section}}</h2><ul>{{range .Pages}}<li><a href="/docs/{{.Slug}}/"{{if eq .Slug $.Page.Slug}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}</ul>{{end}}
</nav></aside>
<main id="content"><article>
<div class="crumb"><a href="/docs/">Docs</a> / {{.Page.Section}}</div>
{{.Page.Body}}
<p class="src"><a href="{{.Repo}}/blob/master/docs/{{.Page.File}}">Edit this page on GitHub</a></p>
<div class="pn"><span>{{with .Page.Prev}}<a href="/docs/{{.Slug}}/" rel="prev">&larr; {{.Title}}</a>{{end}}</span><span>{{with .Page.Next}}<a href="/docs/{{.Slug}}/" rel="next">{{.Title}} &rarr;</a>{{end}}</span></div>
</article></main>
</div>
<script>
(function(){var q=document.getElementById('q'),s=document.getElementById('side');if(!q||!s)return;
q.addEventListener('input',function(){var v=q.value.toLowerCase();s.querySelectorAll('li').forEach(function(li){li.hidden=v&&li.textContent.toLowerCase().indexOf(v)<0});});})();
</script>
</body>
</html>
`
