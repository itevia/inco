package internal

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// GitAttributesFile is the git attributes file of a project.
	GitAttributesFile = ".gitattributes"
	// LineEndingRule turns off git line-ending conversion for the artifacts.
	LineEndingRule    = "packages/** -text"
	lineEndingComment = "# inco: keep the artifacts byte for byte as on the tenant (no line-ending conversion)"
	// LineEndingsGuide is the documentation page about line endings.
	LineEndingsGuide = "https://itevia.github.io/inco/guides/windows/#line-endings"
)

// What EnsureGitAttributes did.
const (
	GitAttributesCreated   = "created"
	GitAttributesCompleted = "completed"
	GitAttributesPresent   = "present"
)

var (
	lineEndingPatterns   = []string{"packages/**", "/packages/**", "packages/**/*", "/packages/**/*", "*", "**"}
	lineEndingAttributes = []string{"-text", "binary"}
)

// HasLineEndingRule reports whether content, a .gitattributes file, turns off
// line-ending conversion for the files under packages/.
func HasLineEndingRule(content []byte) bool {
	for _, line := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || !slices.Contains(lineEndingPatterns, fields[0]) {
			continue
		}
		for _, attribute := range fields[1:] {
			if slices.Contains(lineEndingAttributes, attribute) {
				return true
			}
		}
	}
	return false
}

// EnsureGitAttributes makes sure the .gitattributes of dir holds the
// line-ending rule, keeping its other lines, and says what it did.
func EnsureGitAttributes(dir string) (string, error) {
	path := filepath.Join(dir, GitAttributesFile)
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return GitAttributesCreated, os.WriteFile(path, []byte(lineEndingComment+"\n"+LineEndingRule+"\n"), 0o644)
	}
	if err != nil {
		return "", err
	}
	if HasLineEndingRule(content) {
		return GitAttributesPresent, nil
	}
	eol := "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		eol = "\r\n"
	}
	if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
		content = append(content, eol...)
	}
	content = append(content, lineEndingComment+eol+LineEndingRule+eol...)
	return GitAttributesCompleted, os.WriteFile(path, content, 0o644)
}

// InGitRepository reports whether dir or one of its parents holds .git.
func InGitRepository(dir string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
