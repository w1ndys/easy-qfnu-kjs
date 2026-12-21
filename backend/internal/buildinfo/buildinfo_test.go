package buildinfo

import "testing"

func TestCurrent(t *testing.T) {
	oldVersion, oldRevision, oldBuildTime := Version, Revision, BuildTime
	t.Cleanup(func() {
		Version, Revision, BuildTime = oldVersion, oldRevision, oldBuildTime
	})
	Version, Revision, BuildTime = "v1.2.3", "0123456789abcdef", "2026-12-21T00:00:00Z"
	got := Current()
	if got.Version != Version || got.Revision != Revision || got.BuildTime != BuildTime {
		t.Fatalf("Current() = %+v", got)
	}
}
