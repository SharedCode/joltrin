package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

type control struct {
	Status      string   `json:"status"`
	Severity    string   `json:"severity,omitempty"`
	Owner       string   `json:"owner"`
	Evidence    []string `json:"evidence,omitempty"`
	Tests       []string `json:"tests,omitempty"`
	Note        string   `json:"note"`
	Remediation string   `json:"remediation,omitempty"`
}

type exception struct {
	Control string `json:"control"`
	Reason  string `json:"reason"`
	Owner   string `json:"owner"`
	Expires string `json:"expires"` // YYYY-MM-DD
}

type assessment struct {
	Assessed   string             `json:"assessed"`
	Exceptions []exception        `json:"exceptions"`
	R2         map[string]control `json:"r2"`
	R3         map[string]control `json:"r3"`
	CSF        map[string]control `json:"csf"`
	R53        map[string]control `json:"r53"`
	SSDF       map[string]control `json:"ssdf"`
	SOC2       map[string]control `json:"soc2"`
	ASVS       map[string]control `json:"asvs"`
	SLSA       map[string]control `json:"slsa"`
	CIS        map[string]control `json:"cis"`
}

// framework is one catalog and the page its rows are written to.
type framework struct {
	name, catalog, doc string
	controls           map[string]control
}

const (
	nameR2 = "NIST SP 800-171 r2"
	nameR3 = "NIST SP 800-171 r3"
)

func (a assessment) frameworks() []framework {
	return []framework{
		{nameR2, "nist-800-171-r2", "NIST_800_171_REV2.md", a.R2},
		{nameR3, "nist-800-171-r3", "NIST_800_171_REV3.md", a.R3},
		{"NIST CSF 2.0", "nist-csf-2", "NIST_CSF_2.md", a.CSF},
		{"NIST SP 800-53 r5 Moderate", "nist-800-53-r5-moderate", "NIST_800_53_MODERATE.md", a.R53},
		{"NIST SSDF 1.1", "nist-ssdf-1.1", "NIST_SSDF.md", a.SSDF},
		{"SOC 2 Trust Services Criteria", "soc2-tsc", "SOC2_CRITERIA.md", a.SOC2},
		{"OWASP ASVS 5.0.0", "owasp-asvs-5.0", "OWASP_ASVS.md", a.ASVS},
		{"SLSA 1.2 build track", "slsa-build-1.2", "SLSA_BUILD.md", a.SLSA},
		{"CIS Kubernetes section 5", "cis-kubernetes-s5", "CIS_KUBERNETES.md", a.CIS},
	}
}

type requirement struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Text   string `json:"text"`
}

type row struct {
	Framework string `json:"framework"`
	ID        string `json:"id"`
	CMMC      string `json:"cmmc_l2_id,omitempty"`
	Family    string `json:"family"`
	Objective string `json:"objective"`
	control
}

var statusNames = map[string]string{
	"verified": "Implemented and verified", "unverified": "Implemented but unverified",
	"partial": "Partially implemented", "missing": "Missing", "not_applicable": "Not applicable",
	"inherited": "Inherited from provider", "organizational": "Requires organizational evidence",
	"not_assessed": "Not assessed",
}

var statusOrder = []string{"verified", "unverified", "partial", "missing", "not_applicable", "inherited", "organizational", "not_assessed"}

// CMMC Level 2 practice IDs are a family code, "L2" and the 800-171 r2 number.
var cmmcFamily = map[string]string{"3.1": "AC", "3.2": "AT", "3.3": "AU", "3.4": "CM", "3.5": "IA", "3.6": "IR",
	"3.7": "MA", "3.8": "MP", "3.9": "PS", "3.10": "PE", "3.11": "RA", "3.12": "CA", "3.13": "SC", "3.14": "SI"}

const (
	outDir   = "docs/compliance"
	pageData = "compliance-page/matrix.json"
)

func readFile(path string) ([]byte, error) {
	f, err := pathsafety.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func readJSON(path string, v any) error {
	b, err := readFile(path)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// resolve turns "file#text" into "file:line", failing if either is gone.
func resolve(root, ref string) (string, error) {
	file, want, anchored := strings.Cut(ref, "#")
	if !filepath.IsLocal(file) {
		return "", fmt.Errorf("evidence %q is outside the repository", ref)
	}
	f, err := pathsafety.Open(filepath.Join(root, file))
	if err != nil {
		return "", fmt.Errorf("evidence %q: %w", ref, err)
	}
	defer f.Close()
	if !anchored {
		return file, nil
	}
	sc := bufio.NewScanner(f)
	first := 0
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if !strings.Contains(line, want) {
			continue
		}
		// Prefer the declaration over an earlier mention in a comment.
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "func ") || strings.HasPrefix(t, "type ") {
			return fmt.Sprintf("%s:%d", file, n), nil
		}
		if first == 0 {
			first = n
		}
	}
	if first == 0 {
		return "", fmt.Errorf("evidence %q: text not found", ref)
	}
	return fmt.Sprintf("%s:%d", file, first), sc.Err()
}

// Only a plain Go test name may reach the -run argument.
var testName = regexp.MustCompile(`^Test[A-Za-z0-9_]*$`)

// runTests runs the cited tests once and returns those that passed, as "dir:Name".
func runTests(root string, cited []string) (map[string]bool, error) {
	byDir := map[string][]string{}
	for _, c := range cited {
		dir, name, ok := strings.Cut(c, ":")
		if !ok || !filepath.IsLocal(dir) || !testName.MatchString(name) {
			return nil, fmt.Errorf("test %q must be dir:TestName", c)
		}
		if !slices.Contains(byDir[dir], name) {
			byDir[dir] = append(byDir[dir], name)
		}
	}
	passed := map[string]bool{}
	for dir, names := range byDir {
		// #nosec G204 -- no shell; dir is a local path and names match testName.
		cmd := exec.Command("go", "test", "-count=1", "-json", "-run", "^("+strings.Join(names, "|")+")$", "./"+dir)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("cited tests failed in %s: %w", dir, err)
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var ev struct{ Action, Test string }
			if err := dec.Decode(&ev); err == io.EOF {
				break
			} else if err != nil {
				return nil, err
			}
			if ev.Action == "pass" && ev.Test != "" {
				passed[dir+":"+ev.Test] = true
			}
		}
		// A renamed or skipped test must not count as evidence.
		for _, n := range names {
			if !passed[dir+":"+n] {
				return nil, fmt.Errorf("cited test %s:%s did not run and pass", dir, n)
			}
		}
	}
	return passed, nil
}

func build(root string, a assessment, passed map[string]bool, today time.Time) ([]row, map[string]string, error) {
	var rows []row
	files := map[string]string{}
	for _, fw := range a.frameworks() {
		var cat struct {
			Source       string        `json:"source"`
			Version      string        `json:"version,omitempty"`
			Note         string        `json:"note,omitempty"`
			Requirements []requirement `json:"requirements"`
		}
		if err := readJSON(filepath.Join(root, "compliance/catalog", fw.catalog+".json"), &cat); err != nil {
			return nil, nil, err
		}
		if len(cat.Requirements) != len(fw.controls) {
			return nil, nil, fmt.Errorf("%s: %d requirements but %d assessed", fw.name, len(cat.Requirements), len(fw.controls))
		}
		for _, req := range cat.Requirements {
			c, ok := fw.controls[req.ID]
			if !ok {
				return nil, nil, fmt.Errorf("%s %s: not assessed", fw.name, req.ID)
			}
			switch c.Status {
			case "implemented":
				if len(c.Evidence) == 0 {
					return nil, nil, fmt.Errorf("%s %s: implemented without evidence", fw.name, req.ID)
				}
				c.Status = "unverified"
				if len(c.Tests) > 0 {
					c.Status = "verified"
				}
			case "partial", "missing", "not_applicable", "inherited", "organizational", "not_assessed":
				if c.Status == "partial" && len(c.Evidence) == 0 {
					return nil, nil, fmt.Errorf("%s %s: partial without evidence", fw.name, req.ID)
				}
			default:
				return nil, nil, fmt.Errorf("%s %s: unknown status %q", fw.name, req.ID, c.Status)
			}
			for _, t := range c.Tests {
				if !passed[t] {
					return nil, nil, fmt.Errorf("%s %s: test %s has no passing result", fw.name, req.ID, t)
				}
			}
			resolved := make([]string, len(c.Evidence))
			for i, ref := range c.Evidence {
				at, err := resolve(root, ref)
				if err != nil {
					return nil, nil, fmt.Errorf("%s %s: %w", fw.name, req.ID, err)
				}
				resolved[i] = at
				file, _, _ := strings.Cut(ref, "#")
				b, err := readFile(filepath.Join(root, file))
				if err != nil {
					return nil, nil, err
				}
				sum := sha256.Sum256(b)
				files[file] = hex.EncodeToString(sum[:])
			}
			c.Evidence = resolved
			r := row{Framework: fw.name, ID: req.ID, Family: req.Family, Objective: req.Text, control: c}
			if fw.name == nameR2 {
				r.CMMC = cmmcFamily[req.ID[:strings.LastIndex(req.ID, ".")]] + ".L2-" + req.ID
			}
			rows = append(rows, r)
		}
	}
	for _, e := range a.Exceptions {
		until, err := time.Parse(time.DateOnly, e.Expires)
		if err != nil || e.Control == "" || e.Reason == "" || e.Owner == "" {
			return nil, nil, fmt.Errorf("exception for %q needs a control, reason, owner and expiry date", e.Control)
		}
		if today.After(until) {
			return nil, nil, fmt.Errorf("exception for %s expired on %s", e.Control, e.Expires)
		}
	}
	return rows, files, nil
}

func counts(rows []row, framework string) map[string]int {
	n := map[string]int{}
	for _, r := range rows {
		if r.Framework == framework {
			n[r.Status]++
		}
	}
	return n
}

const generated = "Generated by `go run ./compliance/cmd/joltrin-compliance report` from `compliance/assessment.json`. Do not edit by hand.\n"

func cell(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

func summary(b *strings.Builder, a assessment, rows []row) {
	b.WriteString("| Framework | Items |")
	for _, s := range statusOrder {
		fmt.Fprintf(b, " %s |", statusNames[s])
	}
	b.WriteString("\n| --- | --- |" + strings.Repeat(" --- |", len(statusOrder)) + "\n")
	for _, fw := range a.frameworks() {
		n := counts(rows, fw.name)
		fmt.Fprintf(b, "| [%s](%s) | %d |", fw.name, fw.doc, len(fw.controls))
		for _, s := range statusOrder {
			fmt.Fprintf(b, " %d |", n[s])
		}
		b.WriteString("\n")
	}
}

func table(title, framework string, cmmc bool, assessed string, rows []row) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n%s\nAssessed %s. This is a readiness view of the software, not a certification or an assessment of any organization.\n\n", title, generated, assessed)
	b.WriteString("| ID | Requirement | Status | Severity | Owner | Evidence | Note |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		if r.Framework != framework {
			continue
		}
		id := r.ID
		if cmmc {
			id = r.CMMC
		}
		ev := strings.Join(append(append([]string{}, r.Evidence...), r.Tests...), "<br>")
		note := r.Note
		if r.Remediation != "" {
			note += " Next: " + r.Remediation
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", id, cell(r.Objective), statusNames[r.Status], r.Severity, r.Owner, ev, cell(note))
	}
	return []byte(b.String())
}

func render(root string, a assessment, rows []row) (map[string][]byte, error) {
	out := map[string][]byte{}
	feats, err := loadFeatures(root, a)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{"README.md", outDir + "/README.md"} {
		if out[path], err = spliceFeatures(filepath.Join(root, path), featureTable(feats)); err != nil {
			return nil, err
		}
	}
	j, err := json.MarshalIndent(rows, "", " ")
	if err != nil {
		return nil, err
	}
	out[outDir+"/control-matrix.json"] = append(j, '\n')

	var cb bytes.Buffer
	w := csv.NewWriter(&cb)
	w.Write([]string{"framework", "id", "cmmc_l2_id", "family", "requirement", "status", "severity", "owner", "evidence", "tests", "note", "remediation"})
	for _, r := range rows {
		w.Write([]string{r.Framework, r.ID, r.CMMC, r.Family, r.Objective, statusNames[r.Status], r.Severity, r.Owner,
			strings.Join(r.Evidence, "; "), strings.Join(r.Tests, "; "), r.Note, r.Remediation})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	out[outDir+"/control-matrix.csv"] = cb.Bytes()

	var idx strings.Builder
	fmt.Fprintf(&idx, "# Control matrix\n\n%s\nAssessed %s.\n\n", generated, a.Assessed)
	summary(&idx, a, rows)
	idx.WriteString("\nAlso: [CMMC Level 2 practice IDs](CMMC_LEVEL_2.md), [CMMC assessment workbook](CMMC_L2_ASSESSMENT.md), [JSON](control-matrix.json), [CSV](control-matrix.csv).\n")
	out[outDir+"/CONTROL_MATRIX.md"] = []byte(idx.String())
	for _, fw := range a.frameworks() {
		out[outDir+"/"+fw.doc] = table(fw.name, fw.name, false, a.Assessed, rows)
	}
	out[outDir+"/CMMC_LEVEL_2.md"] = table("CMMC Level 2", nameR2, true, a.Assessed, rows)
	if err := workbook(root, a, rows, out); err != nil {
		return nil, err
	}

	var poam strings.Builder
	fmt.Fprintf(&poam, "# Plan of action and milestones\n\n%s\nOpen gaps in NIST SP 800-171 r2, highest severity first. Target dates are set by whoever owns the system; none is committed here.\n\n| ID | Severity | Status | Owner | Gap | Next step |\n| --- | --- | --- | --- | --- | --- |\n", generated)
	for _, sev := range []string{"high", "medium", "low"} {
		for _, r := range rows {
			if r.Framework == nameR2 && r.Severity == sev && (r.Status == "partial" || r.Status == "missing") {
				next := r.Remediation
				if next == "" {
					next = "Not planned yet."
				}
				fmt.Fprintf(&poam, "| %s | %s | %s | %s | %s | %s |\n", r.ID, sev, statusNames[r.Status], r.Owner, cell(r.Note), cell(next))
			}
		}
	}
	out[outDir+"/POAM.md"] = []byte(poam.String())

	summaries := map[string]map[string]int{}
	var names []string
	for _, fw := range a.frameworks() {
		names = append(names, fw.name)
		summaries[fw.name] = counts(rows, fw.name)
	}
	page, err := json.Marshal(map[string]any{"assessed": a.Assessed, "status_names": statusNames,
		"status_order": statusOrder, "frameworks": names, "counts": summaries, "rows": rows, "features": feats})
	if err != nil {
		return nil, err
	}
	out[pageData] = append(page, '\n')
	return out, nil
}

var lineNumber = regexp.MustCompile(`(Dockerfile|\.[a-z]+):[0-9]+`)

func report(root string, check bool, out io.Writer) error {
	var a assessment
	if err := readJSON(filepath.Join(root, "compliance/assessment.json"), &a); err != nil {
		return err
	}
	var cited []string
	for _, fw := range a.frameworks() {
		for _, c := range fw.controls {
			cited = append(cited, c.Tests...)
		}
	}
	slices.Sort(cited)
	cited = slices.Compact(cited)
	passed, err := runTests(root, cited)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	rows, hashes, err := build(root, a, passed, now)
	if err != nil {
		return err
	}
	files, err := render(root, a, rows)
	if err != nil {
		return err
	}
	if check {
		var stale []string
		for path, want := range files {
			got, err := readFile(filepath.Join(root, path))
			// A line shift in a cited file is not drift; the next report refreshes it.
			if err != nil || !bytes.Equal(lineNumber.ReplaceAll(got, []byte("$1")), lineNumber.ReplaceAll(want, []byte("$1"))) {
				stale = append(stale, path)
			}
		}
		if len(stale) > 0 {
			slices.Sort(stale)
			return fmt.Errorf("stale: %s. Run: go run ./compliance/cmd/joltrin-compliance report", strings.Join(stale, ", "))
		}
	} else {
		for path, b := range files {
			p := filepath.Join(root, path)
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				return err
			}
			if err := os.WriteFile(p, b, 0o600); err != nil {
				return err
			}
		}
	}

	// The manifest records this run, so it is not committed.
	// #nosec G204 -- no shell; root is the fixed repository root.
	commit, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return errors.New("evidence manifest needs a git checkout")
	}
	manifest, err := json.MarshalIndent(map[string]any{"generated": now.Format(time.RFC3339),
		"commit": strings.TrimSpace(string(commit)), "tests_passed": cited, "files_sha256": hashes}, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, "compliance-out"), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "compliance-out/evidence-manifest.json"), manifest, 0o600); err != nil {
		return err
	}
	n2 := counts(rows, nameR2)
	fmt.Fprintf(out, "%d controls, %d cited tests passed. r2: %d verified, %d partial, %d missing.\nManifest: compliance-out/evidence-manifest.json\n",
		len(rows), len(cited), n2["verified"], n2["partial"], n2["missing"])
	return nil
}
