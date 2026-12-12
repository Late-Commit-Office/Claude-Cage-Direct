package appupdate

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestDisabledUpdaterReportsCurrentWithoutNetwork(t *testing.T) {
	previous := updatesDisabled
	updatesDisabled = true
	t.Cleanup(func() { updatesDisabled = previous })
	// The profile does not exist: reaching the managed proxy or GitHub
	// would fail, so a clean "current" proves the early return.
	config := filepath.Join(t.TempDir(), "missing", "config.json")
	for _, operation := range []string{"check", "download"} {
		var out bytes.Buffer
		if code := (Updater{}).Run(config, []string{operation}, &out); code != 0 {
			t.Fatalf("%s exit code %d: %s", operation, code, out.String())
		}
		var state State
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &state); err != nil {
			t.Fatalf("%s output is not one state: %v\n%s", operation, err, out.String())
		}
		if state.Phase != "current" || state.Message != updatesDisabledMessage || state.LatestVersion != "" {
			t.Fatalf("%s state = %+v", operation, state)
		}
	}
	var out bytes.Buffer
	if code := (Updater{}).Run(config, []string{"install"}, &out); code != 1 {
		t.Fatalf("invalid operation exit code %d, want 1", code)
	}
}
