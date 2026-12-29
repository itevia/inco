package internal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

// ErrNoBackup is returned when the iFlow has no backup to restore.
var ErrNoBackup = errors.New("no backup")

// RevertOptions are the settings of inco artifacts revert.
type RevertOptions struct {
	Profile, ID string
	// Backup is the date stamp of the backup to restore; empty for the most recent.
	Backup string
	Deploy bool
	// BackupDir is the root of the backups: <BackupDir>/<Profile>/<ID>/.
	BackupDir string
	Timeout   time.Duration
	Now       func() time.Time
}

// Dir is the folder of the backups of the iFlow for the profile.
func (o RevertOptions) Dir() string {
	return filepath.Join(o.BackupDir, o.Profile, o.ID)
}

// BackupEntry is one backup of an iFlow. Problem is set when the backup
// cannot be restored.
type BackupEntry struct {
	Stamp   string
	Base    string // path without extension
	Record  backupRecord
	Problem string
}

// replacedBy names what replaced the backup: the source profile, or a revert.
func (e BackupEntry) replacedBy() string {
	if e.Record.Operation == backupOperationRevert {
		return "revert"
	}
	return e.Record.PromotedFrom
}

// ListBackups returns the backups of the iFlow id in dir, most recent first.
// A missing folder has no backups.
func ListBackups(dir, id string) ([]BackupEntry, error) {
	zips, err := filepath.Glob(filepath.Join(dir, "*.zip"))
	if err != nil {
		return nil, err
	}
	entries := make([]BackupEntry, 0, len(zips))
	for _, path := range zips {
		base := strings.TrimSuffix(path, ".zip")
		name := filepath.Base(base)
		entry := BackupEntry{Stamp: name[strings.LastIndex(name, "-")+1:], Base: base}
		data, err := os.ReadFile(base + ".json")
		switch {
		case err != nil:
			entry.Problem = "no readable .json file"
		case json.Unmarshal(data, &entry.Record) != nil:
			entry.Problem = "invalid .json file"
		case entry.Record.Artifact != id:
			entry.Problem = fmt.Sprintf("its .json file names iFlow %q", entry.Record.Artifact)
		case entry.Record.Version == "":
			entry.Problem = "its .json file has no version"
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b BackupEntry) int { return strings.Compare(b.Stamp, a.Stamp) })
	return entries, nil
}

// RenderBackups prints the backups as a table.
func RenderBackups(entries []BackupEntry, w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tVERSION\tREPLACED BY\tBY")
	for _, e := range entries {
		if e.Problem != "" {
			fmt.Fprintf(tw, "%s\t?\t?\t(cannot be restored: %s)\n", e.Stamp, e.Problem)
			continue
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Stamp, e.Record.Version, e.Record.ReplacedBy, e.replacedBy())
	}
	return tw.Flush()
}

// RevertBackup is the backup chosen for a revert, read from disk.
type RevertBackup struct {
	Entry       BackupEntry
	Content     []byte
	Fingerprint string
}

// SelectBackup chooses the backup to restore, without any request: the most
// recent one, or the one dated opts.Backup.
func SelectBackup(opts RevertOptions) (RevertBackup, error) {
	if err := ValidatePromoteTargetPath(opts.Profile, []string{opts.ID}); err != nil {
		return RevertBackup{}, err
	}
	dir := opts.Dir()
	entries, err := ListBackups(dir, opts.ID)
	if err != nil {
		return RevertBackup{}, err
	}
	if len(entries) == 0 {
		return RevertBackup{}, fmt.Errorf("%w of %s for profile %s in %s", ErrNoBackup, opts.ID, opts.Profile, dir)
	}
	entry := entries[0]
	if opts.Backup != "" {
		i := slices.IndexFunc(entries, func(e BackupEntry) bool { return e.Stamp == opts.Backup })
		if i < 0 {
			return RevertBackup{}, fmt.Errorf("%w of %s dated %s for profile %s: see inco artifacts revert %s --list",
				ErrNoBackup, opts.ID, opts.Backup, opts.Profile, opts.ID)
		}
		entry = entries[i]
	}
	if entry.Problem != "" {
		return RevertBackup{}, fmt.Errorf("backup %s.zip cannot be restored: %s", entry.Base, entry.Problem)
	}
	content, err := os.ReadFile(entry.Base + ".zip")
	if err != nil {
		return RevertBackup{}, err
	}
	fingerprint, err := promoteFingerprint(content)
	if err != nil {
		return RevertBackup{}, fmt.Errorf("backup %s.zip: %w", entry.Base, err)
	}
	return RevertBackup{Entry: entry, Content: content, Fingerprint: fingerprint}, nil
}

// RevertPlan is the state read on the tenant before the confirmation.
type RevertPlan struct {
	Backup             RevertBackup
	Current            DesigntimeInfo
	CurrentContent     []byte
	CurrentFingerprint string
	Runtime            RuntimeArtifact
	Deployed           bool
	// AlreadyRestored is true when the tenant already holds the backup content.
	AlreadyRestored bool
}

// PrepareRevert reads the iFlow on the tenant. It changes nothing.
func PrepareRevert(target IPromoteTarget, backup RevertBackup, opts RevertOptions) (RevertPlan, error) {
	if err := target.RequestToken(); err != nil {
		return RevertPlan{}, fmt.Errorf("connecting to %s: %w", opts.Profile, err)
	}
	if err := target.FetchCSRFToken(); err != nil {
		return RevertPlan{}, fmt.Errorf("connecting to %s: %w", opts.Profile, err)
	}
	plan := RevertPlan{Backup: backup}
	var found bool
	var err error
	if plan.Current, found, err = target.DesigntimeArtifact(opts.ID, activeVersion); err != nil {
		return RevertPlan{}, fmt.Errorf("reading %s on %s: %w", opts.ID, opts.Profile, err)
	}
	if !found {
		return RevertPlan{}, fmt.Errorf("%s not found on %s", opts.ID, opts.Profile)
	}
	if plan.Runtime, plan.Deployed, err = target.RuntimeArtifact(opts.ID); err != nil {
		return RevertPlan{}, fmt.Errorf("reading the runtime state of %s on %s: %w", opts.ID, opts.Profile, err)
	}
	if plan.CurrentContent, err = target.DownloadArtifact(Artifact{ID: opts.ID, Version: activeVersion}); err != nil {
		return RevertPlan{}, fmt.Errorf("downloading %s from %s: %w", opts.ID, opts.Profile, err)
	}
	if plan.CurrentFingerprint, err = promoteFingerprint(plan.CurrentContent); err != nil {
		return RevertPlan{}, fmt.Errorf("reading the content of %s on %s: %w", opts.ID, opts.Profile, err)
	}
	plan.AlreadyRestored = plan.CurrentFingerprint == backup.Fingerprint
	return plan, nil
}

// AlreadyRestoredMessage is the line printed when there is nothing to restore.
func (p RevertPlan) AlreadyRestoredMessage(opts RevertOptions) string {
	return fmt.Sprintf("%s is already at backup %s (%s) on %s: nothing to restore",
		opts.ID, p.Backup.Entry.Record.Version, p.Backup.Entry.Stamp, opts.Profile)
}

// Summary describes what the revert will replace, for the confirmation.
func (p RevertPlan) Summary(opts RevertOptions) string {
	deployed := "not deployed"
	if p.Deployed {
		deployed = "deployed " + p.Runtime.Version
	}
	record := p.Backup.Entry.Record
	origin := "promoted from " + record.PromotedFrom
	if record.Operation == backupOperationRevert {
		origin = "by a revert"
	}
	deploy := "It is not deployed unless --deploy is given."
	if opts.Deploy {
		deploy = "It is deployed after the restore."
	}
	return fmt.Sprintf("%s on %s: current version %s (%s)\n"+
		"Restore backup %s of %s (replaced by %s, %s).\n"+
		"Parameters on %s are kept. %s\n",
		opts.ID, opts.Profile, p.Current.Version, deployed,
		record.Version, p.Backup.Entry.Stamp, record.ReplacedBy, origin,
		opts.Profile, deploy)
}

// ApplyRevert restores the backup of plan on the tenant and returns the line
// to print. On failure after the upload, the error says what was done.
func ApplyRevert(target IPromoteTarget, plan RevertPlan, opts RevertOptions) (string, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	id, profile, dir := opts.ID, opts.Profile, opts.Dir()
	backup := plan.Backup.Entry.Record

	again, found, err := target.DesigntimeArtifact(id, activeVersion)
	if err != nil {
		return "", fmt.Errorf("reading %s on %s: %w", id, profile, err)
	}
	if !found || again.Version != plan.Current.Version || !again.ModifiedAt.Equal(plan.Current.ModifiedAt) {
		return "", fmt.Errorf("%s changed on %s while waiting for the confirmation; run it again", id, profile)
	}
	before, err := target.ListConfigurations(id, activeVersion)
	if err != nil {
		return "", fmt.Errorf("reading the parameters of %s on %s: %w", id, profile, err)
	}
	date := opts.Now().UTC()
	base, err := writeBackup(dir, plan.CurrentContent, backupRecord{
		Artifact: id, Package: plan.Current.PackageID, Version: plan.Current.Version,
		ReplacedBy: backup.Version, Date: date.Format(time.RFC3339), Operation: backupOperationRevert,
	}, date)
	if err != nil {
		return "", fmt.Errorf("backup of %s %s, nothing changed on %s: %w", id, plan.Current.Version, profile, err)
	}

	if err := target.UploadArtifact(Artifact{ID: id, Version: activeVersion}, plan.Current.Name, plan.Backup.Content); err != nil {
		return "", fmt.Errorf("uploading to %s: %w; the previous content is in %s.zip", profile, err, base)
	}
	if keys, err := restoreParameters(target, id, before); err != nil {
		file := base + ".parameters.json"
		if werr := writePrivateJSON(file, before); werr != nil {
			file = "(not written: " + werr.Error() + ")"
		}
		return "", fmt.Errorf("%s restored on %s, but writing back the parameters %s failed: %w; check them on %s before deploying it, their previous values are in %s",
			backup.Version, profile, strings.Join(keys, ", "), err, profile, file)
	}

	restored, found, err := target.DesigntimeArtifact(id, activeVersion)
	if err == nil && !found {
		err = errors.New("not found")
	}
	if err != nil {
		return "", fmt.Errorf("restored on %s, but reading it again failed: %w; check its version there", profile, err)
	}
	if restored.Version != backup.Version {
		return "", fmt.Errorf("restored on %s, but %s shows version %s instead of %s; the previous content is in %s.zip",
			profile, profile, restored.Version, backup.Version, base)
	}
	content, err := target.DownloadArtifact(Artifact{ID: id, Version: activeVersion})
	if err != nil {
		return "", fmt.Errorf("restored on %s, but downloading it again failed: %w", profile, err)
	}
	fingerprint, err := promoteFingerprint(content)
	if err != nil {
		return "", fmt.Errorf("restored on %s, but reading its content again failed: %w", profile, err)
	}
	if fingerprint != plan.Backup.Fingerprint {
		return "", fmt.Errorf("restored on %s, but its content there differs from the backup; the previous content is in %s.zip", profile, base)
	}

	message := fmt.Sprintf("%s restored %s (was %s) on %s", id, backup.Version, plan.Current.Version, profile)
	message += recordRevert(dir, id, plan, fingerprint, date)
	if !opts.Deploy {
		if plan.Deployed {
			return message + fmt.Sprintf("\nNot deployed: %s still runs %s. Deploy it, or revert with --deploy.", profile, plan.Runtime.Version), nil
		}
		return message + "\nNot deployed.", nil
	}
	if err := deployStarted(target, id, opts.Timeout); err != nil {
		return "", fmt.Errorf("%s, but its deployment failed: %w", message, err)
	}
	runtime, deployed, err := target.RuntimeArtifact(id)
	if err == nil && !deployed {
		err = errors.New("not deployed")
	}
	if err != nil {
		return "", fmt.Errorf("%s, but reading its runtime state failed: %w", message, err)
	}
	if runtime.Version != backup.Version {
		return "", fmt.Errorf("%s, but %s runs version %s instead of %s", message, profile, runtime.Version, backup.Version)
	}
	return message + ", deployed " + runtime.Version, nil
}

// recordRevert writes last-promoted.json after a revert: the target now holds
// the backup content, and the content it replaced is kept as reverted. It
// returns a warning to add to the message, or "".
func recordRevert(dir, id string, plan RevertPlan, fingerprint string, date time.Time) string {
	reverted := revertedContent{Version: plan.Current.Version, Fingerprint: plan.CurrentFingerprint, Date: date.Format(time.RFC3339)}
	previous, recorded, err := readLastPromoted(dir)
	if err == nil && recorded && previous.SourceFingerprint != "" && previous.Fingerprint == plan.CurrentFingerprint {
		// The target still held what inco promoted: a promotion would send that.
		reverted.Fingerprint = previous.SourceFingerprint
	}
	record := lastPromoted{
		Artifact: id, Version: plan.Backup.Entry.Record.Version,
		Fingerprint: fingerprint, SourceFingerprint: plan.Backup.Fingerprint,
		Date: date.Format(time.RFC3339), Reverted: &reverted,
	}
	if err := writeLastPromoted(dir, record); err != nil {
		return fmt.Sprintf(" (warning: %s not written: %v)", lastPromotedFile, err)
	}
	return ""
}
