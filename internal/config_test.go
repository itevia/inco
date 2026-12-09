package internal

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadConfigWithoutArtifacts(t *testing.T) {
	cfg := LoadConfig([]byte(`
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
	require.Equal(t, []string{"tools/runTests.groovy"}, cfg.TestPaths)
	require.Len(t, cfg.UploadScripts, 1)
	require.Empty(t, cfg.Artifacts)
}

func TestLoadConfigWithArtifacts(t *testing.T) {
	cfg := LoadConfig([]byte(`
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
	cfg := LoadConfig([]byte(`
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
		{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: &E2EDeployment{
			ID: "MyIflow_E2E", Package: "MyPackageE2E",
			Parameters: map[string]string{"receiver_address": "https://mock.example/flows"},
		}},
		{ID: "MyMock", Package: "MyPackageE2E", Version: "active", Purpose: PurposeE2E},
		{ID: "MyLive", Package: "MyPackage", Version: "active", E2ELive: true},
	}, cfg.Artifacts)
	require.False(t, cfg.Artifacts[0].E2ELive)
}

func TestArtifactValidateE2E(t *testing.T) {
	copyOf := func(id, pkg string) Artifact {
		return Artifact{ID: "MyIflow", Package: "MyPackage", Version: "active", E2E: &E2EDeployment{ID: id, Package: pkg}}
	}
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
		{"BaseValidation", Artifact{ID: "MyIflow", Package: "MyPackage", E2E: &E2EDeployment{ID: "x", Package: "y"}}, false},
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
