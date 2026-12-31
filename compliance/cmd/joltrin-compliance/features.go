package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// feature maps one thing Joltrin does to the requirements it can help with.
type feature struct {
	Name   string   `json:"feature"`
	Does   string   `json:"does"`
	SOC2   []string `json:"soc2"`
	R2     []string `json:"r2"`
	R53    []string `json:"r53"`
	Limit  string   `json:"limit"`
	CMMCID []string `json:"cmmc,omitempty"`
}

// Trust Services Criteria series CC1 to CC9. AICPA publishes the text; only the
// identifiers are used here, so this checks their shape and nothing more.
func validSOC2(id string) bool {
	return len(id) == 5 && strings.HasPrefix(id, "CC") && id[2] >= '1' && id[2] <= '9' && id[3] == '.' && id[4] >= '1' && id[4] <= '9'
}

func loadFeatures(root string, a assessment) ([]feature, error) {
	var feats []feature
	if err := readJSON(filepath.Join(root, "compliance/features.json"), &feats); err != nil {
		return nil, err
	}
	var cat struct {
		Source       string        `json:"source"`
		Note         string        `json:"note"`
		Requirements []requirement `json:"requirements"`
	}
	if err := readJSON(filepath.Join(root, "compliance/catalog/nist-800-53-r5-cited.json"), &cat); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, r := range cat.Requirements {
		known[r.ID] = true
	}
	for i, f := range feats {
		for _, id := range f.SOC2 {
			if !validSOC2(id) {
				return nil, fmt.Errorf("feature %q: %q is not a SOC 2 common criteria ID", f.Name, id)
			}
		}
		for _, id := range f.R53 {
			if !known[id] {
				return nil, fmt.Errorf("feature %q: unknown 800-53 control %q", f.Name, id)
			}
		}
		for _, id := range f.R2 {
			c, ok := a.R2[id]
			if !ok {
				return nil, fmt.Errorf("feature %q: unknown 800-171 r2 requirement %q", f.Name, id)
			}
			if c.Status != "partial" && c.Status != "implemented" {
				return nil, fmt.Errorf("feature %q claims %s, which the assessment marks %s", f.Name, id, c.Status)
			}
			feats[i].CMMCID = append(feats[i].CMMCID, cmmcFamily[id[:strings.LastIndex(id, ".")]]+".L2-"+id)
		}
	}
	return feats, nil
}

const (
	featureStart = "<!-- compliance-features:start -->"
	featureEnd   = "<!-- compliance-features:end -->"
)

func featureTable(feats []feature) string {
	list := func(ids []string) string {
		if len(ids) == 0 {
			return "none directly"
		}
		return strings.Join(ids, ", ")
	}
	var b strings.Builder
	b.WriteString("| Feature | What it does | SOC 2 | CMMC L2 (800-171 r2) | NIST 800-53 r5 | Limit |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, f := range feats {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", f.Name, f.Does, list(f.SOC2), list(f.CMMCID), list(f.R53), f.Limit)
	}
	return b.String()
}

// spliceFeatures returns the file with the table between its two markers replaced.
func spliceFeatures(path, table string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	before, rest, ok := strings.Cut(string(b), featureStart)
	_, after, ok2 := strings.Cut(rest, featureEnd)
	if !ok || !ok2 {
		return nil, fmt.Errorf("%s: feature table markers are missing", path)
	}
	return []byte(before + featureStart + "\n" + table + featureEnd + after), nil
}
