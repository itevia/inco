package internal

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectDiff(t *testing.T) {
	tenant := map[string]string{
		"META-INF/MANIFEST.MF":               "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop": "#Mon Dec 21 09:05:01 CET 2026\nkey=value\n",
		"a.groovy":                           "line1\nold\nline3\n",
	}
	local := map[string]string{
		"META-INF/MANIFEST.MF":               "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop": "#Fri Dec 18 17:19:48 UTC 2026\nkey=value\n",
		"a.groovy":                           "line1\nold\nline3\n",
	}

	t.Run("MixedProject", func(t *testing.T) {
		root := t.TempDir()
		dir := func(id string) string { return filepath.Join(root, packagesDir, "pkg", id) }
		writeFiles(t, dir("A"), local)
		writeFiles(t, dir("B"), local)
		writeFiles(t, dir("B"), map[string]string{"a.groovy": "line1\nnew\nline3\n"})
		writeFiles(t, dir("D"), local)
		writeFiles(t, dir("E"), local)
		writeFiles(t, dir("E"), map[string]string{"a.groovy": "changed\n"})
		client := &downloaderMock{
			contents: map[string][]byte{"A": buildZip(t, tenant), "B": buildZip(t, tenant), "C": buildZip(t, tenant), "E": buildZip(t, tenant)},
			errors:   map[string]error{"D": fmt.Errorf("%w: 404\nnot found", ErrUnexpectedStatusCode)},
		}
		artifacts := []Artifact{
			{ID: "A", Package: "pkg", Version: "active"},
			{ID: "B", Package: "pkg", Version: "active"},
			{ID: "C", Package: "pkg", Version: "active"},
			{ID: "D", Package: "pkg", Version: "1.0.3"},
			{ID: "E", Package: "pkg", Version: "active"},
		}
		var stdout, stderr bytes.Buffer
		entries, err := ProjectDiff(client, root, artifacts, &stdout, &stderr, false)
		require.NoError(t, err)
		require.Equal(t, 2, ProjectStatusExit(entries))
		require.Equal(t, []string{"A", "B", "D", "E"}, client.downloaded)

		// Each differing entry prints exactly what inco artifacts diff prints.
		expected := func(id string) string {
			var out bytes.Buffer
			contents, err := readLocalContent(dir(id))
			require.NoError(t, err)
			remote, err := readArchive(buildZip(t, tenant))
			require.NoError(t, err)
			RenderDiff(ArtifactContents{Target: StatusTarget{ID: id, Version: "active", Dir: dir(id)}, Local: contents, Remote: remote}, &out, false)
			return out.String()
		}
		require.Equal(t, expected("B")+"MISSING C (active) "+dir("C")+"\n"+expected("E"), stdout.String())
		require.Contains(t, stdout.String(), "-old\n+new\n")
		require.NotContains(t, stdout.String(), "\x1b[")
		require.Equal(t, "ERROR D (1.0.3) download of D (1.0.3): unexpected status code: 404 not found\n", stderr.String())
		require.Equal(t, "line1\nnew\nline3\n", readFile(t, filepath.Join(dir("B"), "a.groovy")))
	})

	t.Run("AllIdentical", func(t *testing.T) {
		root := t.TempDir()
		writeFiles(t, filepath.Join(root, packagesDir, "pkg", "A"), local)
		client := &downloaderMock{contents: map[string][]byte{"A": buildZip(t, tenant)}}
		var stdout, stderr bytes.Buffer
		entries, err := ProjectDiff(client, root, []Artifact{{ID: "A", Package: "pkg", Version: "active"}}, &stdout, &stderr, false)
		require.NoError(t, err)
		require.Equal(t, 0, ProjectStatusExit(entries))
		require.Empty(t, stdout.String())
		require.Empty(t, stderr.String())
	})

	t.Run("Colors", func(t *testing.T) {
		root := t.TempDir()
		writeFiles(t, filepath.Join(root, packagesDir, "pkg", "A"), map[string]string{"a.groovy": "new\n"})
		client := &downloaderMock{contents: map[string][]byte{"A": buildZip(t, map[string]string{"a.groovy": "old\n"})}}
		var stdout, stderr bytes.Buffer
		_, err := ProjectDiff(client, root, []Artifact{{ID: "A", Package: "pkg", Version: "active"}}, &stdout, &stderr, true)
		require.NoError(t, err)
		require.Contains(t, stdout.String(), "\x1b[")
	})

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &downloaderMock{requestTokenError: ErrUnexpectedStatusCode}
		var stdout, stderr bytes.Buffer
		entries, err := ProjectDiff(client, t.TempDir(), []Artifact{{ID: "A", Package: "pkg", Version: "active"}}, &stdout, &stderr, false)
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Nil(t, entries)
		require.Empty(t, stdout.String())
		require.Empty(t, stderr.String())
		require.Empty(t, client.downloaded)
	})
}
