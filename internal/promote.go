package internal

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	promoteParametersPath = "src/main/resources/parameters.prop"
	promoteMetainfoPath   = "metainfo.prop"
	promoteProjectPath    = ".project"
	lastPromotedFile      = "last-promoted.json"
	backupsFolder         = "backups"
	// BackupsKept is the number of backups kept per iFlow and target profile.
	BackupsKept     = 10
	backupDateStamp = "20060102T150405Z"
)

// The states of a promoted iFlow.
const (
	PromotePromoted = "promoted"
	PromoteCreated  = "created"
	PromoteSkipped  = "skipped"
	PromoteRefused  = "refused"
	PromoteFailed   = "failed"
)

var (
	// ErrPromoteFailed is returned when an iFlow was refused or failed.
	ErrPromoteFailed = errors.New("promotion incomplete")

	packageIDPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	projectName      = regexp.MustCompile(`<name>[^<]*</name>`)
)

// IPromoteSource is what `inco promote` reads on the source tenant.
type IPromoteSource interface {
	RequestToken() error
	DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error)
	RuntimeArtifact(id string) (RuntimeArtifact, bool, error)
	DownloadArtifact(artifact Artifact) ([]byte, error)
	GetPackage(id string) (PackageInfo, bool, error)
}

// IPromoteTarget is what `inco promote` needs on the target tenant.
type IPromoteTarget interface {
	IE2EDeployer
	DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error)
	DownloadArtifact(artifact Artifact) ([]byte, error)
	GetPackage(id string) (PackageInfo, bool, error)
	CreatePackage(info PackageInfo) error
	SaveAsVersion(id, version string) error
}

var (
	_ IPromoteSource = (*BTPClient)(nil)
	_ IPromoteTarget = (*BTPClient)(nil)
)

// PromoteOptions are the settings of a promotion.
type PromoteOptions struct {
	From, To string
	// Version, when set, is the current version required on the source.
	Version string
	// AsID and AsPackage promote the single iFlow under another ID and package.
	AsID, AsPackage string
	Deploy, Force   bool
	// BackupDir is the root of the backups: <BackupDir>/<To>/<target ID>/.
	BackupDir string
	Timeout   time.Duration
	Now       func() time.Time
}

// PromoteResult is the outcome of the promotion of one iFlow.
type PromoteResult struct {
	ID, TargetID string
	State        string
	Message      string
}

// ValidatePackageID checks a package ID against the characters the tenant accepts.
func ValidatePackageID(id string) error {
	if !packageIDPattern.MatchString(id) {
		return fmt.Errorf("invalid package ID %q: only letters, digits and _ are allowed", id)
	}
	return nil
}

// validatePathPart refuses a value used as a folder name that could leave its folder.
func validatePathPart(kind, value string) error {
	if value == "" || value == "." || value == ".." || strings.ContainsAny(value, `/\`) {
		return fmt.Errorf("invalid %s %q for a backup folder", kind, value)
	}
	return nil
}

// PromoteArtifacts promotes ids from source to target, writing one line per
// iFlow to w, then a summary. source and target may be the same client. It
// returns an error wrapping ErrPromoteFailed when an iFlow was refused or failed.
func PromoteArtifacts(source IPromoteSource, target IPromoteTarget, ids []string, opts PromoteOptions, w io.Writer) ([]PromoteResult, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if err := source.RequestToken(); err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", opts.From, err)
	}
	if any(source) != any(target) {
		if err := target.RequestToken(); err != nil {
			return nil, fmt.Errorf("connecting to %s: %w", opts.To, err)
		}
	}
	if err := target.FetchCSRFToken(); err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", opts.To, err)
	}

	var results []PromoteResult
	for _, id := range ids {
		targetID := id
		if opts.AsID != "" {
			targetID = opts.AsID
		}
		result := promoteOne(source, target, id, targetID, opts)
		result.ID, result.TargetID = id, targetID
		results = append(results, result)
		fmt.Fprintln(w, renderPromoteLine(result))
	}
	return results, renderPromoteSummary(results, opts, w)
}

func renderPromoteLine(r PromoteResult) string {
	name := r.ID
	if r.TargetID != r.ID {
		name = r.TargetID + " (from " + r.ID + ")"
	}
	if r.State == PromotePromoted {
		return name + " " + r.Message
	}
	return name + " " + r.State + ": " + r.Message
}

func renderPromoteSummary(results []PromoteResult, opts PromoteOptions, w io.Writer) error {
	counts := map[string]int{}
	for _, r := range results {
		counts[r.State]++
	}
	fmt.Fprintf(w, "\n%d promoted, %d created, %d skipped, %d refused, %d failed\n",
		counts[PromotePromoted], counts[PromoteCreated], counts[PromoteSkipped], counts[PromoteRefused], counts[PromoteFailed])
	if counts[PromotePromoted] > 0 && !opts.Deploy {
		fmt.Fprintf(w, "Not deployed: %s still runs the previous versions, and a promotion from %s takes the deployed versions. Deploy them, or promote with --deploy.\n", opts.To, opts.To)
	}
	if bad := counts[PromoteRefused] + counts[PromoteFailed]; bad > 0 {
		return fmt.Errorf("%w: %d of %d iFlows refused or failed", ErrPromoteFailed, bad, len(results))
	}
	return nil
}

func refused(format string, args ...any) PromoteResult {
	return PromoteResult{State: PromoteRefused, Message: fmt.Sprintf(format, args...)}
}

func failed(format string, args ...any) PromoteResult {
	return PromoteResult{State: PromoteFailed, Message: fmt.Sprintf(format, args...)}
}

func promoteOne(source IPromoteSource, target IPromoteTarget, id, targetID string, opts PromoteOptions) PromoteResult {
	info, content, result, ok := sourceContent(source, id, opts)
	if !ok {
		return result
	}
	if targetID != id {
		renamed, err := renameContent(content, targetID)
		if err != nil {
			return failed("renaming the content to %s: %v", targetID, err)
		}
		content = renamed
	}
	fingerprint, err := promoteFingerprint(content)
	if err != nil {
		return failed("reading the content of %s on %s: %v", id, opts.From, err)
	}
	backups := filepath.Join(opts.BackupDir, opts.To, targetID)

	targetInfo, exists, err := target.DesigntimeArtifact(targetID, activeVersion)
	if err != nil {
		return failed("reading %s on %s: %v", targetID, opts.To, err)
	}
	if !exists {
		return createOnTarget(source, target, info, targetID, content, fingerprint, backups, opts)
	}

	current, err := target.DownloadArtifact(Artifact{ID: targetID, Version: activeVersion})
	if err != nil {
		return failed("downloading %s from %s: %v", targetID, opts.To, err)
	}
	currentFingerprint, err := promoteFingerprint(current)
	if err != nil {
		return failed("reading the content of %s on %s: %v", targetID, opts.To, err)
	}
	record, recorded, err := readLastPromoted(backups)
	if err != nil {
		return failed("%v", err)
	}
	if currentFingerprint == fingerprint ||
		(recorded && record.SourceFingerprint == fingerprint && record.Fingerprint == currentFingerprint) {
		return PromoteResult{State: PromoteSkipped, Message: fmt.Sprintf("already at %s on %s", info.Version, opts.To)}
	}
	if recorded && record.Reverted != nil && record.Reverted.Fingerprint == fingerprint && !opts.Force {
		return refused("%s was reverted on %s on %s; promote with --force to put it back",
			record.Reverted.Version, opts.To, record.Reverted.Date)
	}
	if !opts.Force {
		if reason, err := changedOnTarget(target, targetID, targetInfo, currentFingerprint, record, recorded); err != nil {
			return failed("%v", err)
		} else if reason != "" {
			return refused("%s; promote with --force to replace it (it is backed up first)", reason)
		}
	}

	before, err := target.ListConfigurations(targetID, activeVersion)
	if err != nil {
		return failed("reading the parameters of %s on %s: %v", targetID, opts.To, err)
	}
	date := opts.Now().UTC()
	base, err := writeBackup(backups, current, backupRecord{
		Artifact: targetID, Package: targetInfo.PackageID, Version: targetInfo.Version,
		ReplacedBy: info.Version, PromotedFrom: opts.From, Date: date.Format(time.RFC3339),
	}, date)
	if err != nil {
		return failed("backup of %s %s, nothing changed on %s: %v", targetID, targetInfo.Version, opts.To, err)
	}

	if err := target.UploadArtifact(Artifact{ID: targetID, Version: activeVersion}, targetInfo.Name, content); err != nil {
		return failed("uploading to %s: %v; the previous content is in %s.zip", opts.To, err, base)
	}
	if err := target.SaveAsVersion(targetID, info.Version); err != nil {
		return failed("content uploaded to %s, but saving version %s: %v; the previous content is in %s.zip", opts.To, info.Version, err, base)
	}
	if keys, err := restoreParameters(target, targetID, before); err != nil {
		file := base + ".parameters.json"
		if werr := writePrivateJSON(file, before); werr != nil {
			file = "(not written: " + werr.Error() + ")"
		}
		return failed("%s -> %s on %s, but writing back the parameters %s failed: %v; check them on %s before deploying it, their previous values are in %s",
			targetInfo.Version, info.Version, opts.To, strings.Join(keys, ", "), err, opts.To, file)
	}

	message := fmt.Sprintf("%s -> %s on %s", targetInfo.Version, info.Version, opts.To)
	message += recordPromotion(target, backups, lastPromoted{Artifact: targetID, Version: info.Version,
		SourceFingerprint: fingerprint, PromotedFrom: opts.From, Date: date.Format(time.RFC3339)})
	if opts.Deploy {
		if err := deployStarted(target, targetID, opts.Timeout); err != nil {
			return failed("%s, but its deployment failed: %v", message, err)
		}
		message += ", deployed"
	}
	return PromoteResult{State: PromotePromoted, Message: message}
}

// deployStarted deploys id and waits until it is started or in error.
func deployStarted(target IPromoteTarget, id string, timeout time.Duration) error {
	previous, deployed, err := target.RuntimeArtifact(id)
	if err != nil {
		return fmt.Errorf("reading runtime state of %s: %w", id, err)
	}
	if err := target.DeployArtifact(id); err != nil {
		return fmt.Errorf("deploy: %w", err)
	}
	return waitForRuntime(target, id, previous.DeployedOn, deployed, timeout)
}

// sourceContent checks that id may be promoted from the source and downloads it.
func sourceContent(source IPromoteSource, id string, opts PromoteOptions) (DesigntimeInfo, []byte, PromoteResult, bool) {
	info, found, err := source.DesigntimeArtifact(id, activeVersion)
	if err != nil {
		return info, nil, failed("reading %s on %s: %v", id, opts.From, err), false
	}
	if !found {
		return info, nil, refused("not found on %s", opts.From), false
	}
	if opts.Version != "" {
		if info.Version != opts.Version {
			return info, nil, refused("its current version on %s is %s, not %s", opts.From, info.Version, opts.Version), false
		}
	} else {
		runtime, deployed, err := source.RuntimeArtifact(id)
		if err != nil {
			return info, nil, failed("reading the runtime state of %s on %s: %v", id, opts.From, err), false
		}
		if !deployed {
			return info, nil, refused("not deployed on %s; give --version %s to promote its current version", opts.From, info.Version), false
		}
		if runtime.Version != info.Version {
			return info, nil, refused("%s runs version %s but its current version is %s; deploy it, or give --version %s",
				opts.From, runtime.Version, info.Version, info.Version), false
		}
		switch compareDraft(info, true, parseDeployedOn(runtime.DeployedOn)).State {
		case DraftUnchanged:
		case DraftModified:
			return info, nil, refused("its draft on %s was modified after its deployment; deploy it, or give --version %s", opts.From, info.Version), false
		default:
			return info, nil, refused("cannot tell whether its draft on %s changed after its deployment; give --version %s", opts.From, info.Version), false
		}
	}
	content, err := source.DownloadArtifact(Artifact{ID: id, Version: activeVersion})
	if err != nil {
		return info, nil, failed("downloading %s from %s: %v", id, opts.From, err), false
	}
	again, found, err := source.DesigntimeArtifact(id, activeVersion)
	if err != nil {
		return info, nil, failed("reading %s on %s: %v", id, opts.From, err), false
	}
	if !found || again.Version != info.Version || !again.ModifiedAt.Equal(info.ModifiedAt) {
		return info, nil, refused("changed on %s during the promotion; run it again", opts.From), false
	}
	return info, content, PromoteResult{}, true
}

func parseDeployedOn(value string) time.Time {
	deployedOn, err := time.ParseInLocation(runtimeDeployedOnLayout, value, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return deployedOn
}

// changedOnTarget returns why the target iFlow looks changed by hand, or "".
func changedOnTarget(target IPromoteTarget, id string, info DesigntimeInfo, currentFingerprint string, record lastPromoted, found bool) (string, error) {
	if found {
		if record.Fingerprint != currentFingerprint {
			return fmt.Sprintf("changed since inco promoted %s there on %s", record.Version, record.Date), nil
		}
		return "", nil
	}
	runtime, deployed, err := target.RuntimeArtifact(id)
	if err != nil {
		return "", fmt.Errorf("reading the runtime state of %s: %w", id, err)
	}
	if deployed && compareDraft(info, true, parseDeployedOn(runtime.DeployedOn)).State == DraftModified {
		return "its draft was modified after its deployment", nil
	}
	return "", nil
}

// createOnTarget creates the iFlow, and its package when needed, on the target.
func createOnTarget(source IPromoteSource, target IPromoteTarget, info DesigntimeInfo, targetID string, content []byte, fingerprint, backups string, opts PromoteOptions) PromoteResult {
	packageID := info.PackageID
	if opts.AsPackage != "" {
		packageID = opts.AsPackage
	}
	_, found, err := target.GetPackage(packageID)
	if err != nil {
		return failed("reading package %s on %s: %v", packageID, opts.To, err)
	}
	created := ""
	if !found {
		pkg := PackageInfo{ID: packageID, Name: packageID, ShortText: packageID}
		if opts.AsPackage == "" {
			sourcePackage, ok, err := source.GetPackage(packageID)
			if err != nil || !ok {
				return failed("reading package %s on %s: %v", packageID, opts.From, notFoundError(err, ok))
			}
			pkg = sourcePackage
			pkg.ID = packageID
		}
		if err := target.CreatePackage(pkg); err != nil {
			return failed("creating package %s on %s: %v", packageID, opts.To, err)
		}
		created = ", in new package " + packageID
	}
	name := info.Name
	if targetID != info.ID {
		name = targetID
	}
	if err := target.CreateArtifact(targetID, name, packageID, content); err != nil {
		return failed("creating it on %s: %v", opts.To, err)
	}
	if err := target.SaveAsVersion(targetID, info.Version); err != nil {
		return failed("created on %s, but saving version %s: %v", opts.To, info.Version, err)
	}
	message := fmt.Sprintf("%s on %s%s, with the parameter values of %s; configure its parameters on %s, then deploy it",
		info.Version, opts.To, created, opts.From, opts.To)
	message += recordPromotion(target, backups, lastPromoted{Artifact: targetID, Version: info.Version,
		SourceFingerprint: fingerprint, PromotedFrom: opts.From, Date: opts.Now().UTC().Format(time.RFC3339)})
	return PromoteResult{State: PromoteCreated, Message: message}
}

// recordPromotion writes last-promoted.json, with the fingerprint of the
// target read again after the promotion: the tenant rewrites some files, such
// as the Origin-Bundle-* headers of a created copy. It returns a warning to
// add to the message, or "".
func recordPromotion(target IPromoteTarget, backups string, record lastPromoted) string {
	warning := ""
	record.Fingerprint = record.SourceFingerprint
	content, err := target.DownloadArtifact(Artifact{ID: record.Artifact, Version: activeVersion})
	if err == nil {
		var fingerprint string
		if fingerprint, err = promoteFingerprint(content); err == nil {
			record.Fingerprint = fingerprint
		}
	}
	if err != nil {
		warning = fmt.Sprintf(" (warning: reading it again failed, a change by hand may be reported on the next promotion: %v)", err)
	}
	if err := writeLastPromoted(backups, record); err != nil {
		warning += fmt.Sprintf(" (warning: %s not written: %v)", lastPromotedFile, err)
	}
	return warning
}

func notFoundError(err error, found bool) error {
	if err != nil {
		return err
	}
	if !found {
		return errors.New("not found")
	}
	return nil
}

// restoreParameters writes back the values of before whose value changed with
// the upload. A parameter the new content no longer has is left out. On error,
// it returns the keys that were to be written.
func restoreParameters(target IPromoteTarget, id string, before []Configuration) ([]string, error) {
	after, err := target.ListConfigurations(id, activeVersion)
	if err != nil {
		keys := make([]string, 0, len(before))
		for _, c := range before {
			keys = append(keys, c.Key)
		}
		return keys, fmt.Errorf("reading them: %w", err)
	}
	current := map[string]Configuration{}
	for _, c := range after {
		current[c.Key] = c
	}
	var changes []Configuration
	for _, c := range before {
		now, ok := current[c.Key]
		if ok && now.Value != c.Value {
			changes = append(changes, Configuration{Key: c.Key, Value: c.Value, DataType: now.DataType})
		}
	}
	for i, c := range changes {
		if err := target.SetConfiguration(id, c); err != nil {
			keys := make([]string, 0, len(changes)-i)
			for _, rest := range changes[i:] {
				keys = append(keys, rest.Key)
			}
			return keys, err
		}
	}
	return nil, nil
}

// promoteFingerprint is the fingerprint of the files of an iFlow zip, leaving
// out what the tenant writes itself: the configuration in parameters.prop and
// the date comments of metainfo.prop.
func promoteFingerprint(content []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return "", fmt.Errorf("invalid archive: %w", err)
	}
	hashes := map[string]string{}
	for _, file := range reader.File {
		name := strings.TrimPrefix(strings.ReplaceAll(file.Name, `\`, "/"), "./")
		if file.FileInfo().IsDir() || name == promoteParametersPath {
			continue
		}
		data, err := readZipFile(file)
		if err != nil {
			return "", err
		}
		if name == promoteMetainfoPath {
			data = withoutComments(data)
		}
		sum := sha256.Sum256(data)
		hashes[name] = hex.EncodeToString(sum[:])
	}
	return fingerprintFiles(hashes), nil
}

func readZipFile(file *zip.File) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file.Name, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file.Name, err)
	}
	return data, nil
}

func withoutComments(data []byte) []byte {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

// renameContent gives an iFlow zip the ID id, as the tenant does for a copy:
// Bundle-SymbolicName, Bundle-Name and the Origin-Bundle-* headers of the
// manifest, and the name of .project.
func renameContent(content []byte, id string) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("invalid archive: %w", err)
	}
	buf := &bytes.Buffer{}
	writer := zip.NewWriter(buf)
	renamed := false
	for _, file := range reader.File {
		data, err := readZipFile(file)
		if err != nil {
			return nil, err
		}
		switch file.Name {
		case manifestPath:
			if data, err = replaceSymbolicName(data, id); err != nil {
				return nil, fmt.Errorf("%s: %w", manifestPath, err)
			}
			for _, header := range []string{"Bundle-Name:", "Origin-Bundle-Name:", "Origin-Bundle-SymbolicName:"} {
				data, _ = replaceManifestHeader(data, header, id, false)
			}
			renamed = true
		case promoteProjectPath:
			if loc := projectName.FindIndex(data); loc != nil {
				data = slices.Concat(data[:loc[0]], []byte("<name>"+id+"</name>"), data[loc[1]:])
			}
		}
		if file.FileInfo().IsDir() {
			if _, err := writer.CreateHeader(&zip.FileHeader{Name: file.Name}); err != nil {
				return nil, err
			}
			continue
		}
		if err := addZipContent(writer, file.Name, data); err != nil {
			return nil, err
		}
	}
	if !renamed {
		return nil, fmt.Errorf("no %s in the archive", manifestPath)
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// backupRecord is the .json file written next to each backup zip.
type backupRecord struct {
	Artifact     string `json:"artifact"`
	Package      string `json:"package"`
	Version      string `json:"version"`
	ReplacedBy   string `json:"replacedBy"`
	PromotedFrom string `json:"promotedFrom"`
	Date         string `json:"date"`
	// Operation is "revert" for a backup made by inco artifacts revert, and
	// empty for a backup made by inco promote.
	Operation string `json:"operation,omitempty"`
}

// backupOperationRevert marks a backup made by a revert.
const backupOperationRevert = "revert"

// revertedContent is the content that inco artifacts revert replaced on a
// target: Fingerprint is what a promotion would send to put it back.
type revertedContent struct {
	Version     string `json:"version"`
	Fingerprint string `json:"fingerprint"`
	Date        string `json:"date"`
}

// lastPromoted records what inco last promoted to an iFlow of a target profile.
type lastPromoted struct {
	Artifact string `json:"artifact"`
	Version  string `json:"version"`
	// Fingerprint is the fingerprint of the target after the promotion, and
	// SourceFingerprint that of the content sent.
	Fingerprint       string `json:"fingerprint"`
	SourceFingerprint string `json:"sourceFingerprint"`
	PromotedFrom      string `json:"promotedFrom"`
	Date              string `json:"date"`
	// Reverted is set by inco artifacts revert, and cleared by the next
	// successful promotion, which writes a new record.
	Reverted *revertedContent `json:"reverted,omitempty"`
}

// writeBackup writes content and record as <dir>/<version>-<date>.zip and
// .json, keeps the BackupsKept most recent backups, and returns the path
// without extension.
func writeBackup(dir string, content []byte, record backupRecord, date time.Time) (string, error) {
	if err := validatePathPart("version", record.Version); err != nil {
		return "", err
	}
	// The date stamp is the key of a backup: two backups within the same
	// second, such as a promotion followed by a revert, get distinct stamps,
	// in the order they were made.
	for {
		taken, err := filepath.Glob(filepath.Join(dir, "*-"+date.Format(backupDateStamp)+".zip"))
		if err != nil {
			return "", err
		}
		if len(taken) == 0 {
			break
		}
		date = date.Add(time.Second)
	}
	base := filepath.Join(dir, record.Version+"-"+date.Format(backupDateStamp))
	if err := writePrivateFile(base+".zip", content); err != nil {
		return "", err
	}
	if err := writePrivateJSON(base+".json", record); err != nil {
		return "", err
	}
	if err := pruneBackups(dir); err != nil {
		return "", err
	}
	return base, nil
}

// pruneBackups deletes the backups of dir beyond the BackupsKept most recent,
// by the date at the end of their name.
func pruneBackups(dir string) error {
	matches, err := filepath.Glob(filepath.Join(dir, "*.zip"))
	if err != nil {
		return err
	}
	dateOf := func(path string) string {
		name := strings.TrimSuffix(filepath.Base(path), ".zip")
		return name[strings.LastIndex(name, "-")+1:]
	}
	slices.SortFunc(matches, func(a, b string) int { return strings.Compare(dateOf(b), dateOf(a)) })
	for _, old := range matches[min(len(matches), BackupsKept):] {
		base := strings.TrimSuffix(old, ".zip")
		for _, path := range []string{old, base + ".json", base + ".parameters.json"} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func readLastPromoted(dir string) (lastPromoted, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, lastPromotedFile))
	if errors.Is(err, os.ErrNotExist) {
		return lastPromoted{}, false, nil
	}
	if err != nil {
		return lastPromoted{}, false, err
	}
	var record lastPromoted
	if err := json.Unmarshal(data, &record); err != nil {
		return lastPromoted{}, false, fmt.Errorf("reading %s: %w", filepath.Join(dir, lastPromotedFile), err)
	}
	return record, true, nil
}

func writeLastPromoted(dir string, record lastPromoted) error {
	return writePrivateJSON(filepath.Join(dir, lastPromotedFile), record)
}

func writePrivateJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(path, append(data, '\n'))
}

// writePrivateFile writes data to path with mode 600, through a temporary file
// and a rename, creating the folders with mode 700.
func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ValidatePromoteTargetPath checks the profile and iFlow IDs used as folder names.
func ValidatePromoteTargetPath(profile string, ids []string) error {
	if err := validatePathPart("profile", profile); err != nil {
		return err
	}
	for _, id := range ids {
		if err := validatePathPart("iFlow ID", id); err != nil {
			return err
		}
	}
	return nil
}
