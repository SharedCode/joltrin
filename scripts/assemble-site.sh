#!/usr/bin/env bash
# Assembles the site exactly as the Pages deploy publishes it, then checks that
# every local file the pages point at is really in it. The deploy workflow and
# the pull request check both run this script, so what a PR proves is what ships.
# It expects demo-intent/intent.wasm, demo/sop.wasm, demo-agents/sop-agents.wasm, demo-btree/arena.wasm, demo-play/play.wasm, the wasm_exec.js files
# and sop-arena/dist to be built already.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"
SITE="${1:-_site}"

rm -rf "$SITE"
mkdir -p "$SITE/arena" "$SITE/agents" "$SITE/btree" "$SITE/private-intent" "$SITE/about" "$SITE/pilot" "$SITE/engine" "$SITE/compare" "$SITE/teaching-agents" "$SITE/demos" "$SITE/pricing" "$SITE/secure-agents" "$SITE/docs" "$SITE/play" "$SITE/assets"

# The homepage: joltrinhq.com/
cp demo/index.html demo/tailwind.css demo/404.html demo/favicon.svg demo/favicon.ico demo/og-image.png demo/logo-mark.png demo/robots.txt demo/llms.txt demo/sitemap.xml "$SITE/"
# The storage engine (WASM) lives at joltrinhq.com/engine/ and shares the homepage styles and icons.
cp engine/index.html demo/tailwind.css demo/sop.wasm demo/wasm_exec.js demo/favicon.svg demo/favicon.ico demo/og-image.png demo/logo-mark.png "$SITE/engine/"
# The tool comparison, Teaching Agents Pro, the demos and the plans have a page each and share the homepage styles.
for page in compare teaching-agents demos pricing; do
  cp "$page/index.html" demo/tailwind.css demo/favicon.svg demo/favicon.ico demo/og-image.png demo/logo-mark.png "$SITE/$page/"
done
# The documentation index lives at joltrinhq.com/docs/
cp docs/index.html "$SITE/docs/"
# The Markdown files listed in docs/nav.json become pages at joltrinhq.com/docs/<name>/
# (GOWORK=off: the generator is its own module, outside go.work). Their URLs join the sitemap.
case "$SITE" in /*) site_abs="$SITE" ;; *) site_abs="$REPO_ROOT/$SITE" ;; esac
doc_urls="$(cd tools/docsgen && GOWORK=off go run . "$REPO_ROOT" "$site_abs")"
# The homepage loads its replay and videos from ./assets/. Every file there ships.
cp -r docs/assets/. "$SITE/assets/"
# SOP Arena lives at a subpath of the same site: joltrinhq.com/arena/
cp -r sop-arena/dist/. "$SITE/arena/"
# Agent verification barrier (verify in WASM) lives at joltrinhq.com/agents/
cp demo-agents/index.html demo-agents/tailwind.css demo-agents/sop-agents.wasm demo-agents/wasm_exec.js demo-agents/favicon.svg demo-agents/favicon.ico demo-agents/og-image.png demo-agents/logo-mark.png "$SITE/agents/"
# Joltrin Arena B-tree challenge (the in-memory B-tree in WASM) lives at joltrinhq.com/btree/
cp demo-btree/index.html demo-btree/tailwind.css demo-btree/arena.wasm demo-btree/wasm_exec.js demo-btree/favicon.svg demo-btree/favicon.ico demo-btree/og-image.png demo-btree/logo-mark.png "$SITE/btree/"
# Joltrin Gatekeeper, the game (verify in WASM), lives at joltrinhq.com/play/
cp play/index.html play/play.js play/mini.js play/favicon.svg play/favicon.ico play/og-image.png play/logo-mark.png demo-play/play.wasm demo-play/wasm_exec.js "$SITE/play/"
# Private Intent (the intent package in WASM) lives at joltrinhq.com/private-intent/
cp demo-intent/index.html demo-intent/tailwind.css demo-intent/intent.wasm demo-intent/wasm_exec.js demo-intent/favicon.svg demo-intent/favicon.ico demo-intent/og-image.png demo-intent/logo-mark.png "$SITE/private-intent/"
# About the Founder lives at joltrinhq.com/about/
cp about/index.html about/tailwind.css about/favicon.svg about/favicon.ico about/og-image.png about/logo-mark.png about/gerard-louis-recinto.jpg about/gerardo-recinto.jpg "$SITE/about/"
# The pilot worksheet lives at joltrinhq.com/pilot/ and shares the About page styles and icons.
cp pilot/index.html about/tailwind.css about/favicon.svg about/favicon.ico about/og-image.png about/logo-mark.png "$SITE/pilot/"
# Where Stripe sends someone who bought Pro. It has no search listing, so it is not in the sitemap.
mkdir -p "$SITE/thanks"
cp thanks/index.html "$SITE/thanks/"
# Agent security page lives at joltrinhq.com/secure-agents/ and shares the About page styles and icons.
cp secure-agents/index.html about/tailwind.css about/favicon.svg about/favicon.ico about/og-image.png about/logo-mark.png "$SITE/secure-agents/"
# Every line must be a docs URL. A stray message on stdout would end up in the sitemap.
bad_urls="$(printf '%s\n' "$doc_urls" | grep -vE '^https://joltrinhq\.com/docs/[a-z0-9-]+/$' || true)"
if [ -n "$bad_urls" ]; then
  echo "Error: docsgen printed something that is not a docs URL:" >&2
  printf '%s\n' "$bad_urls" >&2
  exit 1
fi
while IFS= read -r line; do
  case "$line" in
    '</urlset>') printf '%s\n' "$doc_urls" | sed -E 's|.*|  <url><loc>&</loc></url>|' ;;
  esac
  printf '%s\n' "$line"
done < "$SITE/sitemap.xml" > "$SITE/sitemap.xml.new"
mv "$SITE/sitemap.xml.new" "$SITE/sitemap.xml"
# The loop adds the entries only when it meets the closing tag on its own line. Check they landed.
if [ "$(grep -cE '<loc>https://joltrinhq\.com/docs/[a-z0-9-]+/</loc>' "$SITE/sitemap.xml")" -lt "$(printf '%s\n' "$doc_urls" | grep -c .)" ]; then
  echo "Error: the docs pages are missing from sitemap.xml (is </urlset> on its own line?)" >&2
  exit 1
fi
# The homepage carries its stylesheets and the install button script inside the page.
# A new visitor then needs one request before the first paint, not four.
python3 - "$SITE" <<'PY'
import pathlib, re, sys
site = pathlib.Path(sys.argv[1])
html = (site / "index.html").read_text(encoding="utf-8")
parts = [
    ('<link rel="stylesheet" href="./tailwind.css" />', "tailwind.css", "style"),
    ('<link rel="stylesheet" href="/assets/site.css" />', "assets/site.css", "style"),
    ('<link rel="stylesheet" href="/assets/reading.css" />', "assets/reading.css", "style"),
    ('<script src="./assets/get-joltrin.js"></script>', "assets/get-joltrin.js", "script"),
]
for tag, name, kind in parts:
    text = (site / name).read_text(encoding="utf-8")
    if html.count(tag) != 1:
        sys.exit(f"Error: the homepage must have this exactly once: {tag}")
    banned = [f"</{kind}", "<!--"] + (["@import", "url("] if kind == "style" else [])
    left = text.lower().replace("url(/assets/fonts/", "")
    for word in banned:
        if word in left:
            sys.exit(f"Error: {name} cannot go inside the homepage: it has {word} (the only url() allowed is a font in /assets/fonts/)")
    html = html.replace(tag, f"<{kind}>{text}</{kind}>")
if 'rel="stylesheet"' in html:
    sys.exit("Error: the homepage has a stylesheet that is not in this list")
(site / "index.html").write_text(html, encoding="utf-8")

# Every page has the page fade rule inside it. From a linked stylesheet the rule can
# reach Chrome too late, and the page then logs "ViewTransition opt-in disabled".
fade = ("<style>@media (prefers-reduced-motion:no-preference){@supports not (-moz-appearance:none)"
        "{@view-transition{navigation:auto}}}</style>")
for page in sorted(site.rglob("*.html")):
    html = page.read_text(encoding="utf-8")
    if "@view-transition" in html:
        continue
    html, found = re.subn(r"<head(\s[^>]*)?>", lambda m: m.group(0) + fade, html, flags=re.IGNORECASE)
    if found != 1:
        sys.exit(f"Error: {page} must have a <head> tag exactly once, found {found}")
    page.write_text(html, encoding="utf-8")
PY
# Response headers for the Cloudflare deployment.
cp deploy/cloudflare/_headers deploy/cloudflare/_redirects "$SITE/"
# Security contact for researchers (RFC 9116).
mkdir -p "$SITE/.well-known"
cp demo/.well-known/security.txt "$SITE/.well-known/"

fail=0

# Every joltrinhq.com page that demo/llms.txt (the source of the file the site
# ships) points assistants at must be in the finished sitemap.
while IFS= read -r url; do
  if ! grep -qF "<loc>$url</loc>" "$SITE/sitemap.xml"; then
    echo "Error: llms.txt links $url but it is not in sitemap.xml" >&2
    fail=1
  fi
done < <(grep -oE 'https://joltrinhq\.com/[a-z0-9/_-]*' demo/llms.txt | sort -u)

# Every ./ path a page names must exist. This covers src, href and poster
# attributes and ./assets/ paths written inside scripts, which is how the demo
# video is loaded.
for page in index.html agents/index.html btree/index.html private-intent/index.html about/index.html pilot/index.html engine/index.html compare/index.html teaching-agents/index.html demos/index.html pricing/index.html secure-agents/index.html docs/index.html play/index.html; do
  dir="$(dirname "$page")"
  refs=$(grep -oE "(src|href|poster)=[\"']\./[^\"'#?]+[\"']|['\"]\./assets/[^\"'#?]+['\"]" "$SITE/$page" \
    | grep -oE '\./[^"'"'"'#?]+' | sed -E 's/^\.\///' | sort -u || true)
  for ref in $refs; do
    path="$SITE/$dir/$ref"; [ "$dir" = "." ] && path="$SITE/$ref"
    if [ ! -e "$path" ]; then
      echo "Error: $page references ./$ref but it is not in the site" >&2
      fail=1
    fi
  done
done

# Videos are YouTube embeds only. A local video file or a <video> tag on a page
# once shipped without its files and showed a black box, so neither is allowed.
if grep -nE '<video|\.(mp4|webm|mov)' "$SITE/index.html" "$SITE/agents/index.html" "$SITE/btree/index.html" "$SITE/private-intent/index.html" "$SITE/about/index.html" "$SITE/pilot/index.html" "$SITE/engine/index.html" "$SITE/compare/index.html" "$SITE/teaching-agents/index.html" "$SITE/demos/index.html" "$SITE/pricing/index.html" "$SITE/docs/index.html" "$SITE/play/index.html"; then
  echo "Error: pages must embed videos from YouTube, not a local video file or <video> tag" >&2
  fail=1
fi
for video in "$SITE"/assets/*.mp4 "$SITE"/assets/*.webm "$SITE"/assets/*.mov; do
  if [ -f "$video" ]; then
    echo "Error: video files must not be published in the site, use a YouTube link: $video" >&2
    fail=1
  fi
done

# Every page in the sitemap must be a real page in the site.
sitemap_pages=0
while IFS= read -r url; do
  sitemap_pages=$((sitemap_pages + 1))
  case "$url" in
    https://joltrinhq.com|https://joltrinhq.com/) page="index.html" ;;
    https://joltrinhq.com/*)
      page="${url#https://joltrinhq.com/}"
      page="${page%%[?#]*}"
      case "$page" in
        "") page="index.html" ;;
        */) page="${page}index.html" ;;
        *.html) ;;
        *) page="$page/index.html" ;;
      esac
      ;;
    *)
      echo "Error: sitemap.xml lists an unexpected URL: $url" >&2
      fail=1
      continue
      ;;
  esac
  case "/$page/" in
    */../*|*/./*)
      echo "Error: sitemap.xml lists a noncanonical path: $url" >&2
      fail=1
      continue
      ;;
  esac
  if [ ! -f "$SITE/$page" ]; then
    echo "Error: sitemap.xml lists $url but $SITE/$page does not exist" >&2
    fail=1
  fi
done < <(grep -oE '<loc>[^<]+</loc>' "$SITE/sitemap.xml" | sed -E 's|</?loc>||g')
if [ "$sitemap_pages" = 0 ]; then
  echo "Error: sitemap.xml contains no page URLs" >&2
  fail=1
fi

# Cloudflare refuses the whole deploy when one path has two redirect rules, and a
# rule for a path that has its own page hides that page.
twice=$(awk '!/^#/ && NF { print $1 }' "$SITE/_redirects" | sort | uniq -d)
if [ -n "$twice" ]; then
  echo "Error: _redirects has more than one rule for:" $twice >&2
  fail=1
fi
while read -r from _; do
  case "$from" in
    */) if [ -f "$SITE${from}index.html" ]; then
          echo "Error: _redirects sends $from away, but it is a page" >&2
          fail=1
        fi ;;
  esac
done < <(awk '!/^#/ && NF' "$SITE/_redirects")

[ "$fail" = 0 ] || exit 1
echo "Site assembled in $SITE and every referenced file is present."
