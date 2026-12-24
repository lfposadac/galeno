package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const root = "github.com/lfposadac/galeno/internal/"

// TestModuleBoundaries hace cumplir las fronteras del monolito modular
// (docs/adr/0001-monolito-modular.md):
//   - platform no depende de ningún módulo ni del servidor;
//   - un módulo solo importa el paquete raíz de otro módulo (su interfaz),
//     nunca sus subpaquetes.
func TestModuleBoundaries(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		require.NoError(t, err)
		from := filepath.ToSlash(filepath.Dir(path))
		for _, imp := range f.Imports {
			to, _ := strconv.Unquote(imp.Path.Value)
			if !strings.HasPrefix(to, root) {
				continue
			}
			to = strings.TrimPrefix(to, root)
			if msg := violation(from, to); msg != "" {
				assert.Fail(t, msg, "%s importa %s", path, to)
			}
		}
		return nil
	})
	require.NoError(t, err)
}

// violation devuelve por qué un paquete no puede importar otro, o "".
func violation(from, to string) string {
	if strings.HasPrefix(from, "platform") && (strings.HasPrefix(to, "modules") || strings.HasPrefix(to, "server")) {
		return "platform no depende de módulos ni del servidor"
	}
	fromModule, fromOK := module(from)
	toModule, toOK := module(to)
	if fromOK && toOK && fromModule != toModule && to != "modules/"+toModule {
		return "un módulo solo usa la interfaz (paquete raíz) de otro módulo"
	}
	return ""
}

func module(pkg string) (string, bool) {
	parts := strings.Split(pkg, "/")
	if len(parts) >= 2 && parts[0] == "modules" {
		return parts[1], true
	}
	return "", false
}

func TestViolationRules(t *testing.T) {
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"platform/httpx", "modules/patients", false},
		{"platform/httpx", "server", false},
		{"platform/database", "platform/httpx", true},
		{"modules/records", "modules/patients", true},
		{"modules/records", "modules/patients/store", false},
		{"modules/records/store", "modules/records/domain", true},
		{"server", "modules/patients", true},
	}
	for _, c := range cases {
		assert.Equal(t, c.ok, violation(c.from, c.to) == "", "%s → %s", c.from, c.to)
	}
}
