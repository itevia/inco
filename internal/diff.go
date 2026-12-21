package internal

import (
	"bytes"
	"fmt"
	"io"

	"znkr.io/diff/textdiff"
)

// RenderDiff prints the differences of contents, from the tenant ("-") to the
// local folder ("+"): a line for the artifact, then for each differing file a
// line with its group and path, and its unified diff. It prints nothing when
// both sides are identical.
func RenderDiff(contents ArtifactContents, w io.Writer, colors bool) {
	status := contents.Status()
	if status.Identical() {
		return
	}
	fmt.Fprintf(w, "DIFFERENT %s (%s) %s\n", status.Target.ID, status.Target.Version, status.Target.Dir)
	for _, group := range status.groups() {
		for _, path := range group.paths {
			fmt.Fprintf(w, "%-11s  %s\n", group.label, path)
			w.Write(diffFile(contents, path, colors))
		}
	}
}

// diffFile returns the unified diff of one file, which may be missing on one side.
func diffFile(contents ArtifactContents, path string, colors bool) []byte {
	remote, onTenant := contents.Remote[path]
	local, onLocal := contents.Local[path]
	if isBinary(remote) || isBinary(local) {
		return []byte("Binary files differ\n")
	}
	from, to := "/dev/null", "/dev/null"
	if onTenant {
		from = "tenant/" + path
	}
	if onLocal {
		to = "local/" + path
	}
	options := []textdiff.Option{textdiff.UnifiedHeader(from, to), textdiff.IndentHeuristic()}
	if colors {
		options = append(options, textdiff.TerminalColors())
	}
	return textdiff.Unified(remote, local, options...)
}

func isBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}
