// branchcov computes branch coverage (C1) for Go projects from a classic
// "go test -coverprofile" file.
//
// Go's native tooling only reports statement coverage (C0). This tool derives
// C1 from the same profile by combining it with the AST - see the analyzer
// package for the exact rules.
//
// Usage:
//
//	branchcov [flags] <coverage.out> <module-root>
//
// Flags:
//
//	-json          write the report as JSON instead of text
//	-fail-under-c0 exit with code 1 when the statement coverage is below
//	               the given percentage
//	-fail-under-c1 exit with code 1 when the branch coverage is below the
//	               given percentage
//	-version       print the version and exit
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/rkrakhofer/branchcov/internal/analyzer"
	"github.com/rkrakhofer/branchcov/internal/profile"
	"github.com/rkrakhofer/branchcov/internal/report"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

const usage = `Usage: branchcov [flags] <coverage.out> <module-root>

Computes branch coverage (C1) for a Go module from a "go test -coverprofile"
file. The module root is the directory that contains the go.mod of the
analysed module.

Flags:
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the testable entry point. It returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("branchcov", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}

	asJSON := fs.Bool("json", false, "write the report as JSON instead of text")
	failUnderC0 := fs.Float64("fail-under-c0", -1, "exit with code 1 when C0 is below this percentage")
	failUnderC1 := fs.Float64("fail-under-c1", -1, "exit with code 1 when C1 is below this percentage")
	printVersion := fs.Bool("version", false, "print the version and exit")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *printVersion {
		fmt.Fprintf(stdout, "branchcov %s\n", version)
		return 0
	}
	if fs.NArg() != 2 {
		fs.Usage()
		return 2
	}

	profilePath := fs.Arg(0)
	root := fs.Arg(1)

	p, err := profile.Load(profilePath)
	if err != nil {
		fmt.Fprintf(stderr, "cannot read profile: %v\n", err)
		return 1
	}

	res, err := analyzer.Analyze(root, p)
	if err != nil {
		fmt.Fprintf(stderr, "cannot analyze: %v\n", err)
		return 1
	}

	summary := report.Summarize(res)

	if *asJSON {
		if err := report.WriteJSON(stdout, summary); err != nil {
			fmt.Fprintf(stderr, "cannot write report: %v\n", err)
			return 1
		}
	} else {
		if err := report.WriteText(stdout, summary); err != nil {
			fmt.Fprintf(stderr, "cannot write report: %v\n", err)
			return 1
		}
	}

	if *failUnderC0 >= 0 && summary.C0 < *failUnderC0 {
		fmt.Fprintf(stderr, "C0 %.2f%% is below the required %.2f%%\n", summary.C0, *failUnderC0)
		return 1
	}
	if *failUnderC1 >= 0 && summary.C1 < *failUnderC1 {
		fmt.Fprintf(stderr, "C1 %.2f%% is below the required %.2f%%\n", summary.C1, *failUnderC1)
		return 1
	}

	return 0
}
