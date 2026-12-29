package internal

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// revertSetup promotes X 1.0.7 from dev to qua, where X was 1.0.6, so that
// qua has one backup of X: 1.0.6.
func revertSetup(t *testing.T) (*promoteTenant, *promoteTenant, PromoteOptions, RevertOptions) {
	t.Helper()
	dev, qua, opts := promoteSetup(t)
	_, out, err := promote(t, dev, qua, opts, "X")
	require.NoError(t, err, out)
	ropts := RevertOptions{Profile: "qua", ID: "X", BackupDir: opts.BackupDir, Timeout: time.Second, Now: opts.Now}
	qua.calls = nil
	return dev, qua, opts, ropts
}

// revert runs the three steps of a confirmed revert.
func revert(t *testing.T, target IPromoteTarget, opts RevertOptions) (RevertPlan, string, error) {
	t.Helper()
	backup, err := SelectBackup(opts)
	if err != nil {
		return RevertPlan{}, "", err
	}
	plan, err := PrepareRevert(target, backup, opts)
	if err != nil {
		return plan, "", err
	}
	if plan.AlreadyRestored {
		return plan, plan.AlreadyRestoredMessage(opts), nil
	}
	line, err := ApplyRevert(target, plan, opts)
	return plan, line, err
}

func writeTestBackup(t *testing.T, dir, id, version, from string, date time.Time) {
	t.Helper()
	_, err := writeBackup(dir, buildZip(t, map[string]string{"a.txt": version}), backupRecord{
		Artifact: id, Version: version, ReplacedBy: "9.9.9", PromotedFrom: from, Date: date.Format(time.RFC3339)}, date)
	require.NoError(t, err)
}

func TestListBackups(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "qua", "X")
	entries, err := ListBackups(dir, "X")
	require.NoError(t, err)
	require.Empty(t, entries, "a missing folder has no backups")

	d1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	writeTestBackup(t, dir, "X", "1.0.5", "dev", d1)
	writeTestBackup(t, dir, "X", "1.0.6", "dev", d1.AddDate(0, 0, 19))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "1.0.4-20261101T090000Z.zip"), []byte("zip"), 0o600))
	writeTestBackup(t, dir, "Y", "1.0.3", "dev", d1.AddDate(0, -2, 0))

	entries, err = ListBackups(dir, "X")
	require.NoError(t, err)
	require.Len(t, entries, 4)
	require.Equal(t, []string{"20261220T090000Z", "20261201T090000Z", "20261101T090000Z", "20261001T090000Z"},
		[]string{entries[0].Stamp, entries[1].Stamp, entries[2].Stamp, entries[3].Stamp})
	require.Empty(t, entries[0].Problem)
	require.Equal(t, "no readable .json file", entries[2].Problem)
	require.Equal(t, `its .json file names iFlow "Y"`, entries[3].Problem)

	out := &bytes.Buffer{}
	require.NoError(t, RenderBackups(entries, out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 5)
	require.Regexp(t, `^DATE\s+VERSION\s+REPLACED BY\s+BY$`, lines[0])
	require.Regexp(t, `^20261220T090000Z\s+1\.0\.6\s+9\.9\.9\s+dev$`, lines[1])
	require.Contains(t, lines[3], "(cannot be restored: no readable .json file)")
}

func TestSelectBackup(t *testing.T) {
	root := t.TempDir()
	opts := RevertOptions{Profile: "qua", ID: "X", BackupDir: root}
	_, err := SelectBackup(opts)
	require.ErrorIs(t, err, ErrNoBackup)
	require.ErrorContains(t, err, "no backup of X for profile qua")

	d1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	writeTestBackup(t, opts.Dir(), "X", "1.0.5", "dev", d1)
	writeTestBackup(t, opts.Dir(), "X", "1.0.6", "dev", d1.AddDate(0, 0, 19))

	backup, err := SelectBackup(opts)
	require.NoError(t, err)
	require.Equal(t, "1.0.6", backup.Entry.Record.Version, "the most recent by default")

	opts.Backup = "20261201T090000Z"
	backup, err = SelectBackup(opts)
	require.NoError(t, err)
	require.Equal(t, "1.0.5", backup.Entry.Record.Version)

	opts.Backup = "20260101T000000Z"
	_, err = SelectBackup(opts)
	require.ErrorIs(t, err, ErrNoBackup)
	require.ErrorContains(t, err, "see inco artifacts revert X --list")

	// The most recent cannot be restored: an error, not another backup.
	opts.Backup = ""
	require.NoError(t, os.WriteFile(filepath.Join(opts.Dir(), "1.0.7-20261225T090000Z.zip"), []byte("zip"), 0o600))
	_, err = SelectBackup(opts)
	require.ErrorContains(t, err, "cannot be restored: no readable .json file")

	_, err = SelectBackup(RevertOptions{Profile: "qua", ID: "../X", BackupDir: root})
	require.ErrorContains(t, err, "invalid iFlow ID")
}

func TestRevert(t *testing.T) {
	_, qua, _, opts := revertSetup(t)
	backup, err := SelectBackup(opts)
	require.NoError(t, err)
	plan, err := PrepareRevert(qua, backup, opts)
	require.NoError(t, err)
	require.False(t, plan.AlreadyRestored)
	for _, write := range []string{"upload", "set", "save", "deploy"} {
		require.False(t, qua.called(write), "nothing is changed before the confirmation: %s", write)
	}
	summary := plan.Summary(opts)
	require.Contains(t, summary, "X on qua: current version 1.0.7 (deployed 1.0.6)")
	require.Regexp(t, `Restore backup 1\.0\.6 of \d{8}T\d{6}Z \(`, summary)
	require.Contains(t, summary, "(replaced by 1.0.7, promoted from dev)")
	require.Contains(t, summary, "Parameters on qua are kept. It is not deployed unless --deploy is given.")

	line, err := ApplyRevert(qua, plan, opts)
	require.NoError(t, err)
	require.Equal(t, "X restored 1.0.6 (was 1.0.7) on qua\nNot deployed: qua still runs 1.0.6. Deploy it, or revert with --deploy.", line)
	flow := qua.flows["X"]
	require.Equal(t, "1.0.6", flow.info.Version, "the tenant shows the version of the backup")
	require.Equal(t, "old", flow.files["src/main/resources/script/a.groovy"])
	require.Equal(t, "https://qua", flow.params["Endpoint"])
	require.False(t, qua.called("save"), "no new version is saved")
	require.False(t, qua.called("deploy"))

	// The content it replaced is backed up, marked as a revert.
	entries, err := ListBackups(opts.Dir(), "X")
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Equal(t, "1.0.7", entries[0].Record.Version)
	require.Equal(t, "1.0.6", entries[0].Record.ReplacedBy)
	require.Equal(t, backupOperationRevert, entries[0].Record.Operation)
	assertMode(t, entries[0].Base+".zip", 0o600)
	out := &bytes.Buffer{}
	require.NoError(t, RenderBackups(entries, out))
	require.Regexp(t, `1\.0\.7\s+1\.0\.6\s+revert`, out.String())

	record, found, err := readLastPromoted(opts.Dir())
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "1.0.6", record.Version)
	require.NotNil(t, record.Reverted)
	require.Equal(t, "1.0.7", record.Reverted.Version)

	// Same backup again: already restored, nothing asked nor changed.
	opts.Backup = entries[1].Stamp
	qua.calls = nil
	plan, line, err = revert(t, qua, opts)
	require.NoError(t, err)
	require.True(t, plan.AlreadyRestored)
	require.Equal(t, "X is already at backup 1.0.6 ("+entries[1].Stamp+") on qua: nothing to restore", line)
	require.False(t, qua.called("upload"))

	// A second revert without --backup undoes the first.
	opts.Backup = ""
	plan, line, err = revert(t, qua, opts)
	require.NoError(t, err)
	require.Contains(t, plan.Summary(opts), "(replaced by 1.0.6, by a revert)")
	require.True(t, strings.HasPrefix(line, "X restored 1.0.7 (was 1.0.6) on qua"), line)
	require.Equal(t, "new", qua.flows["X"].files["src/main/resources/script/a.groovy"])
}

func TestRevertAndPromote(t *testing.T) {
	// The reverted content is refused, then forced; the force clears the marker.
	dev, qua, popts, opts := revertSetup(t)
	_, _, err := revert(t, qua, opts)
	require.NoError(t, err)
	results, out, err := promote(t, dev, qua, popts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteRefused, results[0].State, out)
	require.Contains(t, out, "X refused: 1.0.7 was reverted on qua on ")
	require.Contains(t, out, "; promote with --force to put it back")
	require.Equal(t, "1.0.6", qua.flows["X"].info.Version)

	popts.Force = true
	results, out, err = promote(t, dev, qua, popts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromotePromoted, results[0].State)
	record, _, err := readLastPromoted(opts.Dir())
	require.NoError(t, err)
	require.Nil(t, record.Reverted, "a successful promotion clears the marker")
	popts.Force = false
	results, out, err = promote(t, dev, qua, popts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromoteSkipped, results[0].State)

	// Another content is promoted normally.
	dev, qua, popts, opts = revertSetup(t)
	_, _, err = revert(t, qua, opts)
	require.NoError(t, err)
	dev.edit("X", "fixed")
	dev.flows["X"].info.Version = "1.0.8"
	dev.deploy("X")
	results, out, err = promote(t, dev, qua, popts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromotePromoted, results[0].State)
	require.Contains(t, out, "X 1.0.6 -> 1.0.8 on qua")

	// A change by hand after the revert is still detected.
	dev, qua, popts, opts = revertSetup(t)
	_, _, err = revert(t, qua, opts)
	require.NoError(t, err)
	qua.edit("X", "hotfix")
	dev.edit("X", "fixed")
	dev.flows["X"].info.Version = "1.0.8"
	dev.deploy("X")
	results, out, err = promote(t, dev, qua, popts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteRefused, results[0].State)
	require.Contains(t, out, "changed since inco promoted 1.0.6 there")

	// The skip rule wins over the reverted marker.
	dev, qua, popts, opts = revertSetup(t)
	record, _, err = readLastPromoted(opts.Dir())
	require.NoError(t, err)
	record.Reverted = &revertedContent{Version: "1.0.7", Fingerprint: record.SourceFingerprint, Date: "2026-12-29T10:00:00Z"}
	require.NoError(t, writeLastPromoted(opts.Dir(), record))
	results, out, err = promote(t, dev, qua, popts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromoteSkipped, results[0].State)
}

func TestLastPromotedWithoutReverted(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, lastPromotedFile),
		[]byte(`{"artifact":"X","version":"1.0.7","fingerprint":"a","sourceFingerprint":"b","promotedFrom":"dev","date":"d"}`), 0o600))
	record, found, err := readLastPromoted(dir)
	require.NoError(t, err)
	require.True(t, found)
	require.Nil(t, record.Reverted)
	data, err := json.Marshal(record)
	require.NoError(t, err)
	require.NotContains(t, string(data), "reverted")
}

func TestRevertDeploy(t *testing.T) {
	_, qua, _, opts := revertSetup(t)
	opts.Deploy = true
	plan, line, err := revert(t, qua, opts)
	require.NoError(t, err)
	require.Contains(t, plan.Summary(opts), "It is deployed after the restore.")
	require.Equal(t, "X restored 1.0.6 (was 1.0.7) on qua, deployed 1.0.6", line)
	require.Equal(t, "1.0.6", qua.flows["X"].runtime.Version)

	_, qua, _, opts = revertSetup(t)
	opts.Deploy = true
	qua.flows["X"].deployTo = RuntimeStatusError
	_, _, err = revert(t, qua, opts)
	require.ErrorContains(t, err, "X restored 1.0.6 (was 1.0.7) on qua, but its deployment failed")
	require.ErrorContains(t, err, "missing credential")

	_, qua, _, opts = revertSetup(t)
	opts.Deploy = true
	_, _, err = revert(t, &staleRuntimeTenant{promoteTenant: qua}, opts)
	require.ErrorContains(t, err, "but qua runs version 1.0.7 instead of 1.0.6")
}

// staleRuntimeTenant deploys, but its runtime shows another version.
type staleRuntimeTenant struct{ *promoteTenant }

func (s *staleRuntimeTenant) DeployArtifact(id string) error {
	if err := s.promoteTenant.DeployArtifact(id); err != nil {
		return err
	}
	s.flows[id].runtime.Version = "1.0.7"
	return nil
}

// keepVersionTenant keeps its version on upload, as a tenant that ignored Bundle-Version would.
type keepVersionTenant struct{ *promoteTenant }

func (k *keepVersionTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	version := k.flows[artifact.ID].info.Version
	if err := k.promoteTenant.UploadArtifact(artifact, name, content); err != nil {
		return err
	}
	k.flows[artifact.ID].info.Version = version
	return nil
}

// rewritingTenant changes a script on upload.
type rewritingTenant struct{ *promoteTenant }

func (r *rewritingTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	if err := r.promoteTenant.UploadArtifact(artifact, name, content); err != nil {
		return err
	}
	r.flows[artifact.ID].files["src/main/resources/script/a.groovy"] += " rewritten"
	return nil
}

// blankingTenant resets the configured parameters on upload.
type blankingTenant struct{ *promoteTenant }

func (b *blankingTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	if err := b.promoteTenant.UploadArtifact(artifact, name, content); err != nil {
		return err
	}
	for k := range b.flows[artifact.ID].params {
		b.flows[artifact.ID].params[k] = ""
	}
	return nil
}

func TestRevertChecks(t *testing.T) {
	_, qua, _, opts := revertSetup(t)
	_, _, err := revert(t, &keepVersionTenant{promoteTenant: qua}, opts)
	require.ErrorContains(t, err, "restored on qua, but qua shows version 1.0.7 instead of 1.0.6")
	record, _, _ := readLastPromoted(opts.Dir())
	require.Nil(t, record.Reverted, "the record is not updated")

	_, qua, _, opts = revertSetup(t)
	_, _, err = revert(t, &rewritingTenant{promoteTenant: qua}, opts)
	require.ErrorContains(t, err, "restored on qua, but its content there differs from the backup")

	_, qua, _, opts = revertSetup(t)
	_, line, err := revert(t, &blankingTenant{promoteTenant: qua}, opts)
	require.NoError(t, err, line)
	require.Equal(t, "https://qua", qua.flows["X"].params["Endpoint"], "written back")
	require.True(t, qua.called("set X Endpoint"))

	_, qua, _, opts = revertSetup(t)
	qua.failOn["set X Endpoint"] = errors.New("forbidden")
	_, _, err = revert(t, &blankingTenant{promoteTenant: qua}, opts)
	require.ErrorContains(t, err, "1.0.6 restored on qua, but writing back the parameters Endpoint failed")
	require.NotContains(t, err.Error(), "https://qua", "values are never printed")
	files, _ := filepath.Glob(filepath.Join(opts.Dir(), "*.parameters.json"))
	require.Len(t, files, 1)
	assertMode(t, files[0], 0o600)
	require.False(t, qua.called("deploy"))
}

func TestRevertFailuresBeforeUpload(t *testing.T) {
	// Changed while the question was asked.
	_, qua, _, opts := revertSetup(t)
	backup, err := SelectBackup(opts)
	require.NoError(t, err)
	plan, err := PrepareRevert(qua, backup, opts)
	require.NoError(t, err)
	qua.edit("X", "hotfix")
	_, err = ApplyRevert(qua, plan, opts)
	require.ErrorContains(t, err, "X changed on qua while waiting for the confirmation; run it again")
	require.False(t, qua.called("upload"))

	// Not found on the tenant.
	_, qua, _, opts = revertSetup(t)
	delete(qua.flows, "X")
	_, _, err = revert(t, qua, opts)
	require.ErrorContains(t, err, "X not found on qua")

	// Connection.
	_, qua, _, opts = revertSetup(t)
	qua.failOn["token"] = errors.New("unauthorized")
	_, _, err = revert(t, qua, opts)
	require.ErrorContains(t, err, "connecting to qua: unauthorized")
	require.False(t, qua.called("designtime"))

	// Backup folder not writable.
	_, qua, _, opts = revertSetup(t)
	backup, err = SelectBackup(opts)
	require.NoError(t, err)
	plan, err = PrepareRevert(qua, backup, opts)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(opts.Dir(), 0o500))
	t.Cleanup(func() { _ = os.Chmod(opts.Dir(), 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root writes in a read-only folder")
	}
	_, err = ApplyRevert(qua, plan, opts)
	require.ErrorContains(t, err, "backup of X 1.0.7, nothing changed on qua")
	require.False(t, qua.called("upload"))
}

func TestBackupStampsUnique(t *testing.T) {
	dir := t.TempDir()
	date := time.Date(2026, 12, 29, 16, 59, 43, 0, time.UTC)
	writeTestBackup(t, dir, "X", "1.0.6", "dev", date)
	writeTestBackup(t, dir, "X", "1.0.7", "", date)
	writeTestBackup(t, dir, "X", "1.0.7", "", date)
	entries, err := ListBackups(dir, "X")
	require.NoError(t, err)
	require.Len(t, entries, 3, "nothing overwritten")
	require.Equal(t, []string{"20261229T165945Z", "20261229T165944Z", "20261229T165943Z"},
		[]string{entries[0].Stamp, entries[1].Stamp, entries[2].Stamp})
	require.Equal(t, "1.0.6", entries[2].Record.Version)
}

func TestRevertRightAfterPromotion(t *testing.T) {
	_, qua, _, opts := revertSetup(t)
	entries, err := ListBackups(opts.Dir(), "X")
	require.NoError(t, err)
	frozen, err := time.Parse(backupDateStamp, entries[0].Stamp) // the date of the promotion backup
	require.NoError(t, err)
	opts.Now = func() time.Time { return frozen }
	_, _, err = revert(t, qua, opts)
	require.NoError(t, err)
	plan, _, err := revert(t, qua, opts)
	require.NoError(t, err)
	require.Equal(t, "1.0.7", plan.Backup.Entry.Record.Version, "the backup made by the revert is the most recent")
}
