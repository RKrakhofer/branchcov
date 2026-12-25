package analyzer

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// fileIndex maps the file names used inside a coverage profile to the source
// files below a module root.
//
// A coverage profile stores the import path of the package plus the file
// name, e.g. "github.com/richard/mcp-cms/client/client.go". Mapping that
// back to a file on disk is done in three steps:
//
//  1. the profile name is an absolute path -> use it as is
//  2. the profile name starts with the module path of root/go.mod -> the
//     remainder is relative to the module root
//  3. otherwise the longest matching path suffix below the root wins
type fileIndex struct {
	root       string
	modulePath string
	// suffixes holds all relative file paths below the root, sorted by
	// descending path length so that the longest match wins.
	suffixes []string
}

// newFileIndex builds the index for the module below root.
func newFileIndex(root string) (*fileIndex, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &os.PathError{Op: "open", Path: root, Err: os.ErrInvalid}
	}

	idx := &fileIndex{root: abs}
	idx.modulePath = readModulePath(filepath.Join(abs, "go.mod"))
	idx.suffixes = collectFiles(abs)
	return idx, nil
}

// lookup returns the absolute path of the source file for a profile entry.
func (idx *fileIndex) lookup(name string) (string, bool) {
	// 1. absolute path
	if filepath.IsAbs(name) {
		if isFile(name) {
			return name, true
		}
	}

	// 2. relative to the module path
	if idx.modulePath != "" {
		prefix := idx.modulePath + "/"
		if strings.HasPrefix(name, prefix) {
			candidate := filepath.Join(idx.root, filepath.FromSlash(strings.TrimPrefix(name, prefix)))
			if isFile(candidate) {
				return candidate, true
			}
		}
	}

	// 3. longest matching path suffix
	for _, suffix := range idx.suffixes {
		if name == suffix || strings.HasSuffix(name, "/"+suffix) {
			return filepath.Join(idx.root, filepath.FromSlash(suffix)), true
		}
	}

	return "", false
}

// display returns the path of a file relative to the root, for reports.
func (idx *fileIndex) display(path string) string {
	rel, err := filepath.Rel(idx.root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// readModulePath extracts the module path from a go.mod file. It returns an
// empty string when the file cannot be read or has no module directive.
func readModulePath(goMod string) string {
	f, err := os.Open(goMod)
	if err != nil {
		return ""
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "module") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "module"))
		if rest == "" || rest == line {
			continue
		}
		// Strip a trailing line comment ("module example.com/foo // why").
		if idx := strings.Index(rest, "//"); idx >= 0 {
			rest = strings.TrimSpace(rest[:idx])
		}
		return strings.Trim(rest, "\"")
	}
	return ""
}

// collectFiles returns the relative paths of all files below root, sorted by
// descending path length.
func collectFiles(root string) []string {
	var out []string

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			// Unreadable directories are skipped, they cannot contain
			// source files we could analyse anyway.
			if info != nil && info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "vendor", "testdata", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return out
	}

	// Longest paths first: a suffix match should prefer the most specific
	// candidate.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && len(out[j]) > len(out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// isFile reports whether path exists and is a regular file.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
