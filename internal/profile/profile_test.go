package profile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleProfile = `mode: atomic
github.com/richard/mcp-cms/client/client.go:16.13,26.25 8 0
github.com/richard/mcp-cms/client/client.go:26.25,28.3 1 3
github.com/richard/mcp-cms/main.go:30.2,37.43 6 1
`

func TestParse(t *testing.T) {
	p, err := Parse(strings.NewReader(sampleProfile))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if p.Mode != "atomic" {
		t.Errorf("Mode = %q, want %q", p.Mode, "atomic")
	}
	if len(p.Files) != 2 {
		t.Fatalf("len(Files) = %d, want 2", len(p.Files))
	}

	client := p.Files["github.com/richard/mcp-cms/client/client.go"]
	if len(client) != 2 {
		t.Fatalf("len(client blocks) = %d, want 2", len(client))
	}
	if got, want := client[0], (Block{
		Start: Position{Line: 16, Col: 13},
		End:   Position{Line: 26, Col: 25},
		Stmts: 8,
		Count: 0,
	}); got != want {
		t.Errorf("client[0] = %+v, want %+v", got, want)
	}
	if got, want := client[1].Count, 3; got != want {
		t.Errorf("client[1].Count = %d, want %d", got, want)
	}
}

func TestParseSortsBlocks(t *testing.T) {
	const unordered = `mode: set
example.com/x/a.go:40.1,41.2 1 1
example.com/x/a.go:10.1,11.2 2 5
example.com/x/a.go:20.1,21.2 3 0
`
	p, err := Parse(strings.NewReader(unordered))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	blocks := p.Files["example.com/x/a.go"]
	wantLines := []int{10, 20, 40}
	for i, want := range wantLines {
		if got := blocks[i].Start.Line; got != want {
			t.Errorf("blocks[%d].Start.Line = %d, want %d", i, got, want)
		}
	}
}

func TestParseIgnoresBlankLines(t *testing.T) {
	const withBlanks = `mode: count

example.com/x/a.go:1.1,2.2 1 1

`
	p, err := Parse(strings.NewReader(withBlanks))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(p.Files) != 1 {
		t.Fatalf("len(Files) = %d, want 1", len(p.Files))
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{"missing colon", "example.com/x/a.go 1.1,2.2 1 1\n", "missing ':'"},
		{"empty file name", ":1.1,2.2 1 1\n", "missing file name"},
		{"too few fields", "example.com/x/a.go:1.1,2.2 1\n", "expected 3 fields"},
		{"too many fields", "example.com/x/a.go:1.1,2.2 1 1 1\n", "expected 3 fields"},
		{"malformed range", "example.com/x/a.go:1.1 1 1\n", "malformed range"},
		{"malformed position", "example.com/x/a.go:1,2.2 1 1\n", "malformed position"},
		{"invalid line", "example.com/x/a.go:x.2,3.4 1 1\n", "invalid line"},
		{"invalid column", "example.com/x/a.go:1.x,3.4 1 1\n", "invalid column"},
		{"invalid end column", "example.com/x/a.go:1.1,3.x 1 1\n", "invalid column"},
		{"invalid end line", "example.com/x/a.go:1.1,y.4 1 1\n", "invalid line"},
		{"position out of range", "example.com/x/a.go:0.1,3.4 1 1\n", "out of range"},
		{"invalid statement count", "example.com/x/a.go:1.1,2.2 x 1\n", "invalid statement count"},
		{"negative statement count", "example.com/x/a.go:1.1,2.2 -1 1\n", "negative statement count"},
		{"invalid execution count", "example.com/x/a.go:1.1,2.2 1 x\n", "invalid execution count"},
		{"negative execution count", "example.com/x/a.go:1.1,2.2 1 -1\n", "negative execution count"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.content))
			if err == nil {
				t.Fatalf("Parse(%q) succeeded, want error", tt.content)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestParseReportsLineNumber(t *testing.T) {
	const bad = `mode: atomic
example.com/x/a.go:1.1,2.2 1 1
broken line
`
	_, err := Parse(strings.NewReader(bad))
	if err == nil {
		t.Fatal("Parse succeeded, want error")
	}
	if !strings.Contains(err.Error(), "line 3") {
		t.Errorf("error = %q, want it to mention line 3", err.Error())
	}
}

// errReader always fails.
type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, errors.New("read error")
}

func TestParsePropagatesReadErrors(t *testing.T) {
	_, err := Parse(errReader{})
	if err == nil {
		t.Fatal("Parse succeeded, want error")
	}
	if !strings.Contains(err.Error(), "read profile") {
		t.Errorf("error = %q, want it to mention the read error", err.Error())
	}
}

func TestPositionBeforeAfter(t *testing.T) {
	tests := []struct {
		name   string
		p, o   Position
		before bool
		after  bool
	}{
		{"same position", Position{2, 3}, Position{2, 3}, false, false},
		{"earlier line", Position{1, 9}, Position{2, 1}, true, false},
		{"earlier column", Position{2, 3}, Position{2, 4}, true, false},
		{"later line", Position{3, 1}, Position{2, 9}, false, true},
		{"later column", Position{2, 5}, Position{2, 4}, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.Before(tt.o); got != tt.before {
				t.Errorf("%v.Before(%v) = %v, want %v", tt.p, tt.o, got, tt.before)
			}
			if got := tt.p.After(tt.o); got != tt.after {
				t.Errorf("%v.After(%v) = %v, want %v", tt.p, tt.o, got, tt.after)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.out")
	if err := os.WriteFile(path, []byte(sampleProfile), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if p.Mode != "atomic" {
		t.Errorf("Mode = %q, want %q", p.Mode, "atomic")
	}
	if len(p.Files) != 2 {
		t.Errorf("len(Files) = %d, want 2", len(p.Files))
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "does-not-exist.out"))
	if err == nil {
		t.Fatal("Load succeeded, want error")
	}
	if !strings.Contains(err.Error(), "open profile") {
		t.Errorf("error = %q, want it to mention the profile", err.Error())
	}
}

func TestLoadMalformedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.out")
	if err := os.WriteFile(path, []byte("this is not a profile\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load succeeded, want error")
	}
	if !strings.Contains(err.Error(), "parse profile") {
		t.Errorf("error = %q, want it to mention the parse step", err.Error())
	}
}
