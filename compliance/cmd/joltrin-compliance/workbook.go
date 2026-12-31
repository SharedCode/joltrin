package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"path/filepath"
	"strings"
)

type objective struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type procedure struct {
	Objectives []objective `json:"objectives"`
	Examine    string      `json:"examine"`
	Interview  string      `json:"interview"`
	Test       string      `json:"test"`
}

// workbook writes the CMMC Level 2 self-assessment: one line per NIST SP
// 800-171A objective, with what the repository shows and blank columns for the
// organization's evidence and finding. A repository cannot make an objective
// MET for a real system, so the most it records is NOT MET for a known gap.
func workbook(root string, a assessment, rows []row, out map[string][]byte) error {
	var cat struct {
		Source       string               `json:"source"`
		Requirements map[string]procedure `json:"requirements"`
	}
	if err := readJSON(filepath.Join(root, "compliance/catalog/nist-800-171a.json"), &cat); err != nil {
		return err
	}
	type family struct {
		name                                             string
		requirements, objectives, partial, missing, none int
	}
	var families []*family
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write([]string{"cmmc_id", "objective_id", "objective", "examine", "interview", "test", "repository_status", "repository_evidence", "repository_note", "repository_finding", "your_evidence", "your_finding_met_not_met_na", "assessor", "date"})
	total := 0
	for _, r := range rows {
		if r.Framework != nameR2 {
			continue
		}
		p, ok := cat.Requirements[r.ID]
		if !ok || len(p.Objectives) == 0 {
			return fmt.Errorf("800-171A has no objectives for %s", r.ID)
		}
		if len(families) == 0 || families[len(families)-1].name != r.Family {
			families = append(families, &family{name: r.Family})
		}
		f := families[len(families)-1]
		f.requirements++
		f.objectives += len(p.Objectives)
		finding := "NOT DETERMINED"
		switch r.Status {
		case "missing":
			finding = "NOT MET"
			f.missing++
		case "partial", "unverified", "verified":
			f.partial++
		default:
			f.none++
		}
		for _, o := range p.Objectives {
			total++
			w.Write([]string{r.CMMC, o.ID, o.Text, p.Examine, p.Interview, p.Test, statusNames[r.Status], strings.Join(r.Evidence, "; "), r.Note, finding, "", "", "", ""})
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	out[outDir+"/cmmc-l2-workbook.csv"] = b.Bytes()

	var m strings.Builder
	fmt.Fprintf(&m, "# CMMC Level 2 assessment workbook\n\n%s\nAssessed %s. A self-assessment of the software against NIST SP 800-171A. It is not a C3PAO assessment, and Joltrin holds no CMMC status.\n\n", generated, a.Assessed)
	m.WriteString("## Result\n\n| Question | Answer |\n| --- | --- |\n")
	fmt.Fprintf(&m, "| Requirements | %d |\n| Assessment objectives | %d |\n", len(cat.Requirements), total)
	missing := 0
	for _, f := range families {
		missing += f.missing
	}
	fmt.Fprintf(&m, "| Requirements MET | 0. MET needs a real system and its records |\n| Requirements NOT MET because the software lacks something | %d |\n| Requirements not determined | %d |\n\n", missing, len(cat.Requirements)-missing)
	m.WriteString("## By family\n\n| Family | Requirements | Objectives | Software helps | Software gap | Yours alone or not claimed |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, f := range families {
		fmt.Fprintf(&m, "| %s | %d | %d | %d | %d | %d |\n", f.name, f.requirements, f.objectives, f.partial, f.missing, f.none)
	}
	m.WriteString("\n## How to use it\n\n| Step | What to do |\n| --- | --- |\n| 1 | Define the system and where CUI flows ([SCOPE.md](SCOPE.md)) |\n| 2 | Open [cmmc-l2-workbook.csv](cmmc-l2-workbook.csv) in a spreadsheet |\n| 3 | For each objective, examine, interview and test what the columns list, and record your evidence |\n| 4 | Mark a requirement MET only when every one of its objectives is met |\n| 5 | Put what is not met in a plan of action ([POAM.md](POAM.md) starts it) |\n| 6 | Have a C3PAO assess it when a contract requires certification |\n")
	out[outDir+"/CMMC_L2_ASSESSMENT.md"] = []byte(m.String())
	return nil
}
