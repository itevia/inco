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
