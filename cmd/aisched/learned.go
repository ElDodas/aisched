package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

type learnedData struct {
	redemptions     map[model.Provider]plan.Redemption
	pointsPerWindow map[string]plan.WindowCalibration
}

type redemptionProvenance struct {
	Restarted  *bool            `json:"restarted"`
	AccountID  string           `json:"account_id,omitempty"`
	ObservedAt time.Time        `json:"observed_at,omitzero"`
	Confidence model.Confidence `json:"confidence"`
}

func (l learnedData) redemptionFor(account model.Account) redemptionProvenance {
	evidence := l.redemptions[account.Provider]
	if evidence.Restarted == nil {
		return redemptionProvenance{Confidence: model.Unknown}
	}
	confidence := model.Estimated
	if evidence.AccountID == account.ID && account.ID != "" {
		confidence = model.Confirmed
	}
	return redemptionProvenance{evidence.Restarted, evidence.AccountID, evidence.At, confidence}
}

func (r redemptionProvenance) description() string {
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

const pointsKey = "points_per_window"

func learnFromHistory(ctx context.Context, db *store.Store, c config.Config, accounts []model.Account) (learnedData, error) {
	path := filepath.Join(filepath.Dir(c.DB), "learned.json")
	var learned learnedData
	err := db.WithStableHistory(ctx, func(history func(string) ([]model.Sample, error)) error {
		var err error
		learned, err = updateLearned(path, accounts, history)
		return err
	})
	return learned, err
}

func updateLearned(path string, accounts []model.Account, history func(string) ([]model.Sample, error)) (learnedData, error) {
	learned := learnedData{
		redemptions:     make(map[model.Provider]plan.Redemption),
		pointsPerWindow: make(map[string]plan.WindowCalibration),
	}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(b, &entries); err != nil {
			return learnedData{}, fmt.Errorf("decode learned.json: invalid object")
		}
		for key, entry := range entries {
			if key == pointsKey {
				if err := json.Unmarshal(entry, &learned.pointsPerWindow); err != nil {
					return learnedData{}, fmt.Errorf("decode learned.json: invalid points_per_window")
				}
				continue
			}
			var evidence plan.Redemption
			if err := json.Unmarshal(entry, &evidence); err != nil {
				return learnedData{}, fmt.Errorf("decode learned.json: invalid redemption")
			}
			learned.redemptions[model.Provider(key)] = evidence
		}
	case !errors.Is(err, os.ErrNotExist):
		return learnedData{}, err
	}
	if learned.pointsPerWindow == nil {
		learned.pointsPerWindow = make(map[string]plan.WindowCalibration)
	}

	changed := false
	for _, account := range accounts {
		samples, err := history(account.ID)
		if err != nil {
			return learnedData{}, err
		}
		calibration := plan.CalibratePointsPerWindow(samples)
		if calibration.Interval != nil {
			prior := learned.pointsPerWindow[account.ID]
			if !reflect.DeepEqual(prior.Points, calibration.Points) ||
				prior.State != calibration.State || prior.Confidence != calibration.Confidence ||
				prior.Windows != calibration.Windows || prior.FullWindows != calibration.FullWindows ||
				prior.ZeroWeeklyWindows != calibration.ZeroWeeklyWindows ||
				!reflect.DeepEqual(prior.Interval, calibration.Interval) ||
				!prior.Since.Equal(calibration.Since) || !prior.CapturedAt.Equal(calibration.CapturedAt) {
				learned.pointsPerWindow[account.ID] = calibration
				changed = true
			}
		}
		for _, evidence := range plan.DetectRedemptions(samples) {
			if evidence.Provider == account.Provider && evidence.Restarted != nil &&
				evidence.At.After(learned.redemptions[evidence.Provider].At) {
				learned.redemptions[evidence.Provider] = evidence
				changed = true
			}
		}
	}
	if changed {
		if err := saveLearned(path, learned); err != nil {
			return learnedData{}, err
		}
	}
	return learned, nil
}

func saveLearned(path string, learned learnedData) error {
	// Los canjes conservan sus claves de proveedor en el nivel superior.
	entries := make(map[string]any, len(learned.redemptions)+1)
	for provider, evidence := range learned.redemptions {
		entries[string(provider)] = evidence
	}
	if len(learned.pointsPerWindow) > 0 {
		entries[pointsKey] = learned.pointsPerWindow
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".learned-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(entries)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}
