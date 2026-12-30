package internal

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHasLineEndingRule(t *testing.T) {
	for content, want := range map[string]bool{
		"":                                false,
		"packages/** -text\n":             true,
		"/packages/** -text":              true,
		"packages/**/* binary\n":          true,
		"* -text\n":                       true,
		"** binary\r\n":                   true,
		"*.png binary\npackages/** -text": true,
		"# packages/** -text\n":           false,
		"packages/** text\n":              false,
		"packages/** eol=lf\n":            false,
		"src/** -text\n":                  false,
		"packages/** diff=groovy -text\n": true,
		"  packages/**   -text  \n":       true,
		"packages/X/** -text\n":           false,
		"*.groovy -text\n":                false,
	} {
		require.Equal(t, want, HasLineEndingRule([]byte(content)), "content %q", content)
	}
}

func TestEnsureGitAttributes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, GitAttributesFile)
	done, err := EnsureGitAttributes(dir)
	require.NoError(t, err)
	require.Equal(t, GitAttributesCreated, done)
	content := mustRead(t, path)
	require.True(t, HasLineEndingRule(content))
	require.Contains(t, string(content), "packages/** -text\n")
	require.Contains(t, string(content), "# inco:")

	done, err = EnsureGitAttributes(dir)
	require.NoError(t, err)
	require.Equal(t, GitAttributesPresent, done)
	require.Equal(t, content, mustRead(t, path), "unchanged")

	// Existing lines are kept, the rule is appended; a missing final newline is added.
	require.NoError(t, os.WriteFile(path, []byte("*.png binary"), 0o644))
	done, err = EnsureGitAttributes(dir)
	require.NoError(t, err)
	require.Equal(t, GitAttributesCompleted, done)
	require.Regexp(t, `^\*\.png binary\n# inco:[^\n]*\npackages/\*\* -text\n$`, string(mustRead(t, path)))

	// A CRLF file is completed with CRLF.
	require.NoError(t, os.WriteFile(path, []byte("*.png binary\r\n"), 0o644))
	_, err = EnsureGitAttributes(dir)
	require.NoError(t, err)
	require.Regexp(t, `^\*\.png binary\r\n# inco:[^\r\n]*\r\npackages/\*\* -text\r\n$`, string(mustRead(t, path)))
}

func TestInGitRepository(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	require.NoError(t, os.MkdirAll(nested, 0o755))
	require.False(t, InGitRepository(nested))
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o755))
	require.True(t, InGitRepository(nested))
	require.True(t, InGitRepository(root))

	// A worktree or submodule has a .git file.
	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(other, ".git"), []byte("gitdir: ../x\n"), 0o644))
	require.True(t, InGitRepository(other))
}

func TestCheckLineEndingRule(t *testing.T) {
	dir := t.TempDir()
	_, ok := CheckLineEndingRule(dir)
	require.False(t, ok, "outside a git repository")

	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o755))
	finding, ok := CheckLineEndingRule(dir)
	require.True(t, ok)
	require.True(t, finding.Warning)
	require.Equal(t, GitAttributesFile, finding.File)
	require.Contains(t, finding.Message, `1. add the line "packages/** -text" to .gitattributes, 2. run inco pull again`)

	require.NoError(t, os.WriteFile(filepath.Join(dir, GitAttributesFile), []byte("src/** -text\n"), 0o644))
	_, ok = CheckLineEndingRule(dir)
	require.True(t, ok, "a rule for another folder")

	require.NoError(t, os.WriteFile(filepath.Join(dir, GitAttributesFile), []byte("packages/** -text\n"), 0o644))
	_, ok = CheckLineEndingRule(dir)
	require.False(t, ok)

	// Rendered after the manifest findings, counted as a warning, still valid.
	validation := ValidateManifest([]byte("artifacts: []\n"))
	require.NoError(t, os.Remove(filepath.Join(dir, GitAttributesFile)))
	finding, _ = CheckLineEndingRule(dir)
	validation.Findings = append(validation.Findings, finding)
	out := &bytes.Buffer{}
	require.NoError(t, RenderValidation(validation, "inco.yaml", out))
	require.Regexp(t, `^warning: \.gitattributes: git may convert .*\ninco\.yaml is valid: 0 artifacts, 1 warning\n$`, out.String())
	require.Zero(t, validation.Errors())
}
