package internal

import (
	"bufio"
	"fmt"
	"io"
)

// ProjectDiff compares each artifact with the tenant at its version and writes
// the result as soon as the artifact is compared: the diff of a DIFFERENT
// artifact and a line for a MISSING one on stdout, a line for an ERROR on
// stderr, nothing for an IDENTICAL one. It returns the statuses; the error is
// only returned when authentication fails, and then nothing is written.
func ProjectDiff(client IArtifactDownloader, rootDir string, artifacts []Artifact, stdout, stderr io.Writer, colors bool) ([]EntryStatus, error) {
	out := bufio.NewWriter(stdout)
	entries := make([]EntryStatus, 0, len(artifacts))
	var writeErr error
	err := CompareProject(client, rootDir, artifacts, func(entry EntryStatus, contents ArtifactContents) {
		entries = append(entries, entry)
		if writeErr != nil {
			return
		}
		switch entry.State {
		case StateDifferent:
			RenderDiff(contents, out, colors)
		case StateMissing:
			fmt.Fprintf(out, "%s %s (%s) %s\n", StateMissing, entry.Artifact.ID, entry.Artifact.Version, entry.Dir)
		case StateError:
			_, writeErr = fmt.Fprintf(stderr, "%s %s (%s) %s\n", StateError, entry.Artifact.ID, entry.Artifact.Version, cellReplacer.Replace(fmt.Sprint(entry.Err)))
		}
		if writeErr == nil {
			writeErr = out.Flush()
		}
	})
	if err != nil {
		return nil, err
	}
	return entries, writeErr
}
