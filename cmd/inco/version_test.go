package main

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildVersion(t *testing.T) {
	none := func() (*debug.BuildInfo, bool) { return nil, false }
	local := func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "1a2b3c4d5e6f"}, {Key: "vcs.time", Value: "2026-12-30T10:00:00Z"}}}, true
	}
	installed := func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}, true }

	v, c, d := buildVersion("v0.2.0", "abc1234", "2026-12-31T08:00:00Z", local)
	require.Equal(t, []string{"v0.2.0", "abc1234", "2026-12-31"}, []string{v, c, d}, "the release build wins")

	v, c, d = buildVersion("", "", "", local)
	require.Equal(t, []string{"dev", "1a2b3c4", "2026-12-30"}, []string{v, c, d})

	v, _, _ = buildVersion("", "", "", installed)
	require.Equal(t, "v0.1.0", v)

	v, c, d = buildVersion("", "", "", none)
	require.Equal(t, []string{"dev", "", ""}, []string{v, c, d})
}

func TestVersionLine(t *testing.T) {
	line := versionLine()
	require.True(t, strings.HasPrefix(line, "inco "), line)
	require.True(t, strings.HasSuffix(line, " "+runtime.GOOS+"/"+runtime.GOARCH), line)
}
