package internal

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"text/tabwriter"
)

// EntryState is the result of `inco status` for one entry of the manifest.
type EntryState string

const (
	StateIdentical EntryState = "IDENTICAL"
	StateDifferent EntryState = "DIFFERENT"
	StateMissing   EntryState = "MISSING"
	StateError     EntryState = "ERROR"
)

// EntryStatus is the comparison of the local folder Dir of Artifact with the
// tenant. Err is set when State is StateError.
type EntryStatus struct {
	Artifact Artifact
	Dir      string
	State    EntryState
	Err      error
	// LineEndingFiles is the number of files of a DIFFERENT entry that differ
	// only by line endings.
	LineEndingFiles int
}

// LineEndingFiles is the number of files of entries that differ only by line endings.
func LineEndingFiles(entries []EntryStatus) int {
	n := 0
	for _, entry := range entries {
		n += entry.LineEndingFiles
	}
	return n
}

// ProjectStatus authenticates once, then compares each artifact with the
// tenant at its version. The error is only returned when authentication fails;
// a failure on one artifact is reported in its EntryStatus.
func ProjectStatus(client IArtifactDownloader, rootDir string, artifacts []Artifact) ([]EntryStatus, error) {
	entries := make([]EntryStatus, 0, len(artifacts))
	err := CompareProject(client, rootDir, artifacts, func(entry EntryStatus, _ ArtifactContents) {
		entries = append(entries, entry)
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// CompareProject authenticates once, then compares each artifact with the
// tenant at its version and calls visit with the result, in order. The
// contents are only set for IDENTICAL and DIFFERENT entries. The error is only
// returned when authentication fails, and then visit is never called.
func CompareProject(client IArtifactDownloader, rootDir string, artifacts []Artifact, visit func(EntryStatus, ArtifactContents)) error {
	if err := client.RequestToken(); err != nil {
		return fmt.Errorf("RequestToken: %w", err)
	}
	for _, artifact := range artifacts {
		entry := EntryStatus{Artifact: artifact, Dir: ArtifactDir(rootDir, artifact)}
		var contents ArtifactContents
		entry.State, contents, entry.Err = compareEntry(client, entry.Dir, artifact)
		if entry.State == StateDifferent {
			entry.LineEndingFiles = len(contents.Status().LineEndingsOnly)
		}
		visit(entry, contents)
	}
	return nil
}

func compareEntry(client IArtifactDownloader, dir string, artifact Artifact) (EntryState, ArtifactContents, error) {
	if err := artifact.Validate(); err != nil {
		return StateError, ArtifactContents{}, err
	}
	// The local folder is read first, so that a missing folder costs no request.
	local, err := readLocalContent(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return StateMissing, ArtifactContents{}, nil
	}
	if err != nil {
		return StateError, ArtifactContents{}, err
	}
	target := StatusTarget{ID: artifact.ID, Version: artifact.Version, Dir: dir}
	remote, err := downloadContent(client, target)
	if err != nil {
		return StateError, ArtifactContents{}, err
	}
	contents := ArtifactContents{Target: target, Local: local, Remote: remote}
	if fingerprintContent(local) != fingerprintContent(remote) {
		return StateDifferent, contents, nil
	}
	return StateIdentical, contents, nil
}

// RenderProjectStatus writes one aligned line per entry: the state, the ID, the
// version, then the local folder, or the reason of an error.
func RenderProjectStatus(entries []EntryStatus, w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, entry := range entries {
		last := entry.Dir
		if entry.State == StateError {
			last = fmt.Sprint(entry.Err)
		}
		if n := entry.LineEndingFiles; n > 0 {
			last += fmt.Sprintf(" (%d %s only by line endings)", n, pluralForm(n, "file differs", "files differ"))
		}
		cells := []string{string(entry.State), entry.Artifact.ID, "(" + entry.Artifact.Version + ")", last}
		for i, cell := range cells {
			cells[i] = cellReplacer.Replace(cell)
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", cells[0], cells[1], cells[2], cells[3]); err != nil {
			return err
		}
	}
	return tw.Flush()
}

// ProjectStatusExit returns 2 if an entry is in error, otherwise 1 if an entry
// differs or is missing, otherwise 0.
func ProjectStatusExit(entries []EntryStatus) int {
	exit := 0
	for _, entry := range entries {
		switch entry.State {
		case StateError:
			return 2
		case StateDifferent, StateMissing:
			exit = 1
		}
	}
	return exit
}
