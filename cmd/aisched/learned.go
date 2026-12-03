package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/store"
)

func learnRedemptions(ctx context.Context, db *store.Store, c config.Config) (map[model.Provider]plan.Redemption, error) {
	path := filepath.Join(filepath.Dir(c.DB), "learned.json")
	var learned map[model.Provider]plan.Redemption
	err := db.WithStableHistory(ctx, func(history func(string) ([]model.Sample, error)) error {
		var err error
		learned, err = updateLearned(path, c.EffectiveAccounts(), history)
		return err
	})
	return learned, err
}

func updateLearned(path string, accounts []model.Account, history func(string) ([]model.Sample, error)) (map[model.Provider]plan.Redemption, error) {
	learned := make(map[model.Provider]plan.Redemption)
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &learned); err != nil {
			return nil, fmt.Errorf("decode learned.json: %w", err)
		}
		if learned == nil {
			learned = make(map[model.Provider]plan.Redemption)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}

	changed := false
	for _, account := range accounts {
		samples, err := history(account.ID)
		if err != nil {
			return nil, err
		}
		for _, evidence := range plan.DetectRedemptions(samples) {
			if evidence.Provider == account.Provider && evidence.Restarted != nil &&
				evidence.At.After(learned[evidence.Provider].At) {
				learned[evidence.Provider] = evidence
				changed = true
			}
		}
	}
	if changed {
		if err := saveLearned(path, learned); err != nil {
			return nil, err
		}
	}
	return learned, nil
}

func saveLearned(path string, learned map[model.Provider]plan.Redemption) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".learned-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(learned)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}
