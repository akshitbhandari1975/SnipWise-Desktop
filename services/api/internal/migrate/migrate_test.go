package migrate

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The embedded copies must match the Atlas-authored originals exactly, or the
// API would apply a schema the generated sqlc code was not built against.
func TestEmbeddedMigrationsMatchAtlasDirectory(t *testing.T) {
	originals, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "infra", "atlas", "migrations", "*.sql"))
	if err != nil || len(originals) == 0 {
		t.Fatalf("atlas migrations not found: %v", err)
	}
	names, err := Versions()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != len(originals) {
		t.Fatalf("embedded %d migrations, atlas has %d: copy infra/atlas/migrations/*.sql into internal/migrate/sql", len(names), len(originals))
	}
	for _, original := range originals {
		want, err := os.ReadFile(original)
		if err != nil {
			t.Fatal(err)
		}
		got, err := files.ReadFile("sql/" + filepath.Base(original))
		if err != nil {
			t.Fatalf("%s is not embedded: %v", filepath.Base(original), err)
		}
		if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
			t.Fatalf("%s differs from the Atlas original", filepath.Base(original))
		}
	}
}
