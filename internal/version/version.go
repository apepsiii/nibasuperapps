package version

import (
	"os"
	"strings"
)

// Single source of truth for application metadata. Overridable at link time via
// -ldflags "-X nibasuperapps/internal/version.Version=..." or at runtime via
// APP_VERSION / BUILD_DATE / GIT_COMMIT / APP_NAME environment variables.
var (
	Version   = "3.0.0"
	BuildDate = "unknown"
	GitCommit = "unknown"
	AppName   = "NIBA SuperApps"
)

// Meta represents a snapshot of application build and version metadata.
type Meta struct {
	Version   string
	BuildDate string
	GitCommit string
	AppName   string
}

// NormalizeRaw strips whitespace and a leading "v"/"V" prefix from a version string.
func NormalizeRaw(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return strings.TrimSpace(v)
}

// FormatTag ensures a non-empty version string carries a single leading "v" prefix.
func FormatTag(v string) string {
	raw := NormalizeRaw(v)
	if raw == "" {
		return ""
	}
	return "v" + raw
}

// SyncFromMain reconciles link-time -ldflags injected into package main with
// this package so builds using either `-X main.Version=...` or
// `-X nibasuperapps/internal/version.Version=...` stay consistent.
func SyncFromMain(mainVer, mainBuildDate, mainGitCommit, mainAppName string) Meta {
	if raw := NormalizeRaw(mainVer); raw != "" {
		Version = raw
	}
	if bd := strings.TrimSpace(mainBuildDate); bd != "" {
		BuildDate = bd
	}
	if gc := strings.TrimSpace(mainGitCommit); gc != "" {
		GitCommit = gc
	}
	if an := strings.TrimSpace(mainAppName); an != "" {
		AppName = an
	}
	return Current()
}

// Current returns the effective version metadata after applying environment
// overrides (if set) on top of compiled defaults/-ldflags.
func Current() Meta {
	ver := NormalizeRaw(Version)
	if ver == "" {
		ver = "3.0.0"
	}
	bd := strings.TrimSpace(BuildDate)
	if bd == "" {
		bd = "unknown"
	}
	gc := strings.TrimSpace(GitCommit)
	if gc == "" {
		gc = "unknown"
	}
	an := strings.TrimSpace(AppName)
	if an == "" {
		an = "NIBA SuperApps"
	}

	if v := NormalizeRaw(os.Getenv("APP_VERSION")); v != "" {
		ver = v
	}
	if v := strings.TrimSpace(os.Getenv("BUILD_DATE")); v != "" {
		bd = v
	}
	if v := strings.TrimSpace(os.Getenv("GIT_COMMIT")); v != "" {
		gc = v
	}
	if v := strings.TrimSpace(os.Getenv("APP_NAME")); v != "" {
		an = v
	}

	return Meta{
		Version:   ver,
		BuildDate: bd,
		GitCommit: gc,
		AppName:   an,
	}
}

// Info returns the structured version metadata map used by /api/version and templates.
func Info() map[string]string {
	cur := Current()
	return map[string]string{
		"version":    cur.Version,
		"build_date": cur.BuildDate,
		"git_commit": cur.GitCommit,
		"app_name":   cur.AppName,
	}
}

// String returns the canonical tagged version string (e.g. "v2.1.0").
func String() string {
	return FormatTag(Current().Version)
}

// FullString returns a human-readable version banner including app name and build date.
func FullString() string {
	cur := Current()
	return cur.AppName + " " + FormatTag(cur.Version) + " (build " + cur.BuildDate + ")"
}
