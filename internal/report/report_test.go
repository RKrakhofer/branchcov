package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/rkrakhofer/branchcov/internal/analyzer"
)

// testResult builds an analysis result with three branch points in two
// files: one fully covered, one with an uncovered outcome and one with an
// outcome the counters cannot decide.
func testResult() *analyzer.Result {
	return &analyzer.Result{
		StatementsTotal:   10,
		StatementsCovered: 7,
		Branches: []analyzer.Branch{
			{
				File: "a.go", Line: 10, Kind: analyzer.KindIf,
				Outcomes: []analyzer.Outcome{
					{Label: "condition true", Covered: true},
					{Label: "condition false", Covered: true},
				},
			},
			{
				File: "b.go", Line: 20, Kind: analyzer.KindSwitch,
				Outcomes: []analyzer.Outcome{
					{Label: `case "a"`, Covered: true},
					{Label: `case "b"`, Covered: false},
				},
			},
			{
				File: "b.go", Line: 30, Kind: analyzer.KindFor,
				Outcomes: []analyzer.Outcome{
					{Label: "body executed", Covered: true},
					{Label: "zero iterations", Covered: false, Unknown: true},
				},
			},
		},
		UnresolvedFiles: []string{"example.com/x/missing.go"},
	}
}

func TestSummarize(t *testing.T) {
	s := Summarize(testResult())

	if got, want := s.StatementsTotal, 10; got != want {
		t.Errorf("StatementsTotal = %d, want %d", got, want)
	}
	if got, want := s.StatementsCovered, 7; got != want {
		t.Errorf("StatementsCovered = %d, want %d", got, want)
	}

	// The unknown outcome is excluded from the denominator.
	if got, want := s.OutcomesTotal, 5; got != want {
		t.Errorf("OutcomesTotal = %d, want %d", got, want)
	}
	if got, want := s.OutcomesCovered, 4; got != want {
		t.Errorf("OutcomesCovered = %d, want %d", got, want)
	}
	if got, want := s.OutcomesUnknown, 1; got != want {
		t.Errorf("OutcomesUnknown = %d, want %d", got, want)
	}

	if got, want := s.C0, 70.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("C0 = %v, want %v", got, want)
	}
	if got, want := s.C1, 80.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("C1 = %v, want %v", got, want)
	}
}

func TestSummarizeFileStats(t *testing.T) {
	s := Summarize(testResult())

	if len(s.Files) != 2 {
		t.Fatalf("len(Files) = %d, want 2", len(s.Files))
	}
	if s.Files[0].File != "a.go" || s.Files[1].File != "b.go" {
		t.Fatalf("Files = %+v, want them sorted by name", s.Files)
	}

	a := s.Files[0]
	if a.Branches != 1 || a.BranchesCovered != 1 || a.Outcomes != 2 || a.OutcomesCovered != 2 {
		t.Errorf("a.go stats = %+v", a)
	}

	b := s.Files[1]
	// The loop branch point counts as covered: its only decidable outcome
	// was taken, the second one is not decidable at all.
	if b.Branches != 2 || b.BranchesCovered != 1 || b.Outcomes != 3 || b.OutcomesCovered != 2 {
		t.Errorf("b.go stats = %+v", b)
	}
}

func TestSummarizeUncovered(t *testing.T) {
	s := Summarize(testResult())

	if len(s.Uncovered) != 1 {
		t.Fatalf("len(Uncovered) = %d, want 1: %+v", len(s.Uncovered), s.Uncovered)
	}
	u := s.Uncovered[0]
	if u.File != "b.go" || u.Line != 20 || u.Kind != analyzer.KindSwitch || u.Label != `case "b"` {
		t.Errorf("Uncovered[0] = %+v", u)
	}
}

func TestSummarizeEmpty(t *testing.T) {
	s := Summarize(&analyzer.Result{})

	if s.C0 != 0 || s.C1 != 0 {
		t.Errorf("C0 = %v, C1 = %v, want 0", s.C0, s.C1)
	}
	if len(s.Files) != 0 || len(s.Uncovered) != 0 {
		t.Errorf("Files = %+v, Uncovered = %+v, want empty", s.Files, s.Uncovered)
	}
}

func TestWriteText(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteText(&buf, Summarize(testResult())); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"statement coverage :  70.00%  (7/10 statements)",
		"branch coverage    :  80.00%  (4/5 branch outcomes)",
		"1 outcomes not decidable by the counters, excluded",
		"a.go",
		"b.go",
		`b.go:20  [switch] case "b"`,
		"example.com/x/missing.go",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report does not contain %q\n---\n%s", want, out)
		}
	}
}

func TestWriteTextWithoutUncovered(t *testing.T) {
	res := testResult()
	res.Branches = res.Branches[:1]
	res.UnresolvedFiles = nil

	var buf bytes.Buffer
	if err := WriteText(&buf, Summarize(res)); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()

	if !strings.Contains(out, "(none)") {
		t.Errorf("report does not mention that nothing is uncovered\n---\n%s", out)
	}
	if strings.Contains(out, "Files without source") {
		t.Errorf("report mentions unresolved files although there are none\n---\n%s", out)
	}
}

// errBoom is returned by the failing writer below.
var errBoom = errors.New("boom")

// failWriter fails with errBoom after the given number of successful writes.
type failWriter struct {
	remaining int
	failed    bool
}

func (w *failWriter) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		w.failed = true
		return 0, errBoom
	}
	w.remaining--
	return len(p), nil
}

func TestSummarizeSortsUncovered(t *testing.T) {
	res := &analyzer.Result{
		Branches: []analyzer.Branch{
			{File: "b.go", Line: 30, Kind: analyzer.KindIf, Outcomes: []analyzer.Outcome{
				{Label: "condition false", Covered: false},
			}},
			{File: "a.go", Line: 20, Kind: analyzer.KindIf, Outcomes: []analyzer.Outcome{
				{Label: "condition false", Covered: false},
			}},
			{File: "a.go", Line: 10, Kind: analyzer.KindIf, Outcomes: []analyzer.Outcome{
				{Label: "condition false", Covered: false},
			}},
		},
	}

	s := Summarize(res)
	if len(s.Uncovered) != 3 {
		t.Fatalf("len(Uncovered) = %d, want 3", len(s.Uncovered))
	}
	want := []Uncovered{
		{File: "a.go", Line: 10, Kind: analyzer.KindIf, Label: "condition false"},
		{File: "a.go", Line: 20, Kind: analyzer.KindIf, Label: "condition false"},
		{File: "b.go", Line: 30, Kind: analyzer.KindIf, Label: "condition false"},
	}
	for i := range want {
		if s.Uncovered[i] != want[i] {
			t.Errorf("Uncovered[%d] = %+v, want %+v", i, s.Uncovered[i], want[i])
		}
	}
}

func TestWriteTextPropagatesWriteErrors(t *testing.T) {
	s := Summarize(testResult())

	// Every write of the report can fail, each of them has to be
	// propagated to the caller.
	for k := 0; k < 100; k++ {
		w := &failWriter{remaining: k}
		err := WriteText(w, s)
		if !w.failed {
			if err != nil {
				t.Fatalf("k=%d: WriteText returned %v although the writer did not fail", k, err)
			}
			break
		}
		if !errors.Is(err, errBoom) {
			t.Fatalf("k=%d: WriteText error = %v, want %v", k, err, errBoom)
		}
	}

	// The same for a report without uncovered outcomes.
	empty := Summarize(&analyzer.Result{})
	for k := 0; k < 100; k++ {
		w := &failWriter{remaining: k}
		err := WriteText(w, empty)
		if !w.failed {
			if err != nil {
				t.Fatalf("k=%d: WriteText returned %v although the writer did not fail", k, err)
			}
			break
		}
		if !errors.Is(err, errBoom) {
			t.Fatalf("k=%d: WriteText error = %v, want %v", k, err, errBoom)
		}
	}
}

func TestWriteJSONPropagatesWriteErrors(t *testing.T) {
	w := &failWriter{remaining: 0}
	err := WriteJSON(w, Summarize(testResult()))
	if !errors.Is(err, errBoom) {
		t.Errorf("WriteJSON error = %v, want %v", err, errBoom)
	}
}

func TestWriteJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, Summarize(testResult())); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	var decoded struct {
		C0              float64 `json:"c0"`
		C1              float64 `json:"c1"`
		StatementsTotal int     `json:"statements_total"`
		OutcomesTotal   int     `json:"outcomes_total"`
		OutcomesUnknown int     `json:"outcomes_unknown"`
		Files           []struct {
			File           string `json:"file"`
			Branches       int    `json:"branches"`
			Outcomes       int    `json:"outcomes"`
			OutcomesCoverd int    `json:"outcomes_covered"`
		} `json:"files"`
		Uncovered []struct {
			File  string `json:"file"`
			Line  int    `json:"line"`
			Kind  string `json:"kind"`
			Label string `json:"label"`
		} `json:"uncovered"`
		UnresolvedFiles []string `json:"unresolved_files"`
	}
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, buf.String())
	}

	if math.Abs(decoded.C0-70) > 1e-9 || math.Abs(decoded.C1-80) > 1e-9 {
		t.Errorf("c0 = %v, c1 = %v, want 70 and 80", decoded.C0, decoded.C1)
	}
	if decoded.StatementsTotal != 10 || decoded.OutcomesTotal != 5 || decoded.OutcomesUnknown != 1 {
		t.Errorf("unexpected counters: %+v", decoded)
	}
	if len(decoded.Files) != 2 || decoded.Files[0].File != "a.go" {
		t.Errorf("files = %+v", decoded.Files)
	}
	if decoded.Files[1].Branches != 2 || decoded.Files[1].Outcomes != 3 || decoded.Files[1].OutcomesCoverd != 2 {
		t.Errorf("b.go stats = %+v", decoded.Files[1])
	}
	if len(decoded.Uncovered) != 1 || decoded.Uncovered[0].Label != `case "b"` {
		t.Errorf("uncovered = %+v", decoded.Uncovered)
	}
	if len(decoded.UnresolvedFiles) != 1 {
		t.Errorf("unresolved_files = %+v", decoded.UnresolvedFiles)
	}
}
