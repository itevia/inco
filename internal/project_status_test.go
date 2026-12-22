package internal

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectStatus(t *testing.T) {
	tenant := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Mon Dec 21 09:05:01 CET 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	local := map[string]string{
		"META-INF/MANIFEST.MF":                     "Manifest-Version: 1.0",
		"src/main/resources/parameters.prop":       "#Fri Dec 18 17:19:48 UTC 2026\nkey=value\n",
		"src/main/resources/script/script1.groovy": "println 'hello'",
	}
	script := filepath.Join("src", "main", "resources", "script", "script1.groovy")

	t.Run("FailingRequestToken", func(t *testing.T) {
		client := &downloaderMock{requestTokenError: ErrUnexpectedStatusCode}
		entries, err := ProjectStatus(client, t.TempDir(), []Artifact{{ID: "a", Package: "p", Version: "active"}})
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.Nil(t, entries)
		require.Empty(t, client.downloaded)
	})

	t.Run("States", func(t *testing.T) {
		root := t.TempDir()
		dir := func(id string) string { return filepath.Join(root, packagesDir, "pkg", id) }
		writeFiles(t, dir("identical"), local)
		writeFiles(t, dir("different"), local)
		writeFiles(t, dir("different"), map[string]string{"src/main/resources/script/script1.groovy": "println 'edited'"})
		writeFiles(t, dir("notfound"), local)
		writeFiles(t, dir("garbage"), local)
		writeFiles(t, dir("pinned"), local)
		writeFiles(t, filepath.Join(root, packagesDir, "pkg"), map[string]string{"file": "not a folder"})
		client := &downloaderMock{
			contents: map[string][]byte{
				"identical": buildZip(t, tenant),
				"different": buildZip(t, tenant),
				"missing":   buildZip(t, tenant),
				"garbage":   []byte("garbage"),
				"pinned":    buildZip(t, tenant),
			},
			errors: map[string]error{"notfound": fmt.Errorf("%w: 404", ErrUnexpectedStatusCode)},
		}
		artifacts := []Artifact{
			{ID: "identical", Package: "pkg", Version: "active"},
			{ID: "different", Package: "pkg", Version: "active"},
			{ID: "missing", Package: "pkg", Version: "active"},
			{ID: "file", Package: "pkg", Version: "active"},
			{ID: "invalid", Package: "../outside", Version: "active"},
			{ID: "notfound", Package: "pkg", Version: "active"},
			{ID: "garbage", Package: "pkg", Version: "active"},
			{ID: "pinned", Package: "pkg", Version: "1.0.3"},
		}
		entries, err := ProjectStatus(client, root, artifacts)
		require.NoError(t, err)

		states := []EntryState{}
		for i, entry := range entries {
			require.Equal(t, artifacts[i], entry.Artifact)
			require.Equal(t, entry.State == StateError, entry.Err != nil, entry.Artifact.ID)
			states = append(states, entry.State)
		}
		require.Equal(t, []EntryState{
			StateIdentical, StateDifferent, StateMissing, StateError, StateError, StateError, StateError, StateIdentical,
		}, states)
		require.ErrorIs(t, entries[4].Err, ErrInvalidArtifact)
		require.ErrorIs(t, entries[5].Err, ErrUnexpectedStatusCode)
		require.Equal(t, dir("different"), entries[1].Dir)

		// Missing, unreadable and invalid entries are not downloaded.
		require.Equal(t, []string{"identical", "different", "notfound", "garbage", "pinned"}, client.downloaded)
		require.Equal(t, "1.0.3", client.versions[len(client.versions)-1])
		// Nothing local is changed.
		require.Equal(t, "println 'edited'", readFile(t, filepath.Join(dir("different"), script)))
		require.Equal(t, local["src/main/resources/parameters.prop"], readFile(t, filepath.Join(dir("identical"), "src", "main", "resources", "parameters.prop")))
		require.NoDirExists(t, dir("missing"))
	})
}

func TestRenderProjectStatus(t *testing.T) {
	entries := []EntryStatus{
		{Artifact: Artifact{ID: "A", Version: "active"}, Dir: "packages/P/A", State: StateIdentical},
		{Artifact: Artifact{ID: "Longer_B", Version: "active"}, Dir: "packages/P/Longer_B", State: StateDifferent},
		{Artifact: Artifact{ID: "C", Version: "active"}, Dir: "packages/P/C", State: StateMissing},
		{Artifact: Artifact{ID: "D", Version: "1.0.3"}, Dir: "packages/P/D", State: StateError, Err: errors.New("download: 404\nnot found")},
	}
	var out bytes.Buffer
	require.NoError(t, RenderProjectStatus(entries, &out))
	require.Equal(t, ""+
		"IDENTICAL  A         (active)  packages/P/A\n"+
		"DIFFERENT  Longer_B  (active)  packages/P/Longer_B\n"+
		"MISSING    C         (active)  packages/P/C\n"+
		"ERROR      D         (1.0.3)   download: 404 not found\n", out.String())

	out.Reset()
	require.NoError(t, RenderProjectStatus(nil, &out))
	require.Empty(t, out.String())
}

func TestProjectStatusExit(t *testing.T) {
	entries := func(states ...EntryState) []EntryStatus {
		out := []EntryStatus{}
		for _, state := range states {
			out = append(out, EntryStatus{State: state})
		}
		return out
	}
	require.Equal(t, 0, ProjectStatusExit(nil))
	require.Equal(t, 0, ProjectStatusExit(entries(StateIdentical, StateIdentical)))
	require.Equal(t, 1, ProjectStatusExit(entries(StateIdentical, StateDifferent)))
	require.Equal(t, 1, ProjectStatusExit(entries(StateMissing)))
	require.Equal(t, 2, ProjectStatusExit(entries(StateDifferent, StateError)))
	require.Equal(t, 2, ProjectStatusExit(entries(StateError, StateDifferent)))
}
