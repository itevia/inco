package internal

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderDiff(t *testing.T) {
	render := func(remote, local map[string]string, colors bool) string {
		contents := ArtifactContents{
			Target: StatusTarget{ID: "MyIflow", Version: "active", Dir: "dir"},
			Local:  map[string][]byte{},
			Remote: map[string][]byte{},
		}
		for path, data := range remote {
			contents.Remote[path] = []byte(data)
		}
		for path, data := range local {
			contents.Local[path] = []byte(data)
		}
		var out bytes.Buffer
		RenderDiff(contents, &out, colors)
		return out.String()
	}
	const heading = "DIFFERENT MyIflow (active) dir\n"

	for name, tc := range map[string]struct {
		remote, local map[string]string
		expected      string
	}{
		"identical": {map[string]string{"a": "a\n"}, map[string]string{"a": "a\n"}, ""},
		"modified, 3 lines of context": {
			map[string]string{"s/a.groovy": "1\n2\n3\n4\nold\n6\n7\n8\n9\n"},
			map[string]string{"s/a.groovy": "1\n2\n3\n4\nnew\n6\n7\n8\n9\n"},
			heading + "modified     s/a.groovy\n--- tenant/s/a.groovy\n+++ local/s/a.groovy\n@@ -2,7 +2,7 @@\n 2\n 3\n 4\n-old\n+new\n 6\n 7\n 8\n",
		},
		"groups in order": {
			map[string]string{"c": "c\n", "z": "1\n"},
			map[string]string{"b": "b\n", "z": "2\n"},
			heading +
				"modified     z\n--- tenant/z\n+++ local/z\n@@ -1 +1 @@\n-1\n+2\n" +
				"local only   b\n--- /dev/null\n+++ local/b\n@@ -0,0 +1 @@\n+b\n" +
				"remote only  c\n--- tenant/c\n+++ /dev/null\n@@ -1 +0,0 @@\n-c\n",
		},
		"empty file":     {nil, map[string]string{"empty": ""}, heading + "local only   empty\n"},
		"binary":         {map[string]string{"t.jar": "PK\x00secret"}, map[string]string{"t.jar": "text"}, heading + "modified     t.jar\nBinary files differ\n"},
		"binary, added":  {nil, map[string]string{"t.jar": "PK\x00"}, heading + "local only   t.jar\nBinary files differ\n"},
		"line endings":   {map[string]string{"a": "x\r\n"}, map[string]string{"a": "x\n"}, heading + "modified     a (line endings only)\n--- tenant/a\n+++ local/a\n@@ -1 +1 @@\n-x\r\n+x\n"},
		"final new line": {map[string]string{"a": "x\n"}, map[string]string{"a": "x"}, heading + "modified     a\n--- tenant/a\n+++ local/a\n@@ -1 +1 @@\n-x\n+x\n\\ No newline at end of file\n"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.expected, render(tc.remote, tc.local, false))
		})
	}

	t.Run("colors", func(t *testing.T) {
		remote, local := map[string]string{"a": "old\n"}, map[string]string{"a": "new\n"}
		require.NotContains(t, render(remote, local, false), "\x1b")
		colored := render(remote, local, true)
		require.Contains(t, colored, "\x1b[31m-old")
		require.Contains(t, colored, "\x1b[32m+new")
	})
}

func TestRenderDiffTimestamp(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"parameters.prop": "#Fri Dec 18 17:19:48 UTC 2026\nkey=new\n"})
	client := &downloaderMock{contents: map[string][]byte{"MyIflow": buildZip(t, map[string]string{"parameters.prop": "#Mon Dec 21 09:05:01 UTC 2026\nkey=old\n"})}}
	contents, err := LoadArtifact(client, StatusTarget{ID: "MyIflow", Version: "active", Dir: dir})
	require.NoError(t, err)
	var out bytes.Buffer
	RenderDiff(contents, &out, false)
	require.Equal(t, "DIFFERENT MyIflow (active) "+dir+"\nmodified     parameters.prop\n--- tenant/parameters.prop\n+++ local/parameters.prop\n@@ -1 +1 @@\n-key=old\n+key=new\n", out.String())
}
