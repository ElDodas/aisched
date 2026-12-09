package server

import (
	"fmt"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

type RedemptionProvenance struct {
	Restarted  *bool            `json:"restarted"`
	AccountID  string           `json:"account_id,omitempty"`
	ObservedAt time.Time        `json:"observed_at,omitzero"`
	Confidence model.Confidence `json:"confidence"`
}

func (r RedemptionProvenance) Description() string {
	if r.Restarted == nil {
		return "Efecto del canje sobre el reloj semanal: sin dato"
	}
	effect := "conserva el reloj semanal"
	if *r.Restarted {
		effect = "reinicia el reloj semanal"
	}
	if r.Confidence == model.Confirmed {
		return "Efecto del canje: " + effect + " (observado en esta cuenta)"
	}
	if r.AccountID == "" {
		return "Efecto del canje: " + effect + " (estimado, cuenta de origen desconocida)"
	}
	return fmt.Sprintf("Efecto del canje: %s (estimado, heredado de %s)", effect, r.AccountID)
}
