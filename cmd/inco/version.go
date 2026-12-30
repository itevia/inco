package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Set by the release build: -X main.version=... -X main.commit=... -X main.date=...
var (
	version string
	commit  string
	date    string
)

// versionLine describes the binary, such as
// "inco v0.1.0 (commit 1a2b3c4, 2026-12-30) windows/amd64".
func versionLine() string {
	v, c, d := buildVersion(version, commit, date, debug.ReadBuildInfo)
	details := []string{}
	if c != "" {
		details = append(details, "commit "+c)
	}
	if d != "" {
		details = append(details, d)
	}
	line := "inco " + v
	if len(details) > 0 {
		line += " (" + strings.Join(details, ", ") + ")"
	}
	return fmt.Sprintf("%s %s/%s", line, runtime.GOOS, runtime.GOARCH)
}

// buildVersion returns the version, commit and date set by the release build
// or, without them, the ones of the Go build information: the module version
// of go install, or dev for a local build.
func buildVersion(v, c, d string, read func() (*debug.BuildInfo, bool)) (string, string, string) {
	if v != "" {
		return v, c, shortDate(d)
	}
	v = "dev"
	info, ok := read()
	if !ok {
		return v, c, d
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		v = info.Main.Version
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			c = setting.Value[:min(len(setting.Value), 7)]
		case "vcs.time":
			d = shortDate(setting.Value)
		}
	}
	return v, c, d
}

// shortDate keeps the day of an RFC 3339 date.
func shortDate(value string) string {
	if len(value) >= 10 {
		return value[:10]
	}
	return value
}
