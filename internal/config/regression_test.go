package config

import (
	"os"
	"testing"
)

// TOML admite comentarios al final de línea; el analizador los trata como parte del valor
// y rechaza la configuración entera.
func TestReviewInlineComments(t *testing.T) {
	isolated(t)
	path := os.Getenv("AISCHED_CONFIG")
	if err := os.WriteFile(path, []byte("allow_codex_api = true # enable live reads\ntimeout = \"7s\" # seconds\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil || !c.AllowCodexAPI {
		t.Fatalf("valid TOML with inline comment rejected: %v", err)
	}
}

// Un # dentro de una cadena entre comillas no es un comentario.
func TestStripCommentKeepsHashInsideQuotes(t *testing.T) {
	if got := stripComment(`"~/dir#1" # nota`); got != `"~/dir#1" ` {
		t.Fatalf("got %q", got)
	}
	if got := stripComment(`"a \" # b" # c`); got != `"a \" # b" ` {
		t.Fatalf("escaped quote: got %q", got)
	}
}
