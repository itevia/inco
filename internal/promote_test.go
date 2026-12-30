package internal

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// promoteFlow is an iFlow of a promoteTenant.
type promoteFlow struct {
	info     DesigntimeInfo
	files    map[string]string // content without parameters.prop, which comes from params
	params   map[string]string
	runtime  *RuntimeArtifact
	deployTo string // status reached by the next deployment
}

// promoteTenant is a fake tenant with state. As the real tenant, an upload
// keeps the configured parameters, and the tenant writes parameters.prop and
// the date comment of metainfo.prop.
type promoteTenant struct {
	name     string
	clock    time.Time
	flows    map[string]*promoteFlow
	packages map[string]PackageInfo

	failOn     map[string]error // call name -> error
	onDownload func(id string)
	calls      []string
}

func newPromoteTenant(name string) *promoteTenant {
	return &promoteTenant{name: name, clock: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		flows: map[string]*promoteFlow{}, packages: map[string]PackageInfo{}, failOn: map[string]error{}}
}

func (t *promoteTenant) tick() time.Time {
	t.clock = t.clock.Add(time.Minute)
	return t.clock
}

func (t *promoteTenant) call(name, id string) error {
	t.calls = append(t.calls, name+" "+id)
	if err := t.failOn[name+" "+id]; err != nil {
		return err
	}
	return t.failOn[name]
}

// add creates an iFlow at version, with a script and parameters.
func (t *promoteTenant) add(id, pkg, version, script string, params map[string]string) *promoteFlow {
	if _, ok := t.packages[pkg]; !ok {
		t.packages[pkg] = PackageInfo{ID: pkg, Name: pkg + " name", ShortText: pkg + " short", Description: pkg + " description"}
	}
	flow := &promoteFlow{
		info:   DesigntimeInfo{ID: id, Name: id + " name", PackageID: pkg, Version: version, ModifiedAt: t.tick()},
		files:  flowFiles(id, version, script),
		params: map[string]string{},
	}
	for k, v := range params {
		flow.params[k] = v
	}
	t.flows[id] = flow
	return flow
}

// deploy makes the current version of id run, as a deployment would.
func (t *promoteTenant) deploy(id string) {
	flow := t.flows[id]
	flow.runtime = &RuntimeArtifact{ID: id, Version: flow.info.Version, Status: RuntimeStatusStarted,
		DeployedOn: t.tick().Format(runtimeDeployedOnLayout)}
}

// edit saves a change in the draft of id.
func (t *promoteTenant) edit(id, script string) {
	flow := t.flows[id]
	flow.files["src/main/resources/script/a.groovy"] = script
	flow.info.ModifiedAt = t.tick()
}

func flowFiles(id, version, script string) map[string]string {
	return map[string]string{
		"META-INF/MANIFEST.MF":               "Manifest-Version: 1.0\r\nBundle-Name: " + id + "\r\nBundle-SymbolicName: " + id + "; singleton:=true\r\nBundle-Version: " + version + "\r\n",
		".project":                           "<projectDescription><name>" + id + "</name></projectDescription>",
		"metainfo.prop":                      "#Store metadata\n#Mon Dec 01 10:00:00 UTC 2026\ndescription=x\n",
		"src/main/resources/script/a.groovy": script,
	}
}

func (t *promoteTenant) zip(flow *promoteFlow) []byte {
	buf := &bytes.Buffer{}
	w := zip.NewWriter(buf)
	files := map[string]string{}
	for k, v := range flow.files {
		files[k] = v
	}
	keys := make([]string, 0, len(flow.params))
	for k := range flow.params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var prop strings.Builder
	for _, k := range keys {
		prop.WriteString(k + "=" + flow.params[k] + "\n")
	}
	files[promoteParametersPath] = prop.String()
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(files[name]))
	}
	_ = w.Close()
	return buf.Bytes()
}

// unzip reads an uploaded zip: the files, and the parameters of parameters.prop.
func (t *promoteTenant) unzip(content []byte) (map[string]string, map[string]string) {
	reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		panic(err)
	}
	files, params := map[string]string{}, map[string]string{}
	for _, file := range reader.File {
		data, _ := readZipFile(file)
		switch file.Name {
		case promoteParametersPath:
			for _, line := range strings.Split(string(data), "\n") {
				if k, v, ok := strings.Cut(line, "="); ok {
					params[k] = v
				}
			}
		case promoteMetainfoPath:
			files[file.Name] = "#Store metadata\n#" + t.clock.Format(time.UnixDate) + "\n" + string(withoutComments(data))
		default:
			files[file.Name] = string(data)
		}
	}
	return files, params
}

func bundleVersion(files map[string]string) string {
	for _, line := range strings.Split(strings.ReplaceAll(files[manifestPath], "\r\n", "\n"), "\n") {
		if v, ok := strings.CutPrefix(line, "Bundle-Version: "); ok {
			return v
		}
	}
	return ""
}

func (t *promoteTenant) RequestToken() error   { return t.call("token", "") }
func (t *promoteTenant) FetchCSRFToken() error { return t.call("csrf", "") }

func (t *promoteTenant) ArtifactExists(id string) (bool, error) {
	_, ok := t.flows[id]
	return ok, t.call("exists", id)
}

func (t *promoteTenant) DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error) {
	if err := t.call("designtime", id); err != nil {
		return DesigntimeInfo{}, false, err
	}
	flow, ok := t.flows[id]
	if !ok {
		return DesigntimeInfo{}, false, nil
	}
	return flow.info, true, nil
}

func (t *promoteTenant) RuntimeArtifact(id string) (RuntimeArtifact, bool, error) {
	if err := t.call("runtime", id); err != nil {
		return RuntimeArtifact{}, false, err
	}
	flow, ok := t.flows[id]
	if !ok || flow.runtime == nil {
		return RuntimeArtifact{}, false, nil
	}
	return *flow.runtime, true, nil
}

func (t *promoteTenant) DownloadArtifact(artifact Artifact) ([]byte, error) {
	if err := t.call("download", artifact.ID); err != nil {
		return nil, err
	}
	content := t.zip(t.flows[artifact.ID])
	if t.onDownload != nil {
		t.onDownload(artifact.ID)
	}
	return content, nil
}

func (t *promoteTenant) GetPackage(id string) (PackageInfo, bool, error) {
	if err := t.call("package", id); err != nil {
		return PackageInfo{}, false, err
	}
	pkg, ok := t.packages[id]
	return pkg, ok, nil
}

func (t *promoteTenant) CreatePackage(info PackageInfo) error {
	if err := t.call("create-package", info.ID); err != nil {
		return err
	}
	t.packages[info.ID] = info
	return nil
}

func (t *promoteTenant) CreateArtifact(id, name, packageID string, content []byte) error {
	if err := t.call("create", id); err != nil {
		return err
	}
	files, params := t.unzip(content)
	// As the real tenant, the creation rewrites the manifest (there, the Origin-Bundle-* headers).
	files[manifestPath] += "Created-By: tenant\r\n"
	t.flows[id] = &promoteFlow{info: DesigntimeInfo{ID: id, Name: name, PackageID: packageID, Version: bundleVersion(files), ModifiedAt: t.tick()},
		files: files, params: params}
	return nil
}

func (t *promoteTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	if err := t.call("upload", artifact.ID); err != nil {
		return err
	}
	flow := t.flows[artifact.ID]
	files, params := t.unzip(content)
	flow.files = files
	for k := range flow.params {
		if _, ok := params[k]; !ok {
			delete(flow.params, k)
		}
	}
	for k, v := range params {
		if _, ok := flow.params[k]; !ok {
			flow.params[k] = v
		}
	}
	// As the real tenant, the upload takes the Bundle-Version of the zip.
	if v := bundleVersion(files); v != "" {
		flow.info.Version = v
	}
	flow.info.ModifiedAt = t.tick()
	return nil
}

func (t *promoteTenant) SaveAsVersion(id, version string) error {
	if err := t.call("save", id+" "+version); err != nil {
		return err
	}
	flow := t.flows[id]
	flow.info.Version = version
	// As the real tenant, saving a version rewrites Bundle-Version.
	if old := bundleVersion(flow.files); old != "" {
		flow.files[manifestPath] = strings.Replace(flow.files[manifestPath], "Bundle-Version: "+old+"\r\n", "Bundle-Version: "+version+"\r\n", 1)
	}
	flow.info.ModifiedAt = t.tick()
	return nil
}

func (t *promoteTenant) ListConfigurations(id, version string) ([]Configuration, error) {
	if err := t.call("configurations", id); err != nil {
		return nil, err
	}
	var out []Configuration
	for k, v := range t.flows[id].params {
		out = append(out, Configuration{Key: k, Value: v, DataType: "xsd:string"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (t *promoteTenant) SetConfiguration(id string, c Configuration) error {
	if err := t.call("set", id+" "+c.Key); err != nil {
		return err
	}
	t.flows[id].params[c.Key] = c.Value
	return nil
}

func (t *promoteTenant) DeployArtifact(id string) error {
	if err := t.call("deploy", id); err != nil {
		return err
	}
	flow := t.flows[id]
	status := RuntimeStatusStarted
	if flow.deployTo != "" {
		status = flow.deployTo
	}
	flow.runtime = &RuntimeArtifact{ID: id, Version: flow.info.Version, Status: status, DeployedOn: t.tick().Format(runtimeDeployedOnLayout)}
	return nil
}

func (t *promoteTenant) RuntimeErrorInformation(id string) (string, error) {
	return "missing credential", t.call("error", id)
}

func (t *promoteTenant) ServiceEndpoints(id string) ([]EntryPoint, error) { return nil, nil }

func (t *promoteTenant) called(prefix string) bool {
	for _, c := range t.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// promoteSetup is a dev tenant running X 1.0.7 and a qua tenant running X 1.0.6.
func promoteSetup(t *testing.T) (*promoteTenant, *promoteTenant, PromoteOptions) {
	t.Helper()
	previous := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = previous })

	dev, qua := newPromoteTenant("dev"), newPromoteTenant("qua")
	dev.add("X", "Pay", "1.0.7", "new", map[string]string{"Endpoint": "https://dev"})
	dev.deploy("X")
	qua.add("X", "Pay", "1.0.6", "old", map[string]string{"Endpoint": "https://qua"})
	qua.deploy("X")
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	opts := PromoteOptions{From: "dev", To: "qua", BackupDir: t.TempDir(), Timeout: time.Second,
		Now: func() time.Time { now = now.Add(time.Second); return now }}
	return dev, qua, opts
}

func promote(t *testing.T, source IPromoteSource, target IPromoteTarget, opts PromoteOptions, ids ...string) ([]PromoteResult, string, error) {
	t.Helper()
	out := &bytes.Buffer{}
	results, err := PromoteArtifacts(source, target, ids, opts, out)
	return results, out.String(), err
}

func TestPromoteExisting(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	results, out, err := promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromotePromoted, results[0].State, out)
	require.Contains(t, out, "X 1.0.6 -> 1.0.7 on qua\n")
	require.Contains(t, out, "1 promoted, 0 created, 0 skipped, 0 refused, 0 failed")
	require.Contains(t, out, "Not deployed")

	flow := qua.flows["X"]
	require.Equal(t, "1.0.7", flow.info.Version)
	require.Equal(t, "new", flow.files["src/main/resources/script/a.groovy"])
	require.Equal(t, "https://qua", flow.params["Endpoint"])
	require.Equal(t, "1.0.6", flow.runtime.Version, "not deployed without --deploy")
	require.False(t, qua.called("set "), "nothing to write back: the upload kept the value")

	dir := filepath.Join(opts.BackupDir, "qua", "X")
	assertMode(t, dir, 0o700)
	zips, _ := filepath.Glob(filepath.Join(dir, "1.0.6-*.zip"))
	require.Len(t, zips, 1)
	assertMode(t, zips[0], 0o600)
	files, _ := qua.unzip(mustRead(t, zips[0]))
	require.Equal(t, "old", files["src/main/resources/script/a.groovy"])
	var record backupRecord
	require.NoError(t, json.Unmarshal(mustRead(t, strings.TrimSuffix(zips[0], ".zip")+".json"), &record))
	require.Equal(t, backupRecord{Artifact: "X", Package: "Pay", Version: "1.0.6", ReplacedBy: "1.0.7", PromotedFrom: "dev", Date: record.Date}, record)
	assertMode(t, filepath.Join(dir, lastPromotedFile), 0o600)
	require.False(t, dev.called("upload") || dev.called("save") || dev.called("set"), "the source is never changed")

	// Run twice: skipped, even though the target draft is newer than its deployment.
	results, out, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromoteSkipped, results[0].State, out)
	require.Contains(t, out, "X skipped: already at 1.0.7 on qua")
}

func TestPromoteWritesBackChangedParameters(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	// A tenant whose upload takes the values of the content.
	target := &resettingTenant{promoteTenant: qua}
	results, out, err := promote(t, dev, target, opts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromotePromoted, results[0].State)
	require.Equal(t, "https://qua", qua.flows["X"].params["Endpoint"])
	require.True(t, qua.called("set X Endpoint"))
}

// resettingTenant takes the parameter values of the uploaded content.
type resettingTenant struct{ *promoteTenant }

func (r *resettingTenant) UploadArtifact(artifact Artifact, name string, content []byte) error {
	if err := r.promoteTenant.UploadArtifact(artifact, name, content); err != nil {
		return err
	}
	_, params := r.unzip(content)
	r.flows[artifact.ID].params = params
	return nil
}

func TestPromoteDeploy(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	opts.Deploy = true
	_, out, err := promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Contains(t, out, "X 1.0.6 -> 1.0.7 on qua, deployed\n")
	require.Equal(t, "1.0.7", qua.flows["X"].runtime.Version)
	require.NotContains(t, out, "Not deployed")

	dev, qua, opts = promoteSetup(t)
	opts.Deploy = true
	qua.flows["X"].deployTo = RuntimeStatusError
	results, out, err := promote(t, dev, qua, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteFailed, results[0].State)
	require.Contains(t, out, "deployment failed")
	require.Contains(t, out, "missing credential")
}

func TestPromoteSourceRefusals(t *testing.T) {
	cases := map[string]struct {
		setup   func(dev *promoteTenant, opts *PromoteOptions)
		message string
	}{
		"not found":     {func(dev *promoteTenant, _ *PromoteOptions) { delete(dev.flows, "X") }, "not found on dev"},
		"not deployed":  {func(dev *promoteTenant, _ *PromoteOptions) { dev.flows["X"].runtime = nil }, "not deployed on dev; give --version 1.0.7"},
		"other version": {func(dev *promoteTenant, _ *PromoteOptions) { dev.flows["X"].runtime.Version = "1.0.5" }, "dev runs version 1.0.5 but its current version is 1.0.7"},
		"draft edited":  {func(dev *promoteTenant, _ *PromoteOptions) { dev.edit("X", "wip") }, "its draft on dev was modified after its deployment"},
		"unknown date":  {func(dev *promoteTenant, _ *PromoteOptions) { dev.flows["X"].runtime.DeployedOn = "" }, "cannot tell"},
		"wrong version": {func(_ *promoteTenant, opts *PromoteOptions) { opts.Version = "1.0.8" }, "its current version on dev is 1.0.7, not 1.0.8"},
		"saved during": {func(dev *promoteTenant, _ *PromoteOptions) {
			dev.onDownload = func(id string) { dev.edit(id, "during") }
		}, "changed on dev during the promotion"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dev, qua, opts := promoteSetup(t)
			c.setup(dev, &opts)
			results, out, err := promote(t, dev, qua, opts, "X")
			require.ErrorIs(t, err, ErrPromoteFailed)
			require.Equal(t, PromoteRefused, results[0].State)
			require.Contains(t, out, c.message)
			require.False(t, qua.called("upload"))
			require.Equal(t, "1.0.6", qua.flows["X"].info.Version)
		})
	}
}

func TestPromoteVersionAllowsUndeployed(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	dev.flows["X"].runtime = nil
	opts.Version = "1.0.7"
	_, out, err := promote(t, dev, qua, opts, "X")
	require.NoError(t, err, out)
	require.Equal(t, "1.0.7", qua.flows["X"].info.Version)
}

func TestPromoteChangedOnTarget(t *testing.T) {
	// No record: the draft changed after the deployment on the target.
	dev, qua, opts := promoteSetup(t)
	qua.edit("X", "hotfix")
	results, out, err := promote(t, dev, qua, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteRefused, results[0].State)
	require.Contains(t, out, "its draft was modified after its deployment; promote with --force")
	require.Equal(t, "hotfix", qua.flows["X"].files["src/main/resources/script/a.groovy"])

	opts.Force = true
	results, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromotePromoted, results[0].State)
	zips, _ := filepath.Glob(filepath.Join(opts.BackupDir, "qua", "X", "*.zip"))
	require.Len(t, zips, 1, "forced, but backed up")

	// No record, target not deployed: nothing can tell, the promotion goes on.
	dev, qua, opts = promoteSetup(t)
	qua.flows["X"].runtime = nil
	qua.edit("X", "hotfix")
	results, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromotePromoted, results[0].State)

	// With a record: a change after the promotion is detected without deployment.
	dev, qua, opts = promoteSetup(t)
	_, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	qua.edit("X", "hotfix")
	dev.edit("X", "1.0.8 work")
	dev.flows["X"].info.Version = "1.0.8"
	dev.deploy("X")
	results, out, err = promote(t, dev, qua, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteRefused, results[0].State)
	require.Contains(t, out, "changed since inco promoted 1.0.7 there")

	// With a record and no change: promoted, though the draft is newer than the deployment.
	dev, qua, opts = promoteSetup(t)
	_, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	dev.edit("X", "1.0.8 work")
	dev.flows["X"].info.Version = "1.0.8"
	dev.deploy("X")
	results, out, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err, out)
	require.Contains(t, out, "X 1.0.7 -> 1.0.8 on qua")
}

func TestPromoteCreates(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	delete(qua.flows, "X")
	delete(qua.packages, "Pay")
	opts.Deploy = true
	results, out, err := promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromoteCreated, results[0].State)
	require.Contains(t, out, "X created: 1.0.7 on qua, in new package Pay, with the parameter values of dev; configure its parameters on qua, then deploy it")
	require.Equal(t, PackageInfo{ID: "Pay", Name: "Pay name", ShortText: "Pay short", Description: "Pay description"}, qua.packages["Pay"])
	flow := qua.flows["X"]
	require.Equal(t, "Pay", flow.info.PackageID)
	require.Equal(t, "X name", flow.info.Name)
	require.Equal(t, "1.0.7", flow.info.Version)
	require.Equal(t, "https://dev", flow.params["Endpoint"])
	require.Nil(t, flow.runtime, "never deployed on creation")
	require.False(t, qua.called("deploy"))
	require.Contains(t, out, "0 promoted, 1 created")

	// Package already there.
	dev, qua, opts = promoteSetup(t)
	delete(qua.flows, "X")
	_, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.False(t, qua.called("create-package"))

	// Created, then promoted again: skipped, though the tenant rewrote the manifest.
	_, out, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	require.Contains(t, out, "X skipped: already at 1.0.7")

	// The source changes: promoted, not refused as a change by hand.
	dev.edit("X", "1.0.8 work")
	dev.flows["X"].info.Version = "1.0.8"
	dev.deploy("X")
	results, out, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err, out)
	require.Equal(t, PromotePromoted, results[0].State)

	// A change by hand after a creation is still detected.
	dev, qua, opts = promoteSetup(t)
	delete(qua.flows, "X")
	_, _, err = promote(t, dev, qua, opts, "X")
	require.NoError(t, err)
	qua.edit("X", "hotfix")
	results, out, err = promote(t, dev, qua, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteRefused, results[0].State, out)
}

func TestPromoteFailures(t *testing.T) {
	steps := map[string]string{
		"designtime X": "reading X on qua", "download X": "downloading X from qua", "configurations X": "reading the parameters",
		"upload X": "uploading to qua", "save X 1.0.7": "saving version 1.0.7", "deploy X": "deployment failed",
	}
	for call, message := range steps {
		t.Run(call, func(t *testing.T) {
			dev, qua, opts := promoteSetup(t)
			opts.Deploy = true
			dev.add("Y", "Pay", "2.0.0", "y", nil)
			dev.deploy("Y")
			qua.add("Y", "Pay", "1.9.0", "y-old", nil)
			qua.deploy("Y")
			qua.failOn[call] = errors.New("boom")
			results, out, err := promote(t, dev, qua, opts, "X", "Y")
			require.ErrorIs(t, err, ErrPromoteFailed)
			require.Equal(t, PromoteFailed, results[0].State, out)
			require.Contains(t, out, message)
			require.Contains(t, out, "boom")
			require.Equal(t, PromotePromoted, results[1].State, "the next iFlow is still promoted")
			require.Contains(t, out, "1 promoted, 0 created, 0 skipped, 0 refused, 1 failed")
		})
	}
}

func TestPromoteParametersWriteBackFails(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	opts.Deploy = true
	qua.failOn["set X Endpoint"] = errors.New("refused")
	target := &resettingTenant{promoteTenant: qua}
	results, out, err := promote(t, dev, target, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteFailed, results[0].State)
	require.Contains(t, out, "writing back the parameters Endpoint failed")
	require.NotContains(t, out, "https://qua", "values are never printed")
	require.False(t, qua.called("deploy"))
	files, _ := filepath.Glob(filepath.Join(opts.BackupDir, "qua", "X", "*.parameters.json"))
	require.Len(t, files, 1)
	assertMode(t, files[0], 0o600)
	require.Contains(t, string(mustRead(t, files[0])), "https://qua")
}

func TestPromoteBackupNotWritable(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	locked := filepath.Join(opts.BackupDir, "qua", "X")
	require.NoError(t, os.MkdirAll(locked, 0o700))
	skipReadOnlyFolders(t)
	require.NoError(t, os.Chmod(locked, 0o500))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	results, out, err := promote(t, dev, qua, opts, "X")
	require.ErrorIs(t, err, ErrPromoteFailed)
	require.Equal(t, PromoteFailed, results[0].State)
	require.Contains(t, out, "backup of X 1.0.6, nothing changed on qua")
	require.False(t, qua.called("upload"))
}

func TestPromoteConnectionErrors(t *testing.T) {
	dev, qua, opts := promoteSetup(t)
	qua.failOn["csrf"] = errors.New("forbidden")
	_, err := PromoteArtifacts(dev, qua, []string{"X"}, opts, &bytes.Buffer{})
	require.ErrorContains(t, err, "connecting to qua: forbidden")
	require.False(t, qua.called("designtime"))
}

func TestPromoteAs(t *testing.T) {
	dev, _, opts := promoteSetup(t)
	opts.To = "dev"
	opts.AsID, opts.AsPackage = "X_Promoted", "PromoteTest"
	results, out, err := promote(t, dev, dev, opts, "X")
	require.NoError(t, err)
	require.Equal(t, PromoteCreated, results[0].State)
	require.Contains(t, out, "X_Promoted (from X) created: 1.0.7 on dev, in new package PromoteTest")
	require.Equal(t, PackageInfo{ID: "PromoteTest", Name: "PromoteTest", ShortText: "PromoteTest"}, dev.packages["PromoteTest"])
	copied := dev.flows["X_Promoted"]
	require.Equal(t, "X_Promoted", copied.info.Name)
	require.Contains(t, copied.files[manifestPath], "Bundle-SymbolicName: X_Promoted; singleton:=true\r\n")
	require.Contains(t, copied.files[manifestPath], "Bundle-Name: X_Promoted\r\n")
	require.Equal(t, "<projectDescription><name>X_Promoted</name></projectDescription>", copied.files[".project"])
	require.Equal(t, "1.0.7", dev.flows["X"].info.Version)
	require.Contains(t, dev.flows["X"].files[manifestPath], "Bundle-SymbolicName: X;")
	require.Equal(t, []string{"token ", "csrf "}, dev.calls[:2], "one client for both sides")

	_, out, err = promote(t, dev, dev, opts, "X")
	require.NoError(t, err)
	require.Contains(t, out, "X_Promoted (from X) skipped: already at 1.0.7 on dev")
	_, err = os.Stat(filepath.Join(opts.BackupDir, "dev", "X_Promoted", lastPromotedFile))
	require.NoError(t, err)
}

func TestPromoteFingerprint(t *testing.T) {
	base := map[string]string{
		manifestPath: "Bundle-SymbolicName: X\n", "metainfo.prop": "#Mon Dec 01\ndescription=x\n",
		promoteParametersPath: "Endpoint=a\n", "src/main/resources/script/a.groovy": "s",
	}
	with := func(name, value string) []byte {
		files := map[string]string{}
		for k, v := range base {
			files[k] = v
		}
		files[name] = value
		return buildZip(t, files)
	}
	fp := func(content []byte) string {
		f, err := promoteFingerprint(content)
		require.NoError(t, err)
		return f
	}
	reference := fp(buildZip(t, base))
	require.Equal(t, reference, fp(with(promoteParametersPath, "Endpoint=b\n")))
	require.Equal(t, reference, fp(with("metainfo.prop", "#Tue Dec 29\ndescription=x\n")))
	require.NotEqual(t, reference, fp(with("metainfo.prop", "#Mon Dec 01\ndescription=y\n")))
	require.NotEqual(t, reference, fp(with("src/main/resources/script/a.groovy", "t")))
	_, err := promoteFingerprint([]byte("not a zip"))
	require.Error(t, err)
}

func TestRenameContent(t *testing.T) {
	long := strings.Repeat("A", 60)
	content := buildZip(t, map[string]string{
		manifestPath: "Manifest-Version: 1.0\r\nBundle-Name: Old\r\nBundle-SymbolicName: Old; singleton:=t\r\n rue\r\nBundle-Version: 1.0.0\r\nOrigin-Bundle-Name: Old\r\nOrigin-Bundle-SymbolicName: Old\r\n",
		".project":   "<p><name>Old</name><buildSpec><name>keep</name></buildSpec></p>",
		"a.txt":      "Old",
	})
	renamed, err := renameContent(content, long)
	require.NoError(t, err)
	files := zipContents(t, renamed)
	manifest := files[manifestPath]
	require.Contains(t, manifest, "Manifest-Version: 1.0\r\n")
	require.Contains(t, manifest, "Bundle-Version: 1.0.0\r\n")
	joined := strings.ReplaceAll(manifest, "\r\n ", "")
	require.Contains(t, joined, "\nBundle-Name: "+long+"\r\n")
	require.Contains(t, joined, "Origin-Bundle-Name: "+long+"\r\n")
	require.Contains(t, joined, "Origin-Bundle-SymbolicName: "+long+"\r\n")
	require.NotContains(t, joined, "Old")
	require.Contains(t, joined, "Bundle-SymbolicName: "+long+"; singleton:=true\r\n")
	for _, line := range strings.Split(manifest, "\r\n") {
		require.LessOrEqual(t, len(line), 72)
	}
	require.Equal(t, "<p><name>"+long+"</name><buildSpec><name>keep</name></buildSpec></p>", files[".project"])
	require.Equal(t, "Old", files["a.txt"])

	_, err = renameContent(buildZip(t, map[string]string{"a.txt": "x"}), "N")
	require.ErrorContains(t, err, "no META-INF/MANIFEST.MF")
}

func TestBackupsPruned(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "p", "X")
	start := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	for i := 0; i < BackupsKept+3; i++ {
		version := fmt.Sprintf("1.0.%d", i)
		base, err := writeBackup(dir, []byte("zip"), backupRecord{Version: version}, start.Add(time.Duration(i)*time.Hour))
		require.NoError(t, err)
		require.NoError(t, writePrivateJSON(base+".parameters.json", map[string]string{}))
	}
	zips, _ := filepath.Glob(filepath.Join(dir, "*.zip"))
	require.Len(t, zips, BackupsKept)
	jsons, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	require.Len(t, jsons, 2*BackupsKept)
	_, err := os.Stat(filepath.Join(dir, "1.0.2-20261229T110000Z.zip"))
	require.ErrorIs(t, err, os.ErrNotExist, "1.0.10 sorts before 1.0.2 by name, so the date decides")
	_, err = os.Stat(filepath.Join(dir, "1.0.3-20261229T120000Z.zip"))
	require.NoError(t, err)
}

func TestValidatePromoteNames(t *testing.T) {
	require.NoError(t, ValidatePackageID("Promote_Test2"))
	require.ErrorContains(t, ValidatePackageID("Promote-Test"), "only letters, digits and _")
	require.NoError(t, ValidatePromoteTargetPath("clientA_prod", []string{"Payment_Inbound", "a.b-c"}))
	require.Error(t, ValidatePromoteTargetPath("..", nil))
	require.Error(t, ValidatePromoteTargetPath("p", []string{"a/b"}))
}

// assertMode checks the Unix mode of path. Windows does not apply Unix
// modes, so it only checks that path exists there.
func assertMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS == "windows" {
		return
	}
	require.Equal(t, mode, info.Mode().Perm(), path)
}

// skipReadOnlyFolders skips a test that relies on a folder with mode 500:
// root writes in it, and Windows does not apply Unix modes.
func skipReadOnlyFolders(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not apply Unix modes to folders")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes in a read-only folder")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}
