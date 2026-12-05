package version

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeAndFormatTag(t *testing.T) {
	assert.Equal(t, "2.2.0", NormalizeRaw("v2.2.0"))
	assert.Equal(t, "2.2.0", NormalizeRaw(" V2.2.0 "))
	assert.Equal(t, "2.2.0", NormalizeRaw("2.2.0"))
	assert.Equal(t, "", NormalizeRaw("   "))

	assert.Equal(t, "v2.2.0", FormatTag("2.2.0"))
	assert.Equal(t, "v2.2.0", FormatTag("v2.2.0"))
	assert.Equal(t, "", FormatTag(""))
}

func TestEnvOverridesAndCurrent(t *testing.T) {
	t.Setenv("APP_VERSION", "v2.2.0-rc.1")
	t.Setenv("BUILD_DATE", "20261205_1700")
	t.Setenv("GIT_COMMIT", "abc1234")
	t.Setenv("APP_NAME", "NIBA Custom")

	cur := Current()
	assert.Equal(t, "2.2.0-rc.1", cur.Version)
	assert.Equal(t, "20261205_1700", cur.BuildDate)
	assert.Equal(t, "abc1234", cur.GitCommit)
	assert.Equal(t, "NIBA Custom", cur.AppName)

	assert.Equal(t, "v2.2.0-rc.1", String())
	assert.Equal(t, "NIBA Custom v2.2.0-rc.1 (build 20261205_1700)", FullString())

	info := Info()
	assert.Equal(t, "2.2.0-rc.1", info["version"])
	assert.Equal(t, "20261205_1700", info["build_date"])
	assert.Equal(t, "abc1234", info["git_commit"])
	assert.Equal(t, "NIBA Custom", info["app_name"])
}

func TestSyncFromMain(t *testing.T) {
	origV, origBD, origGC, origAN := Version, BuildDate, GitCommit, AppName
	t.Cleanup(func() {
		Version, BuildDate, GitCommit, AppName = origV, origBD, origGC, origAN
	})

	t.Setenv("APP_VERSION", "")
	t.Setenv("BUILD_DATE", "")
	t.Setenv("GIT_COMMIT", "")
	t.Setenv("APP_NAME", "")

	cur := SyncFromMain("v2.3.0", "2026-12-05", "deadbeef", "SMK NIBA")
	assert.Equal(t, "2.3.0", cur.Version)
	assert.Equal(t, "2026-12-05", cur.BuildDate)
	assert.Equal(t, "deadbeef", cur.GitCommit)
	assert.Equal(t, "SMK NIBA", cur.AppName)
}
