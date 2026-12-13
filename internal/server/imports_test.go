package server

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

func TestServerImports(t *testing.T) {
	packages, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	pkg := packages["server"]
	if pkg == nil {
		t.Fatal("package server not found")
	}
	for name, file := range pkg.Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			switch path {
			case "context", "database/sql", "encoding/json", "errors", "fmt", "io", "io/fs",
				"math", "net", "net/http", "net/url", "slices", "sort", "strconv", "strings", "sync", "time",
				"github.com/eldodas/aisched/api/v1",
				"github.com/eldodas/aisched/internal/buildinfo",
				"github.com/eldodas/aisched/internal/engine",
				"github.com/eldodas/aisched/internal/engine/plan",
				"github.com/eldodas/aisched/internal/model",
				"github.com/eldodas/aisched/internal/store":
			default:
				t.Errorf("%s imports %s outside the server dependencies", name, path)
			}
		}
	}
}
