package system

import "testing"

func TestBetaReleaseOrdering(t *testing.T) {
	older, validOlder := betaVersion("v0.1.0-beta.2")
	newer, validNewer := betaVersion("v0.1.0-beta.10")
	if !validOlder || !validNewer || !newerBetaVersion(newer, older) || newerBetaVersion(older, newer) {
		t.Fatal("beta releases must be compared numerically")
	}
	for _, value := range []string{"v0.1.0", "v0.1.0-rc.1", "beta", "v0.1.0-beta.local"} {
		if _, valid := betaVersion(value); valid {
			t.Errorf("accepted a non-published beta version: %s", value)
		}
	}
}

func TestStableVersionOrdering(t *testing.T) {
	for _, value := range []string{"v1.0.0-rc1", "1.2", "v01.2.3", "v1.2.-1", "v1.2.3+build"} {
		if _, ok := stableVersion(value); ok {
			t.Errorf("accepted unstable or invalid version %q", value)
		}
	}
	older, ok := stableVersion("v1.9.9")
	if !ok {
		t.Fatal("valid version rejected")
	}
	newer, _ := stableVersion("v1.10.0")
	if !newerVersion(newer, older) || newerVersion(older, newer) || newerVersion(newer, newer) {
		t.Fatal("version comparison may allow a downgrade")
	}
}

func TestUpdateRequiresMatchingPersistedFormats(t *testing.T) {
	for _, value := range []string{`{}`, `{"schema":1}`, `{"schema":3}`, `invalid`} {
		if validateCompatibility([]byte(value)) == nil {
			t.Errorf("accepted incompatible metadata: %s", value)
		}
	}
	if err := validateCompatibility([]byte(`{"schema":2}`)); err != nil {
		t.Fatal(err)
	}
}
