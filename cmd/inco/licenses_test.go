package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The binary is published with THIRD_PARTY_LICENSES: it must have the license
// of every module of the binary, at the version in use.
func TestThirdPartyLicenses(t *testing.T) {
	licenses, err := os.ReadFile("../../THIRD_PARTY_LICENSES")
	require.NoError(t, err)
	out, err := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}", ".").Output()
	require.NoError(t, err)
	modules := strings.Fields(strings.ReplaceAll(string(out), " ", "@"))
	require.NotEmpty(t, modules)
	for _, module := range modules {
		heading := "\n" + strings.ReplaceAll(module, "@", " ") + "\n"
		require.Contains(t, string(licenses), heading, "add the license of this module, or update its version")
	}
}
