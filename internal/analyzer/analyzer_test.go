package analyzer

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rkrakhofer/branchcov/internal/profile"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// withoutEnv returns env with all entries of the given key removed.
func withoutEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// buildFixture compiles the testdata/<name> module with coverage and returns
// the module root and the path of the generated profile.
func buildFixture(t *testing.T, name string) (root, profilePath string) {
	t.Helper()

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not available:", err)
	}

	root, err = filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("fixture module missing: %v", err)
	}

	profilePath = filepath.Join(t.TempDir(), "cover.out")
	cmd := exec.Command(goBin, "test", "-covermode=atomic", "-coverprofile="+profilePath, "./...")
	cmd.Dir = root
	cmd.Env = withoutEnv(withoutEnv(os.Environ(), "GOCOVERDIR"), "GOFLAGS")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test in fixture failed: %v\n%s", err, out)
	}
	return root, profilePath
}

// outcome is one expected branch outcome of the fixture.
type outcome struct {
	line    int
	kind    string
	label   string
	covered bool
	unknown bool
}

// fixtureOutcomes are the branch outcomes of testdata/sample that the
// analyzer must report.
//
// The fixture test file deliberately leaves several paths untaken: the
// "condition false" of Classify, the else branch of the else-if chain, the
// second case clause of the switches, the send case of the select and the
// "no clause matched" outcomes.
var fixtureOutcomes = []outcome{
	// Classify: only the negative case is tested.
	{13, KindIf, "condition true", true, false},
	{13, KindIf, "condition false", false, false},

	// Grading: "invalid" and "failed" are tested, "passed" is not.
	{21, KindIf, "condition true", true, false},
	{21, KindIf, "condition false", true, false},
	{23, KindIf, "condition true", true, false},
	{23, KindIf, "condition false", false, false},

	// Sum: entered once, three iterations.
	{33, KindRange, "body executed", true, false},
	{33, KindRange, "zero iterations", false, false},

	// Count: entered once, three iterations.
	{42, KindFor, "body executed", true, false},
	{42, KindFor, "zero iterations", false, false},

	// Kind: only case "a" is tested, no default clause exists.
	{50, KindSwitch, `case "a"`, true, false},
	{50, KindSwitch, `case "b"`, false, false},
	{50, KindSwitch, "no clause matched", false, false},

	// KindWithDefault: only the default clause is tested.
	{61, KindSwitch, `case "a"`, false, false},
	{61, KindSwitch, "default", true, false},

	// Describe: only the int case is tested, no default clause exists.
	{71, KindTypeSwitc, "case int", true, false},
	{71, KindTypeSwitc, "case string", false, false},
	{71, KindTypeSwitc, "no clause matched", false, false},

	// Render: only the receive case is tested.
	{82, KindSelect, "recv", true, false},
	{82, KindSelect, "send out", false, false},
	{82, KindSelect, "no clause ready", false, false},
}

// ---------------------------------------------------------------------------
// end to end test against a real coverage profile
// ---------------------------------------------------------------------------

func TestAnalyzeFixture(t *testing.T) {
	root, profilePath := buildFixture(t, "sample")

	p, err := profile.Load(profilePath)
	if err != nil {
		t.Fatalf("profile.Load: %v", err)
	}

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if len(res.UnresolvedFiles) != 0 {
		t.Errorf("UnresolvedFiles = %v, want none", res.UnresolvedFiles)
	}

	var got []outcome
	for _, b := range res.Branches {
		if b.File != "sample.go" {
			t.Errorf("branch file = %q, want %q", b.File, "sample.go")
		}
		for _, o := range b.Outcomes {
			got = append(got, outcome{b.Line, b.Kind, o.Label, o.Covered, o.Unknown})
		}
	}

	sort.Slice(got, func(i, j int) bool {
		if got[i].line != got[j].line {
			return got[i].line < got[j].line
		}
		return got[i].label < got[j].label
	})
	want := append([]outcome(nil), fixtureOutcomes...)
	sort.Slice(want, func(i, j int) bool {
		if want[i].line != want[j].line {
			return want[i].line < want[j].line
		}
		return want[i].label < want[j].label
	})

	if len(got) != len(want) {
		t.Fatalf("got %d outcomes, want %d\ngot:  %+v\nwant: %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("outcome %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAnalyzeFixtureStatementCounts(t *testing.T) {
	root, profilePath := buildFixture(t, "sample")

	p, err := profile.Load(profilePath)
	if err != nil {
		t.Fatalf("profile.Load: %v", err)
	}
	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if res.StatementsTotal == 0 {
		t.Fatal("StatementsTotal = 0, want > 0")
	}
	if res.StatementsCovered > res.StatementsTotal {
		t.Errorf("StatementsCovered = %d, want <= %d", res.StatementsCovered, res.StatementsTotal)
	}

	// Every statement of the fixture is either covered or not, and the
	// profile contains the statements of sample.go only.
	var profileStmts, profileCovered int
	for _, blocks := range p.Files {
		for _, b := range blocks {
			profileStmts += b.Stmts
			if b.Count > 0 {
				profileCovered += b.Stmts
			}
		}
	}
	if res.StatementsTotal != profileStmts {
		t.Errorf("StatementsTotal = %d, want %d", res.StatementsTotal, profileStmts)
	}
	if res.StatementsCovered != profileCovered {
		t.Errorf("StatementsCovered = %d, want %d", res.StatementsCovered, profileCovered)
	}
}

func TestAnalyzeEdgeFixture(t *testing.T) {
	root, profilePath := buildFixture(t, "edge")

	p, err := profile.Load(profilePath)
	if err != nil {
		t.Fatalf("profile.Load: %v", err)
	}
	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	got := map[string][]outcome{}
	for _, b := range res.Branches {
		for _, o := range b.Outcomes {
			got[b.File] = append(got[b.File], outcome{b.Line, b.Kind, o.Label, o.Covered, o.Unknown})
		}
	}

	// EmptyBody (empty if body), EmptySwitch (switch without clauses) and
	// EmptyRange (range loop with an empty body) are not branch points at
	// all and are therefore missing here.
	want := map[string][]outcome{
		"edge.go": {
			// EmptyElse: only the true path was taken.
			{16, KindIf, "condition true", true, false},
			{16, KindIf, "condition false", false, false},

			// TaglessSwitch: a switch without a tag, the default was
			// not taken.
			{25, KindSwitch, "case n > 0", true, false},
			{25, KindSwitch, "default", false, false},

			// EmptyCase: Go emits a zero-statement counter block for
			// the empty "case 1", so its execution is measurable.
			{42, KindSwitch, "case 1", true, false},
			{42, KindSwitch, "default", true, false},

			// AssignTypeSwitch: only the int case was taken.
			{52, KindTypeSwitc, "case int", true, false},
			{52, KindTypeSwitc, "case string", false, false},
			{52, KindTypeSwitc, "default", false, false},

			// ExprTypeSwitch: no default clause, so the outcome "no
			// clause matched" exists and was not taken.
			{64, KindTypeSwitc, "case int", true, false},
			{64, KindTypeSwitc, "no clause matched", false, false},

			// SelectDefault: the default clause was taken.
			{73, KindSelect, "recv", false, false},
			{73, KindSelect, "default", true, false},

			// SelectSend: the function was never called.
			{83, KindSelect, "send c", false, false},
			{83, KindSelect, "default", false, false},

			// SelectExpr: a receive without an assignment, the
			// function was never called.
			{97, KindSelect, "recv", false, false},
			{97, KindSelect, "default", false, false},

			// IndexCase: a switch with an index expression as case
			// value, the function was never called.
			{107, KindSwitch, "case 1", false, false},
			{107, KindSwitch, "no clause matched", false, false},
		},
		"extra.go": {
			// Second: only the true path was taken.
			{5, KindIf, "condition true", true, false},
			{5, KindIf, "condition false", false, false},

			// Total: entered once, two iterations.
			{14, KindRange, "body executed", true, false},
			{14, KindRange, "zero iterations", false, false},
		},
	}

	for file := range want {
		sortOutcomes(got[file])
		sortOutcomes(want[file])
		if len(got[file]) != len(want[file]) {
			t.Fatalf("%s: got %d outcomes, want %d\ngot:  %+v\nwant: %+v",
				file, len(got[file]), len(want[file]), got[file], want[file])
		}
		for i := range want[file] {
			if got[file][i] != want[file][i] {
				t.Errorf("%s: outcome %d = %+v, want %+v", file, i, got[file][i], want[file][i])
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("analysed %d files, want %d: %+v", len(got), len(want), got)
	}
}

// sortOutcomes sorts outcomes by line and label.
func sortOutcomes(o []outcome) {
	sort.Slice(o, func(i, j int) bool {
		if o[i].line != o[j].line {
			return o[i].line < o[j].line
		}
		return o[i].label < o[j].label
	})
}

// emptyCaseSource contains a switch with an empty case body and a measurable
// case body, and no default clause.
const emptyCaseSource = `package x

func F(n int) int {
	switch n {
	case 1:
	case 2:
		return 2
	}
	return 0
}
`

// buildEmptyCaseFixture compiles the empty-case fixture with the given test
// source, generates a coverage profile and analyses it.
func buildEmptyCaseFixture(t *testing.T, testSrc string) *Result {
	t.Helper()
	return buildSourceFixture(t, emptyCaseSource, testSrc)
}

// buildSourceFixture compiles src together with testSrc, generates a coverage
// profile and analyses it.
func buildSourceFixture(t *testing.T, src, testSrc string) *Result {
	t.Helper()

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not available:", err)
	}

	root := writeModule(t, "example.com/x", "x.go", src)
	if err := os.WriteFile(filepath.Join(root, "x_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	profilePath := filepath.Join(t.TempDir(), "cover.out")
	cmd := exec.Command(goBin, "test", "-covermode=atomic", "-coverprofile="+profilePath, "./...")
	cmd.Dir = root
	cmd.Env = withoutEnv(withoutEnv(os.Environ(), "GOCOVERDIR"), "GOFLAGS")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test failed: %v\n%s", err, out)
	}

	p, err := profile.Load(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return res
}

// outcomeOf returns the outcome with the given label of the branch at line.
func outcomeOf(t *testing.T, res *Result, line int, label string) Outcome {
	t.Helper()

	b, ok := branchAt(res, line)
	if !ok {
		t.Fatalf("no branch at line %d, got %+v", line, res.Branches)
	}
	for _, o := range b.Outcomes {
		if o.Label == label {
			return o
		}
	}
	t.Fatalf("no outcome %q in %+v", label, b.Outcomes)
	return Outcome{}
}

func TestAnalyzeEmptyCaseNoDefaultIsDecidable(t *testing.T) {
	// Go emits a zero-statement counter block for the empty case 1, so its
	// execution is measurable: the single entry matched case 1, therefore
	// "no clause matched" definitely did not happen.
	res := buildEmptyCaseFixture(t, `package x

import "testing"

func TestF(t *testing.T) {
	if F(1) != 0 {
		t.Fatal("F(1)")
	}
}
`)

	clause := outcomeOf(t, res, 4, "case 1")
	if !clause.Covered || clause.Unknown {
		t.Errorf("case 1 = %+v, want covered and decidable", clause)
	}
	o := outcomeOf(t, res, 4, "no clause matched")
	if o.Unknown {
		t.Errorf(`outcome = %+v, want a decidable outcome`, o)
	}
	if o.Covered {
		t.Errorf(`outcome = %+v, want it not to be covered`, o)
	}
}

func TestAnalyzeEmptyCaseNoMatchIsCovered(t *testing.T) {
	// An entry that matches nothing is distinct from an entry matching the
	// empty case 1: both contribute to the tag counter, only the latter
	// increments the zero-statement block of case 1.
	res := buildEmptyCaseFixture(t, `package x

import "testing"

func TestF(t *testing.T) {
	if F(1) != 0 || F(9) != 0 {
		t.Fatal("F")
	}
}
`)

	clause := outcomeOf(t, res, 4, "case 1")
	if !clause.Covered || clause.Unknown {
		t.Errorf("case 1 = %+v, want covered and decidable", clause)
	}
	o := outcomeOf(t, res, 4, "no clause matched")
	if o.Unknown || !o.Covered {
		t.Errorf("no clause matched = %+v, want covered and decidable", o)
	}
}

func TestAnalyzeEmptySelectDefaultIsMeasured(t *testing.T) {
	// Empty select clauses also get zero-statement counter blocks; the
	// taken default must be reported as covered, not as uncovered.
	const src = `package x

func F(ch chan int) {
	select {
	case <-ch:
	default:
	}
}
`
	res := buildSourceFixture(t, src, `package x

import "testing"

func TestF(t *testing.T) {
	F(make(chan int))
}
`)
	o := outcomeOf(t, res, 4, "default")
	if !o.Covered || o.Unknown {
		t.Errorf("default = %+v, want covered and decidable", o)
	}
}

func TestAnalyzeFallthroughHidesNoClauseMatched(t *testing.T) {
	// A fallthrough makes one switch entry increment two clause counters,
	// so the sum of clause counters can reach the tag counter even though
	// another entry matched no clause at all. The outcome is undecidable.
	const src = `package x

func F(n int) int {
	r := 0
	switch n {
	case 1:
		r++
		fallthrough
	case 2:
		r++
	}
	return r
}
`
	res := buildSourceFixture(t, src, `package x

import "testing"

func TestF(t *testing.T) {
	F(1)
	F(9)
}
`)
	o := outcomeOf(t, res, 5, "no clause matched")
	if !o.Unknown || o.Covered {
		t.Errorf("no clause matched = %+v, want Unknown (fallthrough inflates the clause sum)", o)
	}
}

func TestAnalyzeConditionlessForHasNoZeroIterationOutcome(t *testing.T) {
	// A "for {}" loop has no condition: every entry executes the body at
	// least once, so "zero iterations" is not a possible outcome.
	const src = `package x

func F(n int) int {
	i := 0
	for {
		i++
		if i >= n {
			break
		}
	}
	return i
}
`
	res := buildSourceFixture(t, src, `package x

import "testing"

func TestF(t *testing.T) {
	if F(3) != 3 {
		t.Fatal("F(3)")
	}
}
`)
	b, ok := branchAt(res, 5)
	if !ok {
		t.Fatalf("no branch at line 5, got %+v", res.Branches)
	}
	if len(b.Outcomes) != 1 || b.Outcomes[0].Label != "body executed" || !b.Outcomes[0].Covered {
		t.Errorf("outcomes = %+v, want only covered 'body executed'", b.Outcomes)
	}
}

func TestAnalyzeEmptyCaseNoDefaultDecidable(t *testing.T) {
	// The only entry matches the measurable case 2: the clause sum equals
	// the number of entries, so "no clause matched" is definitely not
	// covered even though an empty case exists.
	res := buildEmptyCaseFixture(t, `package x

import "testing"

func TestF(t *testing.T) {
	if F(2) != 2 {
		t.Fatal("F(2)")
	}
}
`)

	o := outcomeOf(t, res, 4, "no clause matched")
	if o.Unknown {
		t.Errorf(`outcome = %+v, want a decidable outcome: the entry matched case 2, `+
			`so no entry could have matched nothing`, o)
	}
	if o.Covered {
		t.Errorf(`outcome = %+v, want it not to be covered`, o)
	}
}

func TestAnalyzeSkipsBranchesWithoutCoverageData(t *testing.T) {
	// The profile contains a single block that is far away from every
	// position of the source. No branch point can be located, so all of
	// them have to be skipped instead of producing wrong numbers.
	const src = `package x

func f(n int, v any, c chan int) int {
	if n > 0 {
		return 1
	}
	for i := 0; i < n; i++ {
		n--
	}
	switch n {
	case 1:
		return 2
	}
	switch v.(type) {
	case int:
		return 3
	}
	select {
	case <-c:
		return 4
	default:
		return 5
	}
}
`
	root := writeModule(t, "example.com/x", "x.go", src)

	p := &profile.Profile{
		Mode: "atomic",
		Files: map[string][]profile.Block{
			"example.com/x/x.go": {{
				Start: profile.Position{Line: 100, Col: 1},
				End:   profile.Position{Line: 101, Col: 1},
				Stmts: 1,
				Count: 0,
			}},
		},
	}

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if len(res.Branches) != 0 {
		t.Errorf("Branches = %+v, want none", res.Branches)
	}
	if res.StatementsTotal != 1 || res.StatementsCovered != 0 {
		t.Errorf("statements = %d/%d, want 0/1", res.StatementsCovered, res.StatementsTotal)
	}
}

func TestAnalyzeFailsOnBrokenSource(t *testing.T) {
	root := writeModule(t, "example.com/x", "x.go", "package x\n\nfunc f( {\n")

	p := &profile.Profile{
		Mode: "atomic",
		Files: map[string][]profile.Block{
			"example.com/x/x.go": {{
				Start: profile.Position{Line: 1, Col: 1},
				End:   profile.Position{Line: 2, Col: 1},
				Stmts: 1,
				Count: 0,
			}},
		},
	}

	_, err := Analyze(root, p)
	if err == nil {
		t.Fatal("Analyze succeeded, want a parse error")
	}
	if !strings.Contains(err.Error(), "parse") {
		t.Errorf("error = %q, want it to mention the parse error", err.Error())
	}
}

func TestAnalyzeReportsUnresolvedFiles(t *testing.T) {
	root, profilePath := buildFixture(t, "sample")

	p, err := profile.Load(profilePath)
	if err != nil {
		t.Fatalf("profile.Load: %v", err)
	}
	p.Files["example.com/does/not/exist.go"] = []profile.Block{{
		Start: profile.Position{Line: 1, Col: 1},
		End:   profile.Position{Line: 2, Col: 1},
		Stmts: 1,
		Count: 1,
	}}

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if len(res.UnresolvedFiles) != 1 {
		t.Fatalf("UnresolvedFiles = %v, want exactly one entry", res.UnresolvedFiles)
	}
	if res.UnresolvedFiles[0] != "example.com/does/not/exist.go" {
		t.Errorf("UnresolvedFiles[0] = %q", res.UnresolvedFiles[0])
	}
}

func TestAnalyzeFailsOnMissingRoot(t *testing.T) {
	_, err := Analyze(filepath.Join(t.TempDir(), "nope"), &profile.Profile{Files: map[string][]profile.Block{}})
	if err == nil {
		t.Fatal("Analyze succeeded, want error")
	}
}

// ---------------------------------------------------------------------------
// analysis with incomplete profiles
// ---------------------------------------------------------------------------

// degradedSource contains an if/else, an if/else-if chain and a range loop.
const degradedSource = `package x

func F(n int) int {
	if n > 0 {
		return 1
	} else {
		return 2
	}
}

func E(n int) int {
	if n > 0 {
		return 1
	} else if n < -5 {
		return 2
	}
	return 3
}

func G(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}
`

const degradedTest = `package x

import "testing"

func TestX(t *testing.T) {
	if F(1) != 1 {
		t.Fatal("F(1)")
	}
	if F(-1) != 2 {
		t.Fatal("F(-1)")
	}
	if E(1) != 1 {
		t.Fatal("E(1)")
	}
	if E(-9) != 2 {
		t.Fatal("E(-9)")
	}
	if G([]int{1, 2}) != 3 {
		t.Fatal("G")
	}
}
`

// buildDegradedFixture compiles the degraded fixture and returns the root and
// the parsed profile.
func buildDegradedFixture(t *testing.T) (root string, p *profile.Profile) {
	t.Helper()

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not available:", err)
	}

	root = writeModule(t, "example.com/x", "x.go", degradedSource)
	if err := os.WriteFile(filepath.Join(root, "x_test.go"), []byte(degradedTest), 0o644); err != nil {
		t.Fatal(err)
	}

	profilePath := filepath.Join(t.TempDir(), "cover.out")
	cmd := exec.Command(goBin, "test", "-covermode=atomic", "-coverprofile="+profilePath, "./...")
	cmd.Dir = root
	cmd.Env = withoutEnv(withoutEnv(os.Environ(), "GOCOVERDIR"), "GOFLAGS")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test failed: %v\n%s", err, out)
	}

	p, err = profile.Load(profilePath)
	if err != nil {
		t.Fatal(err)
	}
	return root, p
}

// dropBlockContaining removes the coverage block that contains pos.
func dropBlockContaining(t *testing.T, p *profile.Profile, name string, pos profile.Position) {
	t.Helper()

	blocks := p.Files[name]
	for i, b := range blocks {
		if !pos.Before(b.Start) && pos.Before(b.End) {
			p.Files[name] = append(blocks[:i:i], blocks[i+1:]...)
			return
		}
	}
	t.Fatalf("no block contains %+v", pos)
}

// positionsOf returns the positions of the interesting constructs of the
// named function of src.
func positionsOf(t *testing.T, src, funcName string) map[string]profile.Position {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	out := map[string]profile.Position{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != funcName {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.IfStmt:
				if _, done := out["ifBody"]; done {
					return true
				}
				out["ifBody"] = positionOf(fset, node.Body.Lbrace)
				switch els := node.Else.(type) {
				case *ast.BlockStmt:
					if len(els.List) > 0 {
						out["elseBody"] = positionOf(fset, els.List[0].Pos())
					}
				case *ast.IfStmt:
					out["elseIfCond"] = positionOf(fset, els.Cond.Pos())
				}
			case *ast.RangeStmt:
				if _, done := out["loopBody"]; done {
					return true
				}
				if len(node.Body.List) > 0 {
					out["loopBody"] = positionOf(fset, node.Body.List[0].Pos())
				}
			}
			return true
		})
	}
	return out
}

// positionOf converts a token position into a profile position.
func positionOf(fset *token.FileSet, pos token.Pos) profile.Position {
	p := fset.Position(pos)
	return profile.Position{Line: p.Line, Col: p.Column}
}

// branchAt returns the branch of the given line, if there is one.
func branchAt(res *Result, line int) (Branch, bool) {
	for _, b := range res.Branches {
		if b.Line == line {
			return b, true
		}
	}
	return Branch{}, false
}

func TestAnalyzeDerivesElseCountFromCondition(t *testing.T) {
	// The else body has no coverage block: the number of times the else
	// path was taken has to be derived from the condition counter.
	root, p := buildDegradedFixture(t)
	pos := positionsOf(t, degradedSource, "F")
	dropBlockContaining(t, p, "example.com/x/x.go", pos["elseBody"])

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	b, ok := branchAt(res, 4)
	if !ok {
		t.Fatalf("no branch at line 4, got %+v", res.Branches)
	}
	if len(b.Outcomes) != 2 {
		t.Fatalf("outcomes = %+v, want two", b.Outcomes)
	}
	// F was called twice, once with a positive and once with a negative
	// number: the else path was taken once.
	if !b.Outcomes[0].Covered {
		t.Error("condition true is not covered")
	}
	if !b.Outcomes[1].Covered {
		t.Error("condition false is not covered, want it to be derived from the condition counter")
	}
}

func TestAnalyzeDerivesElseIfCountFromCondition(t *testing.T) {
	// The condition of the else if has no coverage block: the number of
	// times the else path was taken has to be derived from the condition
	// counter of the outer if.
	root, p := buildDegradedFixture(t)
	pos := positionsOf(t, degradedSource, "E")
	dropBlockContaining(t, p, "example.com/x/x.go", pos["elseIfCond"])

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	b, ok := branchAt(res, 12)
	if !ok {
		t.Fatalf("no branch at line 12, got %+v", res.Branches)
	}
	// E was called twice, the else if was reached once.
	if !b.Outcomes[0].Covered || !b.Outcomes[1].Covered {
		t.Errorf("outcomes = %+v, want both covered", b.Outcomes)
	}
}

func TestAnalyzeSkipsIfWithoutBodyBlock(t *testing.T) {
	// The body of the if has no coverage block: the branch point cannot
	// be located and has to be skipped.
	root, p := buildDegradedFixture(t)
	pos := positionsOf(t, degradedSource, "F")
	dropBlockContaining(t, p, "example.com/x/x.go", pos["ifBody"])

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if _, ok := branchAt(res, 4); ok {
		t.Errorf("the if at line 4 was reported although its body has no coverage block")
	}
	// The other branch points are still analysed.
	if _, ok := branchAt(res, 12); !ok {
		t.Errorf("the if at line 12 is missing: %+v", res.Branches)
	}
	if _, ok := branchAt(res, 22); !ok {
		t.Errorf("the range loop at line 22 is missing: %+v", res.Branches)
	}
}

func TestAnalyzeSkipsLoopWithoutBodyBlock(t *testing.T) {
	// The body of the loop has no coverage block: the branch point cannot
	// be located and has to be skipped.
	root, p := buildDegradedFixture(t)
	pos := positionsOf(t, degradedSource, "G")
	dropBlockContaining(t, p, "example.com/x/x.go", pos["loopBody"])

	res, err := Analyze(root, p)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}

	if _, ok := branchAt(res, 22); ok {
		t.Errorf("the range loop at line 22 was reported although its body has no coverage block")
	}
	if _, ok := branchAt(res, 4); !ok {
		t.Errorf("the if at line 4 is missing: %+v", res.Branches)
	}
}

// ---------------------------------------------------------------------------
// file index
// ---------------------------------------------------------------------------

func TestFileIndexLookup(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("testdata", "sample"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := newFileIndex(root)
	if err != nil {
		t.Fatalf("newFileIndex: %v", err)
	}

	if got, want := idx.modulePath, "example.com/branchcov/sample"; got != want {
		t.Errorf("modulePath = %q, want %q", got, want)
	}

	t.Run("module path prefix", func(t *testing.T) {
		got, ok := idx.lookup("example.com/branchcov/sample/sample.go")
		if !ok {
			t.Fatal("lookup failed")
		}
		if want := filepath.Join(root, "sample.go"); got != want {
			t.Errorf("lookup = %q, want %q", got, want)
		}
	})

	t.Run("absolute path", func(t *testing.T) {
		abs := filepath.Join(root, "sample.go")
		got, ok := idx.lookup(abs)
		if !ok {
			t.Fatal("lookup failed")
		}
		if got != abs {
			t.Errorf("lookup = %q, want %q", got, abs)
		}
	})

	t.Run("path suffix fallback", func(t *testing.T) {
		got, ok := idx.lookup("somewhere/else/branchcov/sample/sample.go")
		if !ok {
			t.Fatal("lookup failed")
		}
		if want := filepath.Join(root, "sample.go"); got != want {
			t.Errorf("lookup = %q, want %q", got, want)
		}
	})

	t.Run("unknown file", func(t *testing.T) {
		if _, ok := idx.lookup("example.com/unknown/pkg/nothing.go"); ok {
			t.Error("lookup succeeded, want failure")
		}
	})
}

func TestCollectFilesSkipsUnreadableDirectories(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: the directory would be readable anyway")
	}

	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "hidden.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(locked, 0o755); err != nil {
			t.Log(err)
		}
	})

	files := collectFiles(root)
	for _, f := range files {
		if strings.Contains(f, "locked") {
			t.Errorf("collectFiles returned %q, want the unreadable directory to be skipped", f)
		}
	}
	if len(files) != 1 || files[0] != "main.go" {
		t.Errorf("collectFiles = %v, want [main.go]", files)
	}
}

func TestFileIndexPrefersModulePathOverPathSuffix(t *testing.T) {
	// The profile name "example.com/mod/x.go" could also be matched by the
	// path suffix "mod/x.go". The module path of go.mod is unambiguous and
	// has to win, otherwise the wrong file is analysed.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"x.go", "mod/x.go"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	idx, err := newFileIndex(root)
	if err != nil {
		t.Fatalf("newFileIndex: %v", err)
	}

	got, ok := idx.lookup("example.com/mod/x.go")
	if !ok {
		t.Fatal("lookup failed")
	}
	if want := filepath.Join(root, "x.go"); got != want {
		t.Errorf("lookup = %q, want %q", got, want)
	}
}

func TestFileIndexWithoutModulePath(t *testing.T) {
	// Without a go.mod the module path is unknown and only the path
	// suffix can be used to resolve a profile entry.
	root := writeModule(t, "example.com/x", "x.go", "package x\n")
	if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}

	idx, err := newFileIndex(root)
	if err != nil {
		t.Fatalf("newFileIndex: %v", err)
	}
	if idx.modulePath != "" {
		t.Errorf("modulePath = %q, want it to be empty", idx.modulePath)
	}

	got, ok := idx.lookup("example.com/other/x.go")
	if !ok {
		t.Fatal("lookup failed")
	}
	if want := filepath.Join(root, "x.go"); got != want {
		t.Errorf("lookup = %q, want %q", got, want)
	}
}

func TestFileIndexUnknownFiles(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("testdata", "sample"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := newFileIndex(root)
	if err != nil {
		t.Fatalf("newFileIndex: %v", err)
	}

	// An absolute path that does not exist.
	if _, ok := idx.lookup(filepath.Join(root, "missing.go")); ok {
		t.Error("lookup of a missing absolute path succeeded")
	}
	// The module path matches but the file does not exist.
	if _, ok := idx.lookup("example.com/branchcov/sample/missing.go"); ok {
		t.Error("lookup of a missing module file succeeded")
	}
}

func TestFileIndexRejectsFileAsRoot(t *testing.T) {
	root := writeModule(t, "example.com/x", "x.go", "package x\n")
	if _, err := newFileIndex(filepath.Join(root, "x.go")); err == nil {
		t.Fatal("newFileIndex succeeded, want an error")
	}
}

func TestFileIndexDisplay(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("testdata", "sample"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := newFileIndex(root)
	if err != nil {
		t.Fatalf("newFileIndex: %v", err)
	}
	if got, want := idx.display(filepath.Join(root, "sample.go")), "sample.go"; got != want {
		t.Errorf("display = %q, want %q", got, want)
	}
}

func TestReadModulePath(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"simple", "module example.com/foo\n\ngo 1.26\n", "example.com/foo"},
		{"quoted", "module \"example.com/foo\"\n", "example.com/foo"},
		{"with comment", "module example.com/foo // a comment\n", "example.com/foo"},
		{"no module directive", "go 1.26\n", ""},
		{"module without a path", "module\ngo 1.26\n", ""},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name+".mod")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := readModulePath(path); got != tt.want {
				t.Errorf("readModulePath = %q, want %q", got, tt.want)
			}
		})
	}

	if got := readModulePath(filepath.Join(dir, "missing.mod")); got != "" {
		t.Errorf("readModulePath(missing) = %q, want %q", got, "")
	}
}

func TestCollectFilesSkipsSpecialDirs(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go")
	write("pkg/sub.go")
	write("testdata/ignored.go")
	write("vendor/dep.go")
	write(".git/config.go")
	write("node_modules/mod.go")
	write("notgo.txt")

	files := collectFiles(root)
	sort.Strings(files)

	want := []string{"main.go", "pkg/sub.go"}
	if len(files) != len(want) {
		t.Fatalf("collectFiles = %v, want %v", files, want)
	}
	for i := range want {
		if files[i] != want[i] {
			t.Errorf("collectFiles[%d] = %q, want %q", i, files[i], want[i])
		}
	}
}

func TestCollectFilesPrefersLongestPaths(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"a.go", "deep/nested/a.go"} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files := collectFiles(root)
	if len(files) != 2 {
		t.Fatalf("collectFiles = %v, want two entries", files)
	}
	if files[0] != "deep/nested/a.go" {
		t.Errorf("files[0] = %q, want the longest path first", files[0])
	}
}

// ---------------------------------------------------------------------------
// unit tests of the derivation rules
// ---------------------------------------------------------------------------

func TestLoopOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		header      int
		body        int
		wantBody    bool
		wantZero    bool
		wantUnknown bool
	}{
		{"never reached", 0, 0, false, false, false},
		{"entered but never iterated", 1, 0, false, true, false},
		{"entered several times, never iterated", 3, 0, false, true, false},
		{"single entry, iterated", 1, 1, true, false, false},
		{"single entry, iterated often", 1, 5, true, false, false},
		{"more entries than iterations", 3, 1, true, true, false},
		{"distribution unknown", 2, 4, true, false, true},
		{"distribution unknown, equal counts", 2, 2, true, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, zero, unknown := loopOutcomes(tt.header, tt.body)
			if body != tt.wantBody || zero != tt.wantZero || unknown != tt.wantUnknown {
				t.Errorf("loopOutcomes(%d, %d) = (%v, %v, %v), want (%v, %v, %v)",
					tt.header, tt.body, body, zero, unknown,
					tt.wantBody, tt.wantZero, tt.wantUnknown)
			}
		})
	}
}

func TestExprString(t *testing.T) {
	tests := []struct {
		name string
		expr string
		want string
	}{
		{"identifier", "foo", "foo"},
		{"literal", `"bar"`, `"bar"`},
		{"call", "fmt.Sprintf()", "fmt.Sprintf()"},
		{"selector", "foo.Bar", "foo.Bar"},
		{"binary", "a == b", "a == b"},
		{"unary", "!ok", "!ok"},
		{"pointer", "*p", "*p"},
		{"slice", "[]int", "[]int"},
		{"map", "map[string]int", "map[string]int"},
		{"interface", "interface{}", "interface{}"},
		{"index", "nums[0]", "nums[0]"},
		{"composite literal", "Point{}", "Point{}"},
		{"func type", "func()", "func"},
		{"any", "any", "any"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := parseExpr(t, tt.expr)
			if got := exprString(e); got != tt.want {
				t.Errorf("exprString(%s) = %q, want %q", tt.expr, got, tt.want)
			}
		})
	}
}

func TestCountAt(t *testing.T) {
	fa := &fileAnalyzer{
		name: "x.go",
		fset: newFileSet(t, "package x\n\nfunc f() {\n\tif a {\n\t\tb() // padding for point-block position\n\t}\n}\n"),
		blocks: []profile.Block{
			{Start: profile.Position{Line: 3, Col: 11}, End: profile.Position{Line: 4, Col: 7}, Count: 7},
			{Start: profile.Position{Line: 4, Col: 7}, End: profile.Position{Line: 5, Col: 9}, Count: 3},
			// Zero-statement block of an empty case clause.
			{Start: profile.Position{Line: 5, Col: 9}, End: profile.Position{Line: 5, Col: 9}, Count: 4},
		},
	}

	tests := []struct {
		name      string
		line      int
		col       int
		wantCount int
		wantOK    bool
	}{
		{"inside the first block", 4, 2, 7, true},
		{"exactly at the start of the second block", 4, 7, 3, true},
		{"inside the second block", 5, 3, 3, true},
		{"exactly at the point block", 5, 9, 4, true},
		{"just after the point block", 5, 10, 0, false},
		{"before the first block", 2, 1, 0, false},
		{"after the last block", 7, 1, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			count, ok := fa.countAtLineCol(tt.line, tt.col)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if count != tt.wantCount {
				t.Errorf("count = %d, want %d", count, tt.wantCount)
			}
		})
	}
}

// writeModule writes a module with a go.mod and one source file and returns
// the root directory.
func writeModule(t *testing.T, modulePath, fileName, src string) string {
	t.Helper()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+modulePath+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, fileName), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// countAtLineCol is countAt for a raw line/column pair.
func (fa *fileAnalyzer) countAtLineCol(line, col int) (int, bool) {
	var file *token.File
	fa.fset.Iterate(func(f *token.File) bool {
		file = f
		return false
	})
	if file == nil {
		return 0, false
	}
	// LineStart returns a token.Pos, the offset within the file has to be
	// calculated relative to the base of the file.
	offset := int(file.LineStart(line)) - file.Base() + col - 1
	return fa.countAt(file.Pos(offset))
}

// newFileSet parses src and returns its file set.
func newFileSet(t *testing.T, src string) *token.FileSet {
	t.Helper()
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "x.go", src, 0); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return fset
}

// parseExpr parses a single expression.
func parseExpr(t *testing.T, src string) ast.Expr {
	t.Helper()
	e, err := parser.ParseExpr(src)
	if err != nil {
		t.Fatalf("parse expression %q: %v", src, err)
	}
	return e
}
