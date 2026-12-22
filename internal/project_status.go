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
}

// ProjectStatus authenticates once, then compares each artifact with the
// tenant at its version. The error is only returned when authentication fails;
// a failure on one artifact is reported in its EntryStatus.
func ProjectStatus(client IArtifactDownloader, rootDir string, artifacts []Artifact) ([]EntryStatus, error) {
	if err := client.RequestToken(); err != nil {
		return nil, fmt.Errorf("RequestToken: %w", err)
	}
	entries := make([]EntryStatus, 0, len(artifacts))
	for _, artifact := range artifacts {
		entry := EntryStatus{Artifact: artifact, Dir: ArtifactDir(rootDir, artifact)}
		entry.State, entry.Err = compareEntry(client, entry.Dir, artifact)
		entries = append(entries, entry)
	}
	return entries, nil
}

func compareEntry(client IArtifactDownloader, dir string, artifact Artifact) (EntryState, error) {
	if err := artifact.Validate(); err != nil {
		return StateError, err
	}
	// The local folder is read first, so that a missing folder costs no request.
	local, err := readLocalContent(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return StateMissing, nil
	}
	if err != nil {
		return StateError, err
	}
	remote, err := downloadContent(client, StatusTarget{ID: artifact.ID, Version: artifact.Version})
	if err != nil {
		return StateError, err
	}
	if fingerprintContent(local) != fingerprintContent(remote) {
		return StateDifferent, nil
	}
	return StateIdentical, nil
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
