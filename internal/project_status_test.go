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

func TestCompareProject(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, packagesDir, "pkg", "a")
	writeFiles(t, dir, map[string]string{"s.groovy": "new"})
	client := &downloaderMock{
		contents: map[string][]byte{"a": buildZip(t, map[string]string{"s.groovy": "old"})},
		errors:   map[string]error{"b": ErrUnexpectedStatusCode},
	}
	writeFiles(t, filepath.Join(root, packagesDir, "pkg", "b"), map[string]string{"s.groovy": "new"})
	type visited struct {
		entry    EntryStatus
		contents ArtifactContents
	}
	var got []visited
	err := CompareProject(client, root, []Artifact{
		{ID: "a", Package: "pkg", Version: "1.0.3"},
		{ID: "b", Package: "pkg", Version: "active"},
		{ID: "missing", Package: "pkg", Version: "active"},
	}, func(entry EntryStatus, contents ArtifactContents) {
		got = append(got, visited{entry, contents})
	})
	require.NoError(t, err)
	require.Len(t, got, 3)

	require.Equal(t, StateDifferent, got[0].entry.State)
	require.Equal(t, StatusTarget{ID: "a", Version: "1.0.3", Dir: dir}, got[0].contents.Target)
	require.Equal(t, map[string][]byte{"s.groovy": []byte("new")}, got[0].contents.Local)
	require.Equal(t, map[string][]byte{"s.groovy": []byte("old")}, got[0].contents.Remote)

	require.Equal(t, StateError, got[1].entry.State)
	require.Equal(t, ArtifactContents{}, got[1].contents)
	require.Equal(t, StateMissing, got[2].entry.State)
	require.Equal(t, ArtifactContents{}, got[2].contents)

	t.Run("FailingRequestToken", func(t *testing.T) {
		called := false
		err := CompareProject(&downloaderMock{requestTokenError: ErrUnexpectedStatusCode}, root, []Artifact{{ID: "a", Package: "pkg", Version: "active"}},
			func(EntryStatus, ArtifactContents) { called = true })
		require.ErrorIs(t, err, ErrUnexpectedStatusCode)
		require.False(t, called)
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
