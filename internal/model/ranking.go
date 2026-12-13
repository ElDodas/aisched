package model

// CalibrationRank ranks sources for calibration and same-anchor quota corrections.
// The Claude API reports tenths, while claude-hud rounds to whole numbers.
// The Codex API samples regularly, while rollouts depend on local session activity.
func CalibrationRank(source string) int {
	switch source {
	case "claude-api", "codex-api":
		return 2
	case "claude-hud", "codex-rollout":
		return 1
	default:
		return 0
	}
}
