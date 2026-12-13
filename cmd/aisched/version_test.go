package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eldodas/aisched/internal/server"
)

func TestBuildVersionMatchesCLIAndWebFooter(t *testing.T) {
	var cli bytes.Buffer
	cmd := newCommand(time.Now)
	cmd.SetArgs([]string{"version"})
	cmd.SetOut(&cli)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}

	handler := server.New(nil, nil, server.Options{Web: web}).Handler()
	api := httptest.NewRecorder()
	handler.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "http://localhost:8742/v1/version", nil))
	var fields map[string]string
	if err := json.Unmarshal(api.Body.Bytes(), &fields); api.Code != http.StatusOK || err != nil {
		t.Fatalf("version endpoint returned %d, %s (%v)", api.Code, api.Body, err)
	}
	if len(fields) != 3 || fields["commit"] == "" || fields["build_date"] == "" || fields["tree"] == "" {
		t.Fatalf("unexpected build identification: %v", fields)
	}
	want := "commit=" + fields["commit"] + " build_date=" + fields["build_date"] + " tree=" + fields["tree"]
	if strings.TrimSpace(cli.String()) != want {
		t.Fatalf("CLI = %q, want %q", cli.String(), want)
	}
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://localhost:8742/", nil))
	if page.Code != http.StatusOK ||
		!strings.Contains(page.Body.String(), `<footer class="note" id="build-info" hidden><code></code></footer>`) ||
		!strings.Contains(page.Body.String(), `fetch('/v1/version', {cache: 'no-store'})`) {
		t.Fatalf("web returned %d, expected a footer that loads /v1/version", page.Code)
	}
	t.Logf("API: %s", api.Body.Bytes())
}

func TestBuildVersionRejectsWrites(t *testing.T) {
	handler := server.New(nil, nil, server.Options{}).Handler()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, httptest.NewRequest(method, "http://127.0.0.1:8742/v1/version", nil))
		if resp.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /v1/version = %d, want 405", method, resp.Code)
		}
	}
}
