package collect

import "testing"

func TestCalibrationRank(t *testing.T) {
	for _, tt := range []struct{ better, worse string }{
		{"claude-api", "claude-hud"},
		{"codex-api", "codex-rollout"},
		{"claude-hud", "unknown-source"},
		{"codex-rollout", "unknown-source"},
	} {
		if CalibrationRank(tt.better) <= CalibrationRank(tt.worse) {
			t.Fatalf("%s should rank above %s", tt.better, tt.worse)
		}
	}
}
