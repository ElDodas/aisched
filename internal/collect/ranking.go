package collect

// calibrationRank ordena las fuentes de una misma cuenta para la calibración de puntos por
// ventana (C-24): en cada ventana cuenta solo la fuente de mayor valor que haya observado
// consumo en ella.
//
//   - claude-api antes que claude-hud: informa el porcentaje con décimas y claude-hud con
//     enteros. Mezclar un 49 entero con un 49,6 decimal inventa consumos de ±1 punto en cada
//     cambio de fuente.
//   - codex-api antes que codex-rollout: las dos dan enteros, pero codex-api se lee con cadencia
//     regular y codex-rollout solo cuando una sesión local escribe rate_limits.
var calibrationRank = map[string]int{
	"claude-api":    2,
	"claude-hud":    1,
	"codex-api":     2,
	"codex-rollout": 1,
}

// CalibrationRank devuelve el valor de una fuente para plan.CalibratePointsPerWindow. Una
// fuente desconocida vale 0.
func CalibrationRank(source string) int {
	return calibrationRank[source]
}
