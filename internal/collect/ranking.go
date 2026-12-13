package collect

import "github.com/eldodas/aisched/internal/model"

// CalibrationRank ranks sources for points-per-window calibration.
func CalibrationRank(source string) int {
	return model.CalibrationRank(source)
}
