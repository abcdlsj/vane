package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTopologySnapshotNormalizeSlicesEncodesArrays(t *testing.T) {
	snap := TopologySnapshot{Groups: []GroupStatus{{Tag: "PROXY"}}}
	snap.NormalizeSlices()

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	if strings.Contains(out, "null") {
		t.Fatalf("snapshot still encodes null: %s", out)
	}
	for _, key := range []string{
		`"interfaces":[]`, `"tunnels":[]`, `"nodes":[]`, `"recent_flows":[]`,
		`"traffic_series":[]`, `"alerts":[]`, `"outbounds":[]`,
	} {
		if !strings.Contains(out, key) {
			t.Errorf("missing %s in %s", key, out)
		}
	}
}
