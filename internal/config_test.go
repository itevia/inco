package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The obsolete keys testPaths and uploadScripts no longer prevent loading.
func TestLoadConfigWithoutArtifacts(t *testing.T) {
	cfg := mustLoadConfig(t, []byte(`
tokenURL: https://token
url: https://api
testPaths:
  - tools/runTests.groovy
uploadScripts:
  - id: iflow1
    version: active
    scripts:
      - id: script1.groovy
        type: groovy
        path: src/script1.groovy
`))
	require.Equal(t, "https://token", cfg.IntegrationSuiteTokenURL)
	require.Equal(t, "https://api", cfg.IntegrationSuiteAPIURL)
	require.Empty(t, cfg.Artifacts)
}

func TestLoadConfigWithArtifacts(t *testing.T) {
	cfg := mustLoadConfig(t, []byte(`
url: https://api
artifacts:
  - id: MyIflow
    package: MyPackage
    version: active
  - id: Other
    package: MyPackage
    version: 1.0.3
`))
	require.Equal(t, []Artifact{
		{ID: "MyIflow", Package: "MyPackage", Version: "active"},
		{ID: "Other", Package: "MyPackage", Version: "1.0.3"},
	}, cfg.Artifacts)
}

func TestArtifactValidate(t *testing.T) {
	tests := []struct {
		name     string
		artifact Artifact
		valid    bool
	}{
		{"Valid", Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active"}, true},
		{"ValidVersion", Artifact{ID: "My.Iflow", Package: "My_Package", Version: "1.0.3"}, true},
		{"MissingID", Artifact{Package: "p", Version: "active"}, false},
		{"MissingPackage", Artifact{ID: "i", Version: "active"}, false},
		{"MissingVersion", Artifact{ID: "i", Package: "p"}, false},
		{"PackageTraversal", Artifact{ID: "i", Package: "../outside", Version: "active"}, false},
		{"PackageDotDot", Artifact{ID: "i", Package: "..", Version: "active"}, false},
		{"IDSlash", Artifact{ID: "a/b", Package: "p", Version: "active"}, false},
		{"IDBackslash", Artifact{ID: `a\b`, Package: "p", Version: "active"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.artifact.Validate()
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrInvalidArtifact)
			}
		})
	}
}

func TestLoadConfigWithE2E(t *testing.T) {
	cfg := mustLoadConfig(t, []byte(`
artifacts:
  - id: MyIflow
    package: MyPackage
    version: active
    e2e:
      id: MyIflow_E2E
      package: MyPackageE2E
      parameters:
        receiver_address: "https://mock.example/flows"
  - id: MyMock
    package: MyPackageE2E
    version: active
    purpose: e2e
  - id: MyLive
    package: MyPackage
    version: active
    e2e_live: true
`))
	require.Equal(t, []Artifact{
		{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: E2ECopies{{
			ID: "MyIflow_E2E", Package: "MyPackageE2E",
			Parameters: map[string]string{"receiver_address": "https://mock.example/flows"},
		}}},
		{ID: "MyMock", Package: "MyPackageE2E", Version: "active", Purpose: PurposeE2E},
		{ID: "MyLive", Package: "MyPackage", Version: "active", E2ELive: true},
	}, cfg.Artifacts)
	require.False(t, cfg.Artifacts[0].E2ELive)
}

func TestArtifactValidateE2E(t *testing.T) {
	copyOf := func(id, pkg string) Artifact {
		return Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: E2ECopies{{ID: id, Package: pkg}}}
	}
	withCopies := func(live bool, copies ...E2ECopy) Artifact {
		return Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2ELive: live, E2E: copies}
	}
	mockCopy := E2ECopy{ID: "MyIflow_E2E", Package: "MyPackageE2E"}
	liveCopy := E2ECopy{ID: "MyIflow_Live", Package: "MyPackageE2E", Suite: SuiteLive}
	tests := []struct {
		name     string
		artifact Artifact
		valid    bool
	}{
		{"ValidCopy", copyOf("MyIflow_E2E", "MyPackageE2E"), true},
		{"ValidMock", Artifact{ID: "MyMock", Package: "MyPackageE2E", Version: "active", Purpose: "e2e"}, true},
		{"ValidPlain", Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active"}, true},
		{"MissingE2EID", copyOf("", "MyPackageE2E"), false},
		{"MissingE2EPackage", copyOf("MyIflow_E2E", ""), false},
		{"E2EIDSlash", copyOf("a/b", "MyPackageE2E"), false},
		{"E2EIDBackslash", copyOf(`a\b`, "MyPackageE2E"), false},
		{"E2EIDDotDot", copyOf("..", "MyPackageE2E"), false},
		{"E2EPackageSlash", copyOf("MyIflow_E2E", "a/b"), false},
		{"E2EPackageDotDot", copyOf("MyIflow_E2E", "../x"), false},
		{"SameID", copyOf("MyIflow", "MyPackageE2E"), false},
		{"SamePackage", copyOf("MyIflow_E2E", "MyPackage"), false},
		{"UnknownPurpose", Artifact{ID: "MyMock", Package: "p", Version: "active", Purpose: "mock"}, false},
		{"PurposeAndE2E", func() Artifact { a := copyOf("MyIflow_E2E", "MyPackageE2E"); a.Purpose = "e2e"; return a }(), false},
		{"ValidLive", Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2ELive: true}, true},
		{"ValidCopyAndLive", func() Artifact { a := copyOf("MyIflow_E2E", "MyPackageE2E"); a.E2ELive = true; return a }(), true},
		{"PurposeAndLive", Artifact{ID: "MyMock", Package: "MyPackageE2E", Version: "active", Purpose: "e2e", E2ELive: true}, false},
		{"BaseValidation", Artifact{ID: "MyIflow", Package: "MyPackage", E2E: E2ECopies{{ID: "x", Package: "y"}}}, false},
		{"ValidMockAndLiveCopies", withCopies(false, mockCopy, liveCopy), true},
		{"ValidLiveCopyOnly", withCopies(false, liveCopy), true},
		{"ValidExplicitMockSuite", withCopies(false, E2ECopy{ID: "MyIflow_E2E", Package: "MyPackageE2E", Suite: SuiteMock}), true},
		{"ValidMockCopyAndLiveOriginal", withCopies(true, mockCopy), true},
		{"LiveOriginalAndLiveCopy", withCopies(true, mockCopy, liveCopy), false},
		{"UnknownCopySuite", withCopies(false, E2ECopy{ID: "MyIflow_E2E", Package: "MyPackageE2E", Suite: "smoke"}), false},
		{"TwoCopiesInDefaultSuite", withCopies(false, mockCopy, E2ECopy{ID: "MyIflow_E2E2", Package: "MyPackageE2E"}), false},
		{"TwoLiveCopies", withCopies(false, liveCopy, E2ECopy{ID: "MyIflow_Live2", Package: "MyPackageE2E", Suite: SuiteLive}), false},
		{"TwoCopiesSameID", withCopies(false, mockCopy, E2ECopy{ID: "MyIflow_E2E", Package: "MyPackageE2E", Suite: SuiteLive}), false},
		{"EmptyCopyList", Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: E2ECopies{}}, false},
		{"SecondCopySameIDAsOriginal", withCopies(false, mockCopy, E2ECopy{ID: "MyIflow", Package: "MyPackageE2E", Suite: SuiteLive}), false},
		{"SecondCopySamePackage", withCopies(false, mockCopy, E2ECopy{ID: "MyIflow_Live", Package: "MyPackage", Suite: SuiteLive}), false},
		{"SecondCopyMissingPackage", withCopies(false, mockCopy, E2ECopy{ID: "MyIflow_Live", Suite: SuiteLive}), false},
		{"SecondCopyIDDotDot", withCopies(false, mockCopy, E2ECopy{ID: "..", Package: "MyPackageE2E", Suite: SuiteLive}), false},
		{"PurposeAndLiveCopy", func() Artifact { a := withCopies(false, liveCopy); a.Purpose = "e2e"; return a }(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.artifact.ValidateE2E()
			if tt.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrInvalidArtifact)
			}
		})
	}
}

func TestLoadConfigE2EForms(t *testing.T) {
	load := func(e2e string) Artifact {
		t.Helper()
		cfg := mustLoadConfig(t, []byte("artifacts:\n  - id: MyIflow\n    package: MyPackage\n    version: active\n"+e2e))
		require.Len(t, cfg.Artifacts, 1)
		return cfg.Artifacts[0]
	}
	t.Run("SingleObjectIsOneMockCopy", func(t *testing.T) {
		a := load("    e2e:\n      id: MyIflow_E2E\n      package: MyPackageE2E\n")
		require.Equal(t, E2ECopies{{ID: "MyIflow_E2E", Package: "MyPackageE2E"}}, a.E2E)
		require.Equal(t, SuiteMock, a.E2E[0].SuiteOrDefault())
		require.NoError(t, a.ValidateE2E())
	})
	t.Run("ListOfCopies", func(t *testing.T) {
		a := load(`    e2e:
      - id: MyIflow_E2E
        package: MyPackageE2E
        parameters:
          receiver_address: "https://mock.example/flows"
      - id: MyIflow_Live
        package: MyPackageE2E
        suite: live
        parameters:
          sender_path: /live/orders
`)
		require.Equal(t, E2ECopies{
			{ID: "MyIflow_E2E", Package: "MyPackageE2E", Parameters: map[string]string{"receiver_address": "https://mock.example/flows"}},
			{ID: "MyIflow_Live", Package: "MyPackageE2E", Suite: SuiteLive, Parameters: map[string]string{"sender_path": "/live/orders"}},
		}, a.E2E)
		require.Equal(t, SuiteMock, a.E2E[0].SuiteOrDefault())
		require.Equal(t, SuiteLive, a.E2E[1].SuiteOrDefault())
		require.NoError(t, a.ValidateE2E())
	})
	t.Run("AbsentIsNil", func(t *testing.T) {
		a := load("")
		require.Nil(t, a.E2E)
		require.NoError(t, a.ValidateE2E())
	})
	t.Run("EmptyListIsInvalid", func(t *testing.T) {
		a := load("    e2e: []\n")
		require.NotNil(t, a.E2E)
		require.Empty(t, a.E2E)
		require.ErrorIs(t, a.ValidateE2E(), ErrInvalidArtifact)
	})
	t.Run("ScalarIsInvalid", func(t *testing.T) {
		a := load("    e2e: MyIflow_E2E\n")
		require.Equal(t, "MyIflow", a.ID)
		err := a.ValidateE2E()
		require.ErrorIs(t, err, ErrInvalidArtifact)
		require.ErrorContains(t, err, "object or a list of objects")
	})
	t.Run("ListOfScalarsIsInvalid", func(t *testing.T) {
		a := load("    e2e:\n      - MyIflow_E2E\n")
		require.ErrorIs(t, a.ValidateE2E(), ErrInvalidArtifact)
	})
	t.Run("OriginalAndLiveCopyMessage", func(t *testing.T) {
		a := load("    e2e_live: true\n    e2e:\n      - id: MyIflow_Live\n        package: MyPackageE2E\n        suite: live\n")
		err := a.ValidateE2E()
		require.ErrorIs(t, err, ErrInvalidArtifact)
		require.ErrorContains(t, err, "either the original or a copy")
	})
}

func TestParseSuites(t *testing.T) {
	suites, err := ParseSuites("")
	require.NoError(t, err)
	require.Equal(t, []string{SuiteMock, SuiteLive}, suites)
	suites, err = ParseSuites("live")
	require.NoError(t, err)
	require.Equal(t, []string{SuiteLive}, suites)
	suites, err = ParseSuites("mock")
	require.NoError(t, err)
	require.Equal(t, []string{SuiteMock}, suites)
	_, err = ParseSuites("smoke")
	require.ErrorIs(t, err, ErrUnknownSuite)
	require.ErrorContains(t, err, "mock, live")
}

// docsManifests returns the YAML blocks of the documentation that hold an
// inco.yaml, by file.
func docsManifests(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "docs", "*", "*.md"))
	require.NoError(t, err)
	top, err := filepath.Glob(filepath.Join("..", "docs", "*.md"))
	require.NoError(t, err)
	blocks := map[string][]string{}
	for _, file := range append(files, top...) {
		content, err := os.ReadFile(file)
		require.NoError(t, err)
		parts := strings.Split(string(content), "```yaml\n")
		for _, part := range parts[1:] {
			block := part[:strings.Index(part, "```")]
			if strings.HasPrefix(block, "artifacts:") || strings.HasPrefix(block, "tokenURL:") {
				blocks[file] = append(blocks[file], block)
			}
		}
	}
	return blocks
}

// docsE2EManifest returns the end-to-end manifest example of the documentation.
func docsE2EManifest(t *testing.T) string {
	t.Helper()
	for _, block := range docsManifests(t)[filepath.Join("..", "docs", "concepts", "manifest.md")] {
		if strings.Contains(block, "<SECURED IFLOW ID>") {
			return block
		}
	}
	t.Fatal("end-to-end manifest example not found in docs/concepts/manifest.md")
	return ""
}

// TestDocsManifestExample keeps the manifest example of the documentation loadable and valid.
func TestDocsManifestExample(t *testing.T) {
	block := docsE2EManifest(t)

	cfg := mustLoadConfig(t, []byte(block))
	require.Len(t, cfg.Artifacts, 3)
	for _, a := range cfg.Artifacts {
		require.NoError(t, a.ValidateE2E(), a.ID)
	}
	secured := cfg.Artifacts[1]
	require.Len(t, secured.E2E, 2)
	require.Equal(t, SuiteMock, secured.E2E[0].SuiteOrDefault())
	require.Equal(t, SuiteLive, secured.E2E[1].SuiteOrDefault())
	var ids []string
	for _, p := range SelectE2E(cfg.Artifacts, []string{SuiteLive}) {
		ids = append(ids, p.ID())
	}
	require.Equal(t, []string{"<SECURED IFLOW ID>_Live"}, ids)
}

func TestObsoleteKeys(t *testing.T) {
	tests := []struct {
		name string
		data string
		want []string
	}{
		{name: "Both", data: "uploadScripts: []\ntestPaths:\n  - a.groovy\nurl: https://api\n", want: []string{"testPaths", "uploadScripts"}},
		{name: "OneKey", data: "url: https://api\nuploadScripts:\n  - id: x\n", want: []string{"uploadScripts"}},
		{name: "EmptyValue", data: "testPaths: []\n", want: []string{"testPaths"}},
		{name: "NullValue", data: "testPaths:\n", want: []string{"testPaths"}},
		{name: "None", data: "url: https://api\nartifacts: []\n", want: nil},
		{name: "Nested", data: "artifacts:\n  - id: x\n    testPaths: [a]\n", want: nil},
		{name: "InvalidYAML", data: "testPaths: [\n", want: nil},
		{name: "Empty", data: "", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ObsoleteKeys([]byte(tt.data)))
		})
	}
}

// mustLoadConfig decodes a manifest that the test expects to be readable.
func mustLoadConfig(t *testing.T, data []byte) Config {
	t.Helper()
	cfg, err := LoadConfig(data)
	require.NoError(t, err)
	return cfg
}

func TestLoadConfigUnreadable(t *testing.T) {
	for name, tt := range map[string]struct{ data, line string }{
		"Indentation": {data: "artifacts:\n  - id: A\n   package: P\n", line: "[3:"},
		"WrongType":   {data: "artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e_live: oui\n", line: "[5:"},
		"NotAList":    {data: "artifacts: hello\n", line: "[1:"},
		"RootList":    {data: "- a\n- b\n", line: "[1:"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadConfig([]byte(tt.data))
			require.ErrorIs(t, err, ErrUnreadableManifest)
			require.ErrorContains(t, err, "inco.yaml")
			require.ErrorContains(t, err, tt.line)
		})
	}
	for name, data := range map[string]string{
		"Empty":      "",
		"UnknownKey": "artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e_lve: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadConfig([]byte(data))
			require.NoError(t, err)
		})
	}
}
