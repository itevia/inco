package internal

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// findings returns the findings of data as "line path: message" strings.
func findings(t *testing.T, data string) []string {
	t.Helper()
	out := []string{}
	for _, f := range ValidateManifest([]byte(data)).Findings {
		text := f.Message
		if f.Path != "" {
			text = f.Path + ": " + text
		}
		if f.Warning {
			text = "warning: " + text
		}
		out = append(out, fmt.Sprintf("%02d %s", f.Line, text))
	}
	return out
}

func TestValidateManifestSyntaxError(t *testing.T) {
	got := ValidateManifest([]byte("artifacts:\n  - id: A\n   package: P\n"))
	require.Len(t, got.Findings, 1)
	require.Equal(t, 3, got.Findings[0].Line)
	require.Contains(t, got.Findings[0].Message, "invalid YAML")
	require.NotContains(t, got.Findings[0].Message, "\n")
}

func TestValidateManifestUnknownKeys(t *testing.T) {
	data := "" +
		"url: x\n" + //1
		"tokenUrl: y\n" + //2
		"artifacts:\n" + //3
		"  - id: A\n" + //4
		"    pakage: P\n" + //5
		"    version: active\n" + //6
		"    e2e_lve: true\n" + //7
		"  - id: B\n" + //8
		"    package: P\n" + //9
		"    version: active\n" + //10
		"    e2e:\n" + //11
		"      - id: B_E2E\n" + //12
		"        package: Q\n" + //13
		"        suit: live\n" //14
	require.Equal(t, []string{
		`02 unknown key "tokenUrl"`,
		`04 artifacts[0]: id, package and version are required (id="A", package="", version="active")`,
		`05 artifacts[0]: unknown key "pakage"`,
		`07 artifacts[0]: unknown key "e2e_lve"`,
		`14 artifacts[1].e2e[0]: unknown key "suit"`,
	}, findings(t, data))
}

func TestValidateManifestTypes(t *testing.T) {
	for name, tt := range map[string]struct{ data, want string }{
		"RootList":      {"- a\n- b\n", "01 the root must be a mapping of keys"},
		"ArtifactsText": {"artifacts: hello\n", "01 artifacts: must be a list of entries"},
		"EntryText":     {"artifacts:\n  - hello\n", "02 artifacts[0]: must be a mapping with id, package and version"},
		"E2ELive":       {"artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e_live: oui\n", "05 artifacts[0].e2e_live: must be true or false"},
		"E2E":           {"artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e: 3\n", "05 artifacts[0].e2e: must be a mapping or a list of mappings"},
		"Parameters":    {"artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e:\n      id: B\n      package: Q\n      parameters: [a]\n", "08 artifacts[0].e2e.parameters: must be a mapping of parameter names to values"},
		"ParameterList": {"artifacts:\n  - id: A\n    package: P\n    version: active\n    e2e:\n      id: B\n      package: Q\n      parameters:\n        x: [1]\n", "09 artifacts[0].e2e.parameters.x: must be a single value, not a list or a mapping"},
		"ID":            {"artifacts:\n  - id: [A]\n    package: P\n    version: active\n", "02 artifacts[0].id: must be a single value, not a list or a mapping"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, []string{tt.want}, findings(t, tt.data))
		})
	}
}

func TestValidateManifestObsoleteKeys(t *testing.T) {
	got := ValidateManifest([]byte("testPaths: [a]\nartifacts:\n  - id: A\n    package: P\n    version: active\n"))
	require.Equal(t, 0, got.Errors())
	require.Equal(t, []string{"01 warning: testPaths is no longer used by inco: remove it"}, findings(t, "testPaths: [a]\nartifacts: []\n"))
}

func TestValidateManifestRules(t *testing.T) {
	data := "" +
		"artifacts:\n" + //1
		"  - id: Payment_Inbound\n" + //2
		"    package: P\n" + //3
		"    version: 1.0\n" + //4
		"  - id: Mock\n" + //5
		"    package: E2E\n" + //6
		"    version: active\n" + //7
		"    purpose: e2e\n" + //8
		"    e2e:\n" + //9
		"      id: Mock_E2E\n" + //10
		"      package: Other\n" + //11
		"  - id: Payment_Inbound\n" + //12
		"    package: P\n" + //13
		"    version: 1.0.7\n" + //14
		"  - id: Outbound\n" + //15
		"    package: P\n" + //16
		"    version: active\n" + //17
		"    e2e:\n" + //18
		"      - id: Payment_Inbound\n" + //19
		"        package: E2E\n" + //20
		"      - id: Shared_E2E\n" + //21
		"        package: E2E\n" + //22
		"        suite: live\n" + //23
		"  - id: Other\n" + //24
		"    package: P\n" + //25
		"    version: active\n" + //26
		"    e2e:\n" + //27
		"      id: Shared_E2E\n" + //28
		"      package: E2E\n" + //29
		"  - id: ../x\n" + //30
		"    package: P\n" + //31
		"    version: active\n" //32
	require.Equal(t, []string{
		`04 artifacts[0]: version "1.0" must be "active" or x.y.z, such as 1.0.7`,
		`05 artifacts[1]: Mock has both purpose "e2e" and an e2e block`,
		`12 artifacts[2]: id "Payment_Inbound" is already declared at line 2`,
		`19 artifacts[3].e2e[0]: e2e copy id "Payment_Inbound" is already the id of the entry at line 2`,
		`28 artifacts[4].e2e: e2e copy id "Shared_E2E" is already used by the copy at line 21`,
		`30 artifacts[5]: id "../x" must not contain '/', '\' or '..'`,
	}, findings(t, data))
}

func TestValidateManifestEveryKey(t *testing.T) {
	data := "" +
		"tokenURL: https://t\n" +
		"url: https://u\n" +
		"artifacts:\n" +
		"  - id: A\n    package: P\n    version: 1.0.7\n    e2e_live: true\n" +
		"    e2e:\n      id: A_E2E\n      package: E2E\n      suite: mock\n      parameters:\n        x: \"1\"\n        y: 2\n" +
		"  - id: M\n    package: E2E\n    version: active\n    purpose: e2e\n"
	got := ValidateManifest([]byte(data))
	require.Empty(t, got.Findings)
	require.Equal(t, 2, got.Artifacts)

	// Every yaml key of the structs must be known to the schema.
	for _, keys := range []struct {
		schema map[string]keyKind
		value  any
	}{{rootKeys, Config{}}, {entryKeys, Artifact{}}, {copyKeys, E2ECopy{}}} {
		for _, tag := range yamlTags(keys.value) {
			require.Contains(t, keys.schema, tag)
		}
	}

	readme, err := os.ReadFile(filepath.Join("..", "README.md"))
	require.NoError(t, err)
	text := string(readme)
	start := strings.Index(text, "```\ntokenURL:")
	block := text[start+len("```\n"):]
	block = block[:strings.Index(block, "```")]
	require.Empty(t, ValidateManifest([]byte(block)).Findings)

	require.Empty(t, ValidateManifest(nil).Findings)
	require.Empty(t, ValidateManifest([]byte("# only a comment\n")).Findings)
}

func TestRenderValidation(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, RenderValidation(Validation{Findings: []Finding{
		{Line: 3, Path: "artifacts[0]", Message: `unknown key "pakage"`},
		{Line: 1, Message: "testPaths is no longer used by inco: remove it", Warning: true},
		{Line: 9, Path: "artifacts[1]", Message: "bad version"},
	}, Artifacts: 2}, "inco.yaml", &out))
	require.Equal(t, ""+
		"inco.yaml:3: artifacts[0]: unknown key \"pakage\"\n"+
		"warning: inco.yaml:1: testPaths is no longer used by inco: remove it\n"+
		"inco.yaml:9: artifacts[1]: bad version\n"+
		"inco.yaml: 2 errors, 1 warning\n", out.String())

	out.Reset()
	require.NoError(t, RenderValidation(Validation{Artifacts: 1}, "inco.yaml", &out))
	require.Equal(t, "inco.yaml is valid: 1 artifact\n", out.String())

	out.Reset()
	require.NoError(t, RenderValidation(Validation{Artifacts: 3, Findings: []Finding{{Line: 1, Message: "w", Warning: true}}}, "inco.yaml", &out))
	require.Equal(t, "warning: inco.yaml:1: w\ninco.yaml is valid: 3 artifacts, 1 warning\n", out.String())
}

// yamlTags returns the names of the yaml tags of a struct value.
func yamlTags(value any) []string {
	var tags []string
	typ := reflect.TypeOf(value)
	for i := range typ.NumField() {
		if tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("yaml"), ","); tag != "" && tag != "-" {
			tags = append(tags, tag)
		}
	}
	return tags
}
