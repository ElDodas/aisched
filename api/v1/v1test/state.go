package v1test

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/eldodas/aisched/api/v1"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
	"github.com/eldodas/aisched/internal/store"
)

// State declara la hora inicial y las cuentas del servidor de pruebas.
type State struct {
	Now      time.Time
	Accounts []Account
}

// Account declara las observaciones que alimentan el plan. El servidor calcula
// AuthStatus, RemainingPercent y la procedencia común de cada inventario.
type Account struct {
	v1.Account
	ReservedPoints *float64 // Reserva semanal de una cuenta mixed.
	// Las ventanas pueden tener distinta fuente y fecha, con la confianza común
	// de la muestra de cuota. Una ventana ausente se deja fuera de la lista.
	Windows []v1.Window
	// Source vacío selecciona la semilla del proveedor. Para configuration hace
	// falta Value; para observation, también ObservedAt, Confidence y el intervalo.
	WindowPoints v1.WindowPoints
	// Nil indica inventario desconocido. Las fechas y la confianza se declaran
	// en el inventario; los créditos heredan su procedencia.
	Inventory *v1.ResetInventory
}

func (s State) clone() State {
	s.Accounts = slices.Clone(s.Accounts)
	for i := range s.Accounts {
		a := &s.Accounts[i]
		a.ReservedPoints = copyPointer(a.ReservedPoints)
		a.Auth = copyPointer(a.Auth)
		if a.Auth != nil {
			a.Auth.Since = copyPointer(a.Auth.Since)
		}
		a.Windows = slices.Clone(a.Windows)
		for j := range a.Windows {
			a.Windows[j].ResetAt = copyPointer(a.Windows[j].ResetAt)
		}
		a.WindowPoints.IntervalMin = copyPointer(a.WindowPoints.IntervalMin)
		a.WindowPoints.IntervalMax = copyPointer(a.WindowPoints.IntervalMax)
		a.Inventory = copyPointer(a.Inventory)
		if a.Inventory != nil {
			a.Inventory.Credits = slices.Clone(a.Inventory.Credits)
			for j := range a.Inventory.Credits {
				c := &a.Inventory.Credits[j]
				c.ResetsLeft = copyPointer(c.ResetsLeft)
				c.ResetsTotal = copyPointer(c.ResetsTotal)
				c.ApplicableNow = copyPointer(c.ApplicableNow)
				c.UsableNow = copyPointer(c.UsableNow)
			}
		}
	}
	return s
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	value := *p
	return &value
}

func (s State) planInputs() ([]server.PlanInput, error) {
	inputs := make([]server.PlanInput, 0, len(s.Accounts))
	seen := make(map[string]bool, len(s.Accounts))
	for _, a := range s.Accounts {
		if seen[a.ID] {
			return nil, fmt.Errorf("v1test: duplicate account %q", a.ID)
		}
		seen[a.ID] = true
		input, err := a.planInput()
		if err != nil {
			return nil, fmt.Errorf("v1test: account %q: %w", a.ID, err)
		}
		inputs = append(inputs, input)
	}
	return inputs, nil
}

func (a Account) planInput() (server.PlanInput, error) {
	account := model.Account{
		ID: a.ID, Provider: model.Provider(a.Provider), Plan: a.Plan, Owner: a.Owner,
		Policy: model.AccountPolicy(a.Policy), ReservedPoints: a.ReservedPoints,
	}
	input := server.PlanInput{Account: account}
	if account.ID == "" || (account.Provider != model.Codex && account.Provider != model.Claude) ||
		(account.Policy != model.Maximize && account.Policy != model.Mixed) {
		return input, fmt.Errorf("id, provider and policy are required")
	}
	if p := a.ReservedPoints; p != nil && !(*p >= 0 && *p <= 100) {
		return input, fmt.Errorf("reserved points must be between 0 and 100")
	}
	var err error
	if input.Sample, err = a.quotaSample(); err != nil {
		return input, err
	}
	if input.Inventory, err = a.inventorySample(); err != nil {
		return input, err
	}
	if input.Auth, err = authEvent(a.Auth); err != nil {
		return input, err
	}
	p := a.WindowPoints
	switch p.Source {
	case "", "inherited_seed":
		// El motor selecciona la semilla del proveedor.
	case "configuration":
		if !(p.Value > 0 && p.Value <= 100) {
			return input, fmt.Errorf("configured window points must be positive and at most 100")
		}
		input.Account.PointsPerWindow = &p.Value
	case "observation":
		if err := p.Validate(); err != nil {
			return input, err
		}
		if !(p.Value > 0 && p.Value < math.Inf(1)) || p.IntervalMin == nil ||
			!(*p.IntervalMin >= 0 && *p.IntervalMin < math.Inf(1)) ||
			(p.IntervalMax != nil && !(*p.IntervalMax >= *p.IntervalMin && *p.IntervalMax < math.Inf(1))) {
			return input, fmt.Errorf("observed window points require a positive value and a valid interval")
		}
		input.Calibration = plan.WindowCalibration{
			State: plan.ObservedSignal, Points: &p.Value, Windows: p.Windows,
			Since: p.ObservedAt, CapturedAt: p.ObservedAt, Confidence: model.Confidence(p.Confidence),
			Interval: &plan.WindowPointsInterval{Min: *p.IntervalMin, Max: p.IntervalMax},
		}
	default:
		return input, fmt.Errorf("invalid window points source %q", p.Source)
	}
	return input, nil
}

func (a Account) quotaSample() (*model.Sample, error) {
	if len(a.Windows) == 0 {
		return nil, nil
	}
	first := a.Windows[0].Provenance
	sample := &model.Sample{
		Provider: model.Provider(a.Provider), Plan: a.Plan, Source: first.Source,
		CapturedAt: first.ObservedAt, Confidence: model.Confidence(first.Confidence),
	}
	for _, w := range a.Windows {
		if err := w.Validate(); err != nil {
			return nil, err
		}
		if w.Confidence != first.Confidence {
			return nil, fmt.Errorf("all windows in the quota sample must share confidence")
		}
		if !(w.DurationSeconds > 0 && w.DurationSeconds < float64(math.MaxInt64)/float64(time.Second)) {
			return nil, fmt.Errorf("invalid window duration")
		}
		var reset time.Time
		if w.ResetAt != nil {
			reset = *w.ResetAt
		}
		window := model.NewWindow(model.WindowKind(w.Kind), w.Scope, w.UsedPercent,
			time.Duration(w.DurationSeconds*float64(time.Second)), reset, w.Started)
		window.Source, window.CapturedAt = w.Source, w.ObservedAt
		sample.Windows = append(sample.Windows, window)
	}
	sample.SetAccount(a.ID)
	return sample, sample.Validate()
}

func (a Account) inventorySample() (*model.Sample, error) {
	if a.Inventory == nil {
		return nil, nil
	}
	inv := a.Inventory
	sample := &model.Sample{
		Provider: model.Provider(a.Provider), Plan: a.Plan, InventoryKnown: true,
		Source: inv.Source, CapturedAt: inv.ObservedAt, Confidence: model.Confidence(inv.Confidence),
	}
	for _, c := range inv.Credits {
		credit := model.ResetCredit{
			ID: c.ID, Provider: sample.Provider, Title: c.Title, Status: c.Status,
			ExpiresAt: c.ExpiresAt, GrantedAt: c.GrantedAt, ApplicableNow: c.ApplicableNow, UsableNow: c.UsableNow,
		}
		if c.ResetsLeft != nil {
			credit.ResetsLeft = *c.ResetsLeft
		}
		if c.ResetsTotal != nil {
			credit.ResetsTotal = *c.ResetsTotal
		}
		sample.ResetCredits = append(sample.ResetCredits, credit)
	}
	sample.SetAccount(a.ID)
	return sample, sample.Validate()
}

func authEvent(auth *v1.AuthState) (*store.AuthEvent, error) {
	if auth == nil || auth.Status == v1.AuthUnknown {
		return nil, nil
	}
	if auth.Status != v1.AuthOK && auth.Status != v1.AuthRequired {
		return nil, fmt.Errorf("invalid auth status %q", auth.Status)
	}
	since := auth.ObservedAt
	if auth.Since != nil {
		since = *auth.Since
	}
	if since.IsZero() || auth.Source == "" {
		return nil, fmt.Errorf("auth requires a source and observation time")
	}
	return &store.AuthEvent{
		Status: store.AuthStatus(auth.Status), Reason: store.AuthReason(auth.Reason),
		Source: auth.Source, ObservedAt: since,
	}, nil
}
