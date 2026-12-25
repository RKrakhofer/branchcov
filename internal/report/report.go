// Package report renders the result of a branch coverage analysis.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/rkrakhofer/branchcov/internal/analyzer"
)

// FileStat holds the branch coverage numbers of a single file.
type FileStat struct {
	File string `json:"file"`
	// Branches is the number of branch points in the file.
	Branches int `json:"branches"`
	// BranchesCovered is the number of branch points whose outcomes are
	// all covered.
	BranchesCovered int `json:"branches_covered"`
	// Outcomes is the number of measurable branch outcomes in the file.
	Outcomes int `json:"outcomes"`
	// OutcomesCovered is the number of covered branch outcomes.
	OutcomesCovered int `json:"outcomes_covered"`
}

// Uncovered describes a branch outcome that was never taken.
type Uncovered struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// Summary is the aggregated result of an analysis.
type Summary struct {
	// C0 is the statement (line) coverage in percent.
	C0 float64 `json:"c0"`
	// C1 is the branch coverage in percent.
	C1 float64 `json:"c1"`

	StatementsTotal   int `json:"statements_total"`
	StatementsCovered int `json:"statements_covered"`

	OutcomesTotal   int `json:"outcomes_total"`
	OutcomesCovered int `json:"outcomes_covered"`
	// OutcomesUnknown are outcomes the counters cannot decide. They are
	// excluded from the C1 denominator.
	OutcomesUnknown int `json:"outcomes_unknown"`

	Files     []FileStat  `json:"files"`
	Uncovered []Uncovered `json:"uncovered"`
	// UnresolvedFiles lists profile entries without a matching source file.
	UnresolvedFiles []string `json:"unresolved_files,omitempty"`
}

// Summarize aggregates an analysis result.
func Summarize(res *analyzer.Result) Summary {
	s := Summary{
		StatementsTotal:   res.StatementsTotal,
		StatementsCovered: res.StatementsCovered,
		UnresolvedFiles:   res.UnresolvedFiles,
	}

	perFile := map[string]*FileStat{}
	for _, b := range res.Branches {
		f, ok := perFile[b.File]
		if !ok {
			f = &FileStat{File: b.File}
			perFile[b.File] = f
		}
		f.Branches++

		allCovered := true
		known := 0
		for _, o := range b.Outcomes {
			if o.Unknown {
				s.OutcomesUnknown++
				continue
			}
			known++
			s.OutcomesTotal++
			f.Outcomes++
			if o.Covered {
				s.OutcomesCovered++
				f.OutcomesCovered++
			} else {
				allCovered = false
				s.Uncovered = append(s.Uncovered, Uncovered{
					File:  b.File,
					Line:  b.Line,
					Kind:  b.Kind,
					Label: o.Label,
				})
			}
		}
		if known > 0 && allCovered {
			f.BranchesCovered++
		}
	}

	for _, f := range perFile {
		s.Files = append(s.Files, *f)
	}
	sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].File < s.Files[j].File })
	sort.Slice(s.Uncovered, func(i, j int) bool {
		if s.Uncovered[i].File != s.Uncovered[j].File {
			return s.Uncovered[i].File < s.Uncovered[j].File
		}
		return s.Uncovered[i].Line < s.Uncovered[j].Line
	})

	s.C0 = percent(s.StatementsCovered, s.StatementsTotal)
	s.C1 = percent(s.OutcomesCovered, s.OutcomesTotal)
	return s
}

// percent returns part/total in percent, 0 when total is 0.
func percent(part, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(part) / float64(total)
}

// WriteText renders the summary as a human readable report.
func WriteText(w io.Writer, s Summary) error {
	if _, err := fmt.Fprintln(w, "========================================================="); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, " Coverage report  (C0 = statement/line, C1 = branch)"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "========================================================="); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, " C0  statement coverage : %6.2f%%  (%d/%d statements)\n",
		s.C0, s.StatementsCovered, s.StatementsTotal); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, " C1  branch coverage    : %6.2f%%  (%d/%d branch outcomes)\n",
		s.C1, s.OutcomesCovered, s.OutcomesTotal); err != nil {
		return err
	}
	if s.OutcomesUnknown > 0 {
		if _, err := fmt.Fprintf(w, "     (%d outcomes not decidable by the counters, excluded)\n",
			s.OutcomesUnknown); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, " C1 per file:"); err != nil {
		return err
	}
	for _, f := range s.Files {
		if _, err := fmt.Fprintf(w, "   %-40s %6.2f%%  (%d/%d branch points fully covered)\n",
			f.File, percent(f.BranchesCovered, f.Branches), f.BranchesCovered, f.Branches); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, " Uncovered branch outcomes:"); err != nil {
		return err
	}
	if len(s.Uncovered) == 0 {
		if _, err := fmt.Fprintln(w, "   (none)"); err != nil {
			return err
		}
	}
	for _, u := range s.Uncovered {
		if _, err := fmt.Fprintf(w, "   %s:%d  [%s] %s\n", u.File, u.Line, u.Kind, u.Label); err != nil {
			return err
		}
	}

	if len(s.UnresolvedFiles) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, " Files without source (not analysed):"); err != nil {
			return err
		}
		for _, f := range s.UnresolvedFiles {
			if _, err := fmt.Fprintf(w, "   %s\n", f); err != nil {
				return err
			}
		}
	}

	return nil
}

// WriteJSON renders the summary as JSON.
func WriteJSON(w io.Writer, s Summary) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}
