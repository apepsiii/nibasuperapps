package main

import "nibasuperapps/internal/version"

// Package main variables remain link-time injectable via -ldflags "-X main.Version=..."
// and synchronize with internal/version as the single source of truth.
var (
	Version   string
	BuildDate string
	GitCommit string
	AppName   string
)

func init() {
	cur := version.SyncFromMain(Version, BuildDate, GitCommit, AppName)
	Version = cur.Version
	BuildDate = cur.BuildDate
	GitCommit = cur.GitCommit
	AppName = cur.AppName
}

func GetVersionInfo() map[string]string {
	return version.Info()
}

func GetVersionString() string {
	return version.String()
}

func GetFullVersionString() string {
	return version.FullString()
}
