package collect

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/model"
)

// ClaudeAPI.Collect no llama a bindAccount: una cuenta Claude no predeterminada
// (p. ej. "cliente-1") recibe muestras etiquetadas como personal-claude y el
// resolvedor las rechaza, de modo que la API nunca sirve a esa cuenta.
func TestReviewClaudeAPIBindsConfiguredAccount(t *testing.T) {
	credentials := []byte(`{"claudeAiOauth":{"accessToken":"synthetic-access","scopes":["user:profile"],"subscriptionType":"team"}}`)
	body := string(fixture(t, "claude-api-real.json"))
	api := ClaudeAPI{Now: func() time.Time { return frozen }, Enabled: true, AccountID: "cliente-1", Version: version,
		Credentials: func(context.Context) ([]byte, error) { return credentials, nil },
		Client: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return response(200, body), nil
		})}}
	s, err := api.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.AccountID != "cliente-1" {
		t.Errorf("sample account = %q, want cliente-1", s.AccountID)
	}
	r := Resolver{Now: func() time.Time { return frozen }, ClaudeAPI: api}
	res := r.Resolve(context.Background(), model.Account{ID: "cliente-1", Provider: model.Claude})
	if res.Sample == nil || res.Sample.Source != "claude-api" {
		t.Errorf("resolver dropped a valid claude-api sample: %v", res.Warnings)
	}
}

// Una clase de límite desconocida se pretende tolerar (aviso + mapeo por grupo), pero
// si su grupo coincide con una ventana ya presente genera un duplicado Weekly/all,
// Validate falla y se pierde la muestra entera, sesión incluida.
func TestReviewClaudeAPIUnknownLimitKindKeepsSample(t *testing.T) {
	v := doc(t, fixture(t, "claude-api-real.json"))
	v["limits"] = append(v["limits"].([]any), map[string]any{
		"kind": "weekly_overage", "group": "weekly", "percent": 3, "resets_at": "2026-12-03T02:59:59.851608+00:00",
	})
	s, err := ParseClaudeAPI(encode(v), frozen)
	if err != nil {
		t.Fatalf("new provider limit kind discarded the whole sample: %v", err)
	}
	if len(s.Windows) < 2 || !strings.Contains(strings.Join(s.Warnings, "\n"), "weekly_overage") {
		t.Fatal(s.Windows, s.Warnings)
	}
}
