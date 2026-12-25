// Package analyzer derives branch coverage (C1) for Go code from a coverage
// profile and the source files it refers to.
//
// Go's native tooling only reports statement coverage (C0). The C1 metric is
// derived by combining the profile counters with the abstract syntax tree:
//
//	if statement:
//	    condCount  = executions of the block containing the condition
//	    trueCount  = executions of the block containing the first statement
//	                 of the if body
//	    falseCount = executions of the else body (or condCount - trueCount
//	                 when the else branch has no own coverage block)
//	    -> outcome "condition true"  is covered if trueCount  > 0
//	    -> outcome "condition false" is covered if falseCount > 0
//
//	for / range loop:
//	    headerCount = executions of the block containing the loop header,
//	                  i.e. the number of times the loop was entered
//	    bodyCount   = executions of the block containing the first statement
//	                  of the loop body, i.e. the total number of iterations
//	    -> outcome "body executed"   is covered if bodyCount > 0
//	    -> outcome "zero iterations" is covered if the loop was entered at
//	       least once but at least one of the entries did not iterate at all
//	       (indeterminate when the loop was entered more than once and the
//	        body ran at least as often as the entries, because the
//	        aggregated counters cannot tell how the iterations were
//	        distributed over the entries)
//
//	switch / type switch / select:
//	    one outcome per case clause, covered if its counter is > 0
//	    (Go emits a zero-statement counter block even for empty clauses)
//	    plus "no clause matched" / "no clause ready" (only when the
//	    construct has no default clause), covered if the construct was
//	    entered more often than the sum of its clause counters; with a
//	    fallthrough in a switch, a negative result is undecidable because
//	    one entry can increment several clause counters
//
// The short-circuit sub-branches of `&&` / `||` are NOT measurable: Go's
// coverage instrumentation does not emit separate blocks for them.
package analyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"

	"github.com/rkrakhofer/branchcov/internal/profile"
)

// Branch kinds.
const (
	KindIf        = "if"
	KindFor       = "for"
	KindRange     = "range"
	KindSwitch    = "switch"
	KindTypeSwitc = "type switch"
	KindSelect    = "select"
)

// Outcome is one possible result of a branch point.
type Outcome struct {
	Label   string `json:"label"`
	Covered bool   `json:"covered"`
	// Unknown marks an outcome the aggregated counters cannot decide.
	// Unknown outcomes are excluded from the C1 denominator.
	Unknown bool `json:"unknown,omitempty"`
}

// Branch is a single branch point in the source code.
type Branch struct {
	File     string    `json:"file"`
	Line     int       `json:"line"`
	Kind     string    `json:"kind"`
	Outcomes []Outcome `json:"outcomes"`
}

// Result is the outcome of a full analysis run.
type Result struct {
	Branches []Branch `json:"branches"`
	// StatementsTotal / StatementsCovered add up to the C0 metric.
	StatementsTotal   int `json:"statements_total"`
	StatementsCovered int `json:"statements_covered"`
	// UnresolvedFiles lists profile entries whose source file could not be
	// found below the module root.
	UnresolvedFiles []string `json:"unresolved_files,omitempty"`
}

// Analyze inspects every source file referenced by the profile below root
// and derives the branch points of the module.
//
// The file names inside a coverage profile are import paths
// (e.g. "github.com/richard/mcp-cms/client/client.go"). They are mapped
// back to the files below root via the module path of root/go.mod, via an
// absolute path, or - as a last resort - by matching the longest matching
// path suffix.
func Analyze(root string, p *profile.Profile) (*Result, error) {
	idx, err := newFileIndex(root)
	if err != nil {
		return nil, err
	}

	res := &Result{}

	names := make([]string, 0, len(p.Files))
	for name := range p.Files {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		blocks := p.Files[name]
		for _, b := range blocks {
			res.StatementsTotal += b.Stmts
			if b.Count > 0 {
				res.StatementsCovered += b.Stmts
			}
		}

		path, ok := idx.lookup(name)
		if !ok {
			res.UnresolvedFiles = append(res.UnresolvedFiles, name)
			continue
		}

		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}

		fa := &fileAnalyzer{
			name:   idx.display(path),
			blocks: blocks,
			fset:   fset,
		}
		res.Branches = append(res.Branches, fa.branches(file)...)
	}

	// The branches of all files are sorted by file name and line.
	sort.SliceStable(res.Branches, func(i, j int) bool {
		if res.Branches[i].File != res.Branches[j].File {
			return res.Branches[i].File < res.Branches[j].File
		}
		return res.Branches[i].Line < res.Branches[j].Line
	})

	return res, nil
}

// fileAnalyzer holds the coverage blocks of a single source file.
type fileAnalyzer struct {
	name   string
	blocks []profile.Block
	fset   *token.FileSet
}

// branches collects all branch points of a parsed file. The result is
// ordered by line, the sorting by file name happens in Analyze.
func (fa *fileAnalyzer) branches(file *ast.File) []Branch {
	var out []Branch

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.IfStmt:
			if b, ok := fa.ifBranch(node); ok {
				out = append(out, b)
			}
		case *ast.ForStmt:
			if b, ok := fa.loopBranch(KindFor, node.Pos(), node.Body, node.Cond == nil); ok {
				out = append(out, b)
			}
		case *ast.RangeStmt:
			if b, ok := fa.loopBranch(KindRange, node.Pos(), node.Body, false); ok {
				out = append(out, b)
			}
		case *ast.SwitchStmt:
			out = append(out, fa.switchBranches(node)...)
		case *ast.TypeSwitchStmt:
			out = append(out, fa.typeSwitchBranches(node)...)
		case *ast.SelectStmt:
			out = append(out, fa.selectBranches(node)...)
		}
		return true
	})

	return out
}

// ifBranch analyses an if statement (including else-if chains).
func (fa *fileAnalyzer) ifBranch(node *ast.IfStmt) (Branch, bool) {
	if len(node.Body.List) == 0 {
		return Branch{}, false
	}

	condCount, ok := fa.countAt(node.Cond.Pos())
	if !ok {
		return Branch{}, false
	}
	trueCount, ok := fa.countAt(node.Body.List[0].Pos())
	if !ok {
		return Branch{}, false
	}

	// The else path is taken condCount - trueCount times. When the else
	// branch has its own coverage block, its counter is the exact value.
	falseCount := condCount - trueCount
	switch els := node.Else.(type) {
	case *ast.BlockStmt:
		if len(els.List) > 0 {
			if c, ok := fa.countAt(els.List[0].Pos()); ok {
				falseCount = c
			}
		}
	case *ast.IfStmt:
		if c, ok := fa.countAt(els.Cond.Pos()); ok {
			falseCount = c
			// An else-if chain inherits the counter of the else
			// condition: the else branch was taken exactly that
			// often.
		}
	}
	if falseCount < 0 {
		falseCount = 0
	}

	return Branch{
		File: fa.name,
		Line: fa.line(node.Pos()),
		Kind: KindIf,
		Outcomes: []Outcome{
			{Label: "condition true", Covered: trueCount > 0},
			{Label: "condition false", Covered: falseCount > 0},
		},
	}, true
}

// loopBranch analyses a for or range loop. A conditionless "for {}" has no
// zero-iteration path, so it gets only the "body executed" outcome.
func (fa *fileAnalyzer) loopBranch(kind string, header token.Pos, body *ast.BlockStmt, condless bool) (Branch, bool) {
	if body == nil || len(body.List) == 0 {
		return Branch{}, false
	}

	headerCount, ok := fa.countAt(header)
	if !ok {
		return Branch{}, false
	}
	bodyCount, ok := fa.countAt(body.List[0].Pos())
	if !ok {
		return Branch{}, false
	}

	bodyExecuted, zeroIterations, zeroUnknown := loopOutcomes(headerCount, bodyCount)
	outcomes := []Outcome{{Label: "body executed", Covered: bodyExecuted}}
	if !condless {
		outcomes = append(outcomes, Outcome{
			Label:   "zero iterations",
			Covered: zeroIterations,
			Unknown: zeroUnknown,
		})
	}

	return Branch{
		File:     fa.name,
		Line:     fa.line(header),
		Kind:     kind,
		Outcomes: outcomes,
	}, true
}

// loopOutcomes derives the two outcomes of a loop from its counters.
//
// headerCount is the number of times the loop was entered, bodyCount the
// total number of body executions over all entries. Because the counters are
// aggregated, the distribution of the iterations over the entries is unknown:
// "zero iterations" can only be decided when the body never ran at all or
// when fewer iterations than entries happened.
func loopOutcomes(headerCount, bodyCount int) (bodyExecuted, zeroIterations, zeroUnknown bool) {
	switch {
	case headerCount == 0:
		// The loop was never reached: neither outcome happened.
		return false, false, false
	case bodyCount == 0:
		// The loop was entered but never iterated.
		return false, true, false
	case headerCount == 1:
		// A single entry that ran the body cannot have been a zero
		// iteration entry.
		return true, false, false
	case bodyCount < headerCount:
		// More entries than iterations: at least one entry did not
		// iterate at all.
		return true, true, false
	default:
		// Several entries, at least as many iterations as entries: the
		// distribution over the entries is unknown.
		return true, false, true
	}
}

// switchBranches analyses a switch statement.
func (fa *fileAnalyzer) switchBranches(node *ast.SwitchStmt) []Branch {
	tagPos := node.Pos()
	if node.Tag != nil {
		tagPos = node.Tag.Pos()
	}

	tagCount, tagKnown := fa.countAt(tagPos)
	clauses, hasDefault, complete := fa.clauses(node.Body.List, clauseLabel)
	if len(clauses) == 0 {
		return nil
	}

	outcomes := make([]Outcome, 0, len(clauses)+1)
	sum := 0
	for _, c := range clauses {
		outcomes = append(outcomes, Outcome{Label: c.label, Covered: c.count > 0})
		sum += c.count
	}

	// Without a default clause the construct can be entered without any
	// clause matching. A fallthrough can make one entry increment several
	// clause counters, so a negative result is then undecidable.
	if !hasDefault && complete && tagKnown {
		o := unmatchedOutcome("no clause matched", tagCount, sum)
		if !o.Covered && hasFallthrough(node.Body.List) {
			o.Unknown = true
		}
		outcomes = append(outcomes, o)
	}

	return []Branch{{
		File:     fa.name,
		Line:     fa.line(node.Pos()),
		Kind:     KindSwitch,
		Outcomes: outcomes,
	}}
}

// typeSwitchBranches analyses a type switch statement.
func (fa *fileAnalyzer) typeSwitchBranches(node *ast.TypeSwitchStmt) []Branch {
	var tagPos token.Pos
	switch assign := node.Assign.(type) {
	case *ast.AssignStmt:
		if len(assign.Rhs) > 0 {
			tagPos = assign.Rhs[0].Pos()
		}
	case *ast.ExprStmt:
		tagPos = assign.X.Pos()
	}
	if tagPos == token.NoPos {
		return nil
	}

	tagCount, tagKnown := fa.countAt(tagPos)
	clauses, hasDefault, complete := fa.clauses(node.Body.List, typeClauseLabel)
	if len(clauses) == 0 {
		return nil
	}

	outcomes := make([]Outcome, 0, len(clauses)+1)
	sum := 0
	for _, c := range clauses {
		outcomes = append(outcomes, Outcome{Label: c.label, Covered: c.count > 0})
		sum += c.count
	}

	if !hasDefault && complete && tagKnown {
		outcomes = append(outcomes, unmatchedOutcome("no clause matched", tagCount, sum))
	}

	return []Branch{{
		File:     fa.name,
		Line:     fa.line(node.Pos()),
		Kind:     KindTypeSwitc,
		Outcomes: outcomes,
	}}
}

// selectBranches analyses a select statement.
func (fa *fileAnalyzer) selectBranches(node *ast.SelectStmt) []Branch {
	tagCount, tagKnown := fa.countAt(node.Pos())
	clauses, hasDefault, complete := fa.clauses(node.Body.List, commLabel)
	if len(clauses) == 0 {
		return nil
	}

	outcomes := make([]Outcome, 0, len(clauses)+1)
	sum := 0
	for _, c := range clauses {
		outcomes = append(outcomes, Outcome{Label: c.label, Covered: c.count > 0})
		sum += c.count
	}

	if !hasDefault && complete && tagKnown {
		outcomes = append(outcomes, unmatchedOutcome("no clause ready", tagCount, sum))
	}

	return []Branch{{
		File:     fa.name,
		Line:     fa.line(node.Pos()),
		Kind:     KindSelect,
		Outcomes: outcomes,
	}}
}

// clause is an analysed case clause.
type clause struct {
	label string
	count int
}

// clauses analyses a list of case clauses. It returns the clauses, whether
// one of them is a default clause and whether all clauses could be located
// in the coverage profile.
//
// Both switch statements (*ast.CaseClause) and select statements
// (*ast.CommClause) are supported. Go emits a zero-statement counter block
// after the colon of an empty clause, so even empty clauses are measurable.
func (fa *fileAnalyzer) clauses(list []ast.Stmt, label func(ast.Stmt) string) ([]clause, bool, bool) {
	var out []clause
	hasDefault := false
	complete := true

	for _, stmt := range list {
		var body []ast.Stmt
		var isDefault bool
		var colon token.Pos

		switch cl := stmt.(type) {
		case *ast.CaseClause:
			body, isDefault, colon = cl.Body, cl.List == nil, cl.Colon
		case *ast.CommClause:
			body, isDefault, colon = cl.Body, cl.Comm == nil, cl.Colon
		default:
			continue
		}

		if isDefault {
			hasDefault = true
		}
		pos := colon + 1
		if len(body) > 0 {
			pos = body[0].Pos()
		}
		count, ok := fa.countAt(pos)
		if !ok {
			complete = false
			continue
		}
		out = append(out, clause{label: label(stmt), count: count})
	}

	return out, hasDefault, complete
}

// hasFallthrough reports whether a switch contains a fallthrough statement.
// With a fallthrough, one switch entry can increment several clause counters,
// so their sum no longer equals the number of entries that matched a clause.
func hasFallthrough(list []ast.Stmt) bool {
	for _, stmt := range list {
		cl, ok := stmt.(*ast.CaseClause)
		if !ok || len(cl.Body) == 0 {
			continue
		}
		if br, ok := cl.Body[len(cl.Body)-1].(*ast.BranchStmt); ok && br.Tok == token.FALLTHROUGH {
			return true
		}
	}
	return false
}

// unmatchedOutcome builds the outcome of a construct without a default
// clause that reports the entries which matched no clause at all.
//
// tagCount is the number of times the construct was entered, sum the total
// of its clause counters. tagCount > sum proves that at least one entry
// matched no clause; the converse holds only when no fallthrough inflates
// sum (checked by the caller).
func unmatchedOutcome(label string, tagCount, sum int) Outcome {
	return Outcome{Label: label, Covered: tagCount > sum}
}

// countAt returns the execution counter of the coverage block that
// contains pos. Go emits zero-statement blocks with Start == End for empty
// case clauses; such a point block matches exactly its start position.
func (fa *fileAnalyzer) countAt(pos token.Pos) (int, bool) {
	if pos == token.NoPos {
		return 0, false
	}
	p := fa.fset.Position(pos)
	target := profile.Position{Line: p.Line, Col: p.Column}

	// Find the last block that starts at or before the position.
	idx := sort.Search(len(fa.blocks), func(i int) bool {
		return fa.blocks[i].Start.After(target)
	})
	if idx == 0 {
		return 0, false
	}
	b := fa.blocks[idx-1]
	if b.Start == b.End {
		if b.Start == target {
			return b.Count, true
		}
		return 0, false
	}
	if target.Before(b.Start) || !target.Before(b.End) {
		return 0, false
	}
	return b.Count, true
}

// line returns the source line of a position.
func (fa *fileAnalyzer) line(pos token.Pos) int {
	return fa.fset.Position(pos).Line
}

// clauseLabel renders the label of a case clause of a value switch.
func clauseLabel(stmt ast.Stmt) string {
	cl, ok := stmt.(*ast.CaseClause)
	if !ok {
		return "case"
	}
	if cl.List == nil {
		return "default"
	}
	parts := make([]string, 0, len(cl.List))
	for _, e := range cl.List {
		parts = append(parts, exprString(e))
	}
	return "case " + strings.Join(parts, ", ")
}

// typeClauseLabel renders the label of a case clause of a type switch.
func typeClauseLabel(stmt ast.Stmt) string {
	cl, ok := stmt.(*ast.CaseClause)
	if !ok {
		return "case"
	}
	if cl.List == nil {
		return "default"
	}
	parts := make([]string, 0, len(cl.List))
	for _, e := range cl.List {
		parts = append(parts, exprString(e))
	}
	return "case " + strings.Join(parts, ", ")
}

// commLabel renders the label of a communication clause of a select.
func commLabel(stmt ast.Stmt) string {
	cl, ok := stmt.(*ast.CommClause)
	if !ok {
		return "case"
	}
	if cl.Comm == nil {
		return "default"
	}
	switch comm := cl.Comm.(type) {
	case *ast.SendStmt:
		return "send " + exprString(comm.Chan)
	case *ast.AssignStmt:
		return "recv"
	case *ast.ExprStmt:
		return "recv"
	}
	return "case"
}

// exprString renders an expression in a short, human readable form.
func exprString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.BasicLit:
		return v.Value
	case *ast.CallExpr:
		return exprString(v.Fun) + "()"
	case *ast.SelectorExpr:
		return exprString(v.X) + "." + v.Sel.Name
	case *ast.BinaryExpr:
		return exprString(v.X) + " " + v.Op.String() + " " + exprString(v.Y)
	case *ast.UnaryExpr:
		return v.Op.String() + exprString(v.X)
	case *ast.StarExpr:
		return "*" + exprString(v.X)
	case *ast.ArrayType:
		return "[]" + exprString(v.Elt)
	case *ast.IndexExpr:
		return exprString(v.X) + "[" + exprString(v.Index) + "]"
	case *ast.CompositeLit:
		return exprString(v.Type) + "{}"
	case *ast.MapType:
		return "map[" + exprString(v.Key) + "]" + exprString(v.Value)
	case *ast.InterfaceType:
		return "interface{}"
	case *ast.FuncType:
		return "func"
	}
	return "?"
}
