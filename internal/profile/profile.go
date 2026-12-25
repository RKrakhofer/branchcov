// Package profile parses Go coverage profiles as written by
// "go test -coverprofile=<file>".
//
// A profile is a text file. The first line is "mode: <coverage mode>", every
// following line describes one coverage block:
//
//	<file>:<startLine>.<startCol>,<endLine>.<endCol> <numStmt> <count>
//
// The file name is the import path of the package plus the file name
// (e.g. "github.com/richard/mcp-cms/client/client.go") in module mode, an
// absolute path in GOPATH mode.
package profile

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Position is a position inside a source file (1-based line and column).
type Position struct {
	Line int
	Col  int
}

// Before reports whether p lies before o.
func (p Position) Before(o Position) bool {
	if p.Line != o.Line {
		return p.Line < o.Line
	}
	return p.Col < o.Col
}

// After reports whether p lies after o.
func (p Position) After(o Position) bool {
	return o.Before(p)
}

// Block is one coverage block: a source range together with the number of
// statements it contains and how often the block was executed.
type Block struct {
	Start Position
	End   Position
	Stmts int
	Count int
}

// Profile is a parsed coverage profile. Files maps the file name as written
// in the profile to its coverage blocks, ordered by start position.
type Profile struct {
	// Mode is the coverage mode ("set", "count", "atomic").
	Mode string
	// Files holds the coverage blocks per file name.
	Files map[string][]Block
}

// Load reads and parses the coverage profile stored at path.
func Load(path string) (*Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open profile %s: %w", path, err)
	}
	defer f.Close()

	p, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("parse profile %s: %w", path, err)
	}
	return p, nil
}

// Parse reads a coverage profile from r.
func Parse(r io.Reader) (*Profile, error) {
	p := &Profile{Files: make(map[string][]Block)}

	sc := bufio.NewScanner(r)
	// Long file names make the default 64 KiB buffer insufficient.
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	lineNo := 0
	for sc.Scan() {
		lineNo++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "mode:") {
			p.Mode = strings.TrimSpace(strings.TrimPrefix(text, "mode:"))
			continue
		}
		file, block, err := parseLine(text)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		p.Files[file] = append(p.Files[file], block)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}

	for file, blocks := range p.Files {
		sort.Slice(blocks, func(i, j int) bool {
			return blocks[i].Start.Before(blocks[j].Start)
		})
		p.Files[file] = blocks
	}
	return p, nil
}

// parseLine parses "<file>:<range> <numStmt> <count>".
func parseLine(text string) (string, Block, error) {
	idx := strings.LastIndex(text, ":")
	if idx < 0 {
		return "", Block{}, fmt.Errorf("missing ':' in %q", text)
	}
	file := text[:idx]
	if file == "" {
		return "", Block{}, fmt.Errorf("missing file name in %q", text)
	}

	fields := strings.Fields(text[idx+1:])
	if len(fields) != 3 {
		return "", Block{}, fmt.Errorf("expected 3 fields after ':' in %q, got %d", text, len(fields))
	}

	rng := strings.Split(fields[0], ",")
	if len(rng) != 2 {
		return "", Block{}, fmt.Errorf("malformed range %q", fields[0])
	}
	start, err := parsePosition(rng[0])
	if err != nil {
		return "", Block{}, err
	}
	end, err := parsePosition(rng[1])
	if err != nil {
		return "", Block{}, err
	}

	stmts, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", Block{}, fmt.Errorf("invalid statement count %q", fields[1])
	}
	if stmts < 0 {
		return "", Block{}, fmt.Errorf("negative statement count %q", fields[1])
	}
	count, err := strconv.Atoi(fields[2])
	if err != nil {
		return "", Block{}, fmt.Errorf("invalid execution count %q", fields[2])
	}
	if count < 0 {
		return "", Block{}, fmt.Errorf("negative execution count %q", fields[2])
	}

	return file, Block{Start: start, End: end, Stmts: stmts, Count: count}, nil
}

// parsePosition parses "<line>.<col>".
func parsePosition(text string) (Position, error) {
	parts := strings.Split(text, ".")
	if len(parts) != 2 {
		return Position{}, fmt.Errorf("malformed position %q", text)
	}
	line, err := strconv.Atoi(parts[0])
	if err != nil {
		return Position{}, fmt.Errorf("invalid line in position %q", text)
	}
	col, err := strconv.Atoi(parts[1])
	if err != nil {
		return Position{}, fmt.Errorf("invalid column in position %q", text)
	}
	if line < 1 || col < 1 {
		return Position{}, fmt.Errorf("position %q out of range", text)
	}
	return Position{Line: line, Col: col}, nil
}
