package internal

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLineEndingsOnly(t *testing.T) {
	contents := ArtifactContents{
		Target: StatusTarget{ID: "X", Version: "active", Dir: "dir"},
		Local:  map[string][]byte{"crlf": []byte("a\r\nb\r\n"), "real": []byte("a\r\nc\r\n"), "same": []byte("s\n"), "mixed": []byte("a\r\nb\n")},
		Remote: map[string][]byte{"crlf": []byte("a\nb\n"), "real": []byte("a\nb\n"), "same": []byte("s\n"), "mixed": []byte("a\nb\n")},
	}
	status := contents.Status()
	require.Equal(t, []string{"crlf", "mixed", "real"}, status.Modified)
	require.Equal(t, map[string]bool{"crlf": true, "mixed": true}, status.LineEndingsOnly)

	out := &bytes.Buffer{}
	RenderStatus(status, out)
	require.Contains(t, out.String(), "  modified     crlf (line endings only)\n")
	require.Contains(t, out.String(), "  modified     real\n")

	out.Reset()
	require.Equal(t, 2, RenderDiff(contents, out, false))
	require.Contains(t, out.String(), "modified     crlf (line endings only)\n--- tenant/crlf")
	require.Contains(t, out.String(), "modified     real\n--- tenant/real")

	require.Equal(t, "", LineEndingNote(0))
	require.Equal(t, "note: 1 file differs only by line endings: git may have converted them, see "+LineEndingsGuide, LineEndingNote(1))
	require.Contains(t, LineEndingNote(2), "note: 2 files differ only by line endings")
}

func TestProjectLineEndings(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, filepath.Join(root, packagesDir, "pkg", "X"), map[string]string{"a": "1\r\n", "b": "2\r\n", "c": "3\r\n"})
	writeFiles(t, filepath.Join(root, packagesDir, "pkg", "Y"), map[string]string{"a": "changed\n"})
	tenant := buildZip(t, map[string]string{"a": "1\n", "b": "2\n", "c": "3\n"})
	client := &downloaderMock{contents: map[string][]byte{"X": tenant, "Y": buildZip(t, map[string]string{"a": "1\n"})}}
	artifacts := []Artifact{{ID: "X", Package: "pkg", Version: "active"}, {ID: "Y", Package: "pkg", Version: "active"}}

	entries, err := ProjectStatus(client, root, artifacts)
	require.NoError(t, err)
	require.Equal(t, StateDifferent, entries[0].State)
	require.Equal(t, 3, entries[0].LineEndingFiles)
	require.Equal(t, 0, entries[1].LineEndingFiles)
	require.Equal(t, 3, LineEndingFiles(entries))
	require.Equal(t, 1, ProjectStatusExit(entries), "the exit status does not change")
	out := &bytes.Buffer{}
	require.NoError(t, RenderProjectStatus(entries, out))
	require.Regexp(t, `DIFFERENT\s+X\s+\(active\)\s+\S+ \(3 files differ only by line endings\)\n`, out.String())
	require.NotContains(t, out.String(), "Y (active) "+filepath.Join(root, packagesDir, "pkg", "Y")+" (")

	var stdout, stderr bytes.Buffer
	entries, err = ProjectDiff(client, root, artifacts, &stdout, &stderr, false)
	require.NoError(t, err)
	require.Equal(t, 3, LineEndingFiles(entries))
	require.Contains(t, stdout.String(), "modified     a (line endings only)\n")
	require.Empty(t, stderr.String(), "the note is printed once by the command")
}
