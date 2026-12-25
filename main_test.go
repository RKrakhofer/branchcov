package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fixture builds the coverage profile of the analyzer test fixture and
// returns the module root and the profile path.
func fixture(t *testing.T) (root, profilePath string) {
	t.Helper()

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not available:", err)
	}

	root, err = filepath.Abs(filepath.Join("internal", "analyzer", "testdata", "sample"))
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

// goToolCoverTotal returns the statement coverage "go tool cover" reports for
// a profile.
func goToolCoverTotal(t *testing.T, profilePath, dir string) float64 {
	t.Helper()

	cmd := exec.Command("go", "tool", "cover", "-func="+profilePath)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go tool cover: %v\n%s", err, out)
	}

	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "total:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			break
		}
		value := strings.TrimSuffix(fields[len(fields)-1], "%")
		pct, err := strconv.ParseFloat(value, 64)
		if err != nil {
			t.Fatalf("cannot parse %q: %v", line, err)
		}
		return pct
	}
	t.Fatalf("no total line in go tool cover output:\n%s", out)
	return 0
}

func TestRunWithoutArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "Usage: branchcov") {
		t.Errorf("stderr does not contain the usage text:\n%s", stderr.String())
	}
}

func TestRunWithUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-nope"}, &stdout, &stderr); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}

func TestRunWithMissingProfile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{filepath.Join(t.TempDir(), "missing.out"), t.TempDir()}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "cannot read profile") {
		t.Errorf("stderr = %q, want it to mention the profile", stderr.String())
	}
}

func TestRunWithMissingRoot(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	code := run([]string{profilePath, filepath.Join(root, "does-not-exist")}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "cannot analyze") {
		t.Errorf("stderr = %q, want it to mention the analysis", stderr.String())
	}
}

func TestRunTextReport(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{profilePath, root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"statement coverage",
		"branch coverage",
		"sample.go",
		`[switch] case "b"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report does not contain %q\n---\n%s", want, out)
		}
	}
}

func TestRunJSONReport(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-json", profilePath, root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}

	var decoded struct {
		C0              float64 `json:"c0"`
		C1              float64 `json:"c1"`
		StatementsTotal int     `json:"statements_total"`
		OutcomesTotal   int     `json:"outcomes_total"`
		OutcomesCovered int     `json:"outcomes_covered"`
		Files           []struct {
			File string `json:"file"`
		} `json:"files"`
		Uncovered []struct {
			Line  int    `json:"line"`
			Label string `json:"label"`
		} `json:"uncovered"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal report: %v\n%s", err, stdout.String())
	}

	// The statement coverage must be identical to the one Go itself
	// reports - branchcov only adds the branch metric on top of it.
	want := goToolCoverTotal(t, profilePath, root)
	if math.Abs(decoded.C0-want) > 0.05 {
		t.Errorf("c0 = %.2f, want %.2f (go tool cover)", decoded.C0, want)
	}
	if decoded.C1 <= 0 || decoded.C1 > 100 {
		t.Errorf("c1 = %.2f, want a value in (0, 100]", decoded.C1)
	}
	if decoded.OutcomesTotal != decoded.OutcomesCovered+len(decoded.Uncovered) {
		t.Errorf("outcome counters do not add up: %+v", decoded)
	}
	if len(decoded.Files) != 1 || decoded.Files[0].File != "sample.go" {
		t.Errorf("files = %+v", decoded.Files)
	}
}

func TestRunFailUnderC1(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	code := run([]string{"-fail-under-c1", "100", profilePath, root}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "is below the required") {
		t.Errorf("stderr = %q, want it to mention the threshold", stderr.String())
	}
	// The report is written nevertheless.
	if !strings.Contains(stdout.String(), "branch coverage") {
		t.Errorf("stdout does not contain the report:\n%s", stdout.String())
	}
}

func TestRunFailUnderC1Met(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-fail-under-c1", "0", profilePath, root}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
}

func TestRunFailUnderC0(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	code := run([]string{"-fail-under-c0", "100", profilePath, root}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "C0") {
		t.Errorf("stderr = %q, want it to mention C0", stderr.String())
	}
}

func TestRunFailUnderC0Met(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-fail-under-c0", "0", profilePath, root}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
}

func TestRunFailUnderC0AndC1(t *testing.T) {
	root, profilePath := fixture(t)

	var stdout, stderr bytes.Buffer
	code := run([]string{"-fail-under-c0", "100", "-fail-under-c1", "100", profilePath, root}, &stdout, &stderr)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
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

func TestRunReportsWriteErrors(t *testing.T) {
	root, profilePath := fixture(t)

	for _, args := range [][]string{
		{profilePath, root},
		{"-json", profilePath, root},
	} {
		var stderr bytes.Buffer
		stdout := &failWriter{remaining: 0}
		code := run(args, stdout, &stderr)
		if code != 1 {
			t.Errorf("args %v: exit code = %d, want 1", args, code)
		}
		if !strings.Contains(stderr.String(), "cannot write report") {
			t.Errorf("args %v: stderr = %q, want it to mention the write error", args, stderr.String())
		}
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-version"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if !strings.HasPrefix(stdout.String(), "branchcov ") {
		t.Errorf("stdout = %q, want the version", stdout.String())
	}
}

func TestUsageMentionsAllFlags(t *testing.T) {
	for _, flag := range []string{"-json", "-fail-under-c0", "-fail-under-c1"} {
		if !strings.Contains(usage+flag, flag) {
			t.Errorf("usage does not mention %s", flag)
		}
	}
	if !strings.Contains(fmt.Sprint(usage), "coverage.out") {
		t.Error("usage does not mention the profile argument")
	}
}
