package main

import (
	"os"
	"testing"

	"github.com/itevia/inco/internal"
	"github.com/stretchr/testify/require"
)

func TestInitWritesGitAttributes(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(internal.EnvIncoHome, t.TempDir())
	require.NoError(t, runInit(false, nil))
	content, err := os.ReadFile(internal.GitAttributesFile)
	require.NoError(t, err)
	require.True(t, internal.HasLineEndingRule(content))
	_, err = os.Stat(configPath)
	require.NoError(t, err)
}

func TestInitFailureWritesNoGitAttributes(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(internal.EnvIncoHome, t.TempDir())
	require.NoError(t, os.WriteFile(configPath, []byte("artifacts: []\n"), 0o644))
	require.Error(t, runInit(false, nil))
	_, err := os.Stat(internal.GitAttributesFile)
	require.ErrorIs(t, err, os.ErrNotExist)

	// A failed import, here a usage error, writes nothing either.
	require.NoError(t, os.Remove(configPath))
	require.Error(t, runInit(true, []string{" , "}))
	_, err = os.Stat(internal.GitAttributesFile)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = os.Stat(configPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestInitTenantFailureWritesNothing(t *testing.T) {
	requests, _ := revertEnv(t) // profile qua on a tenant that answers 500
	t.Chdir(t.TempDir())
	require.Error(t, runInit(true, []string{"ItePayments"}))
	require.NotZero(t, requests.Load())
	for _, name := range []string{configPath, internal.GitAttributesFile} {
		_, err := os.Stat(name)
		require.ErrorIs(t, err, os.ErrNotExist, name)
	}
}
