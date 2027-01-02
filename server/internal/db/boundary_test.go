package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	serverModule    = "github.com/flexdinesh/stage/server/"
	sqliteAdapter   = "internal/db/sqlite"
	postgresAdapter = "internal/db/postgres"
	sqliteCatalog   = sqliteAdapter + "/migrations"
)

// adapters maps each storage adapter directory (relative to the server
// module) to the driver import paths only it may use (docs/storage.md
// "Layout").
var adapters = map[string][]string{
	sqliteAdapter:   {"modernc.org/sqlite"},
	postgresAdapter: {"github.com/jackc/pgx", "github.com/lib/pq"},
}

// Each exception permits one exact import, never its subpackages.
var adapterImports = map[string]string{
	"internal/serve/engine.go":          sqliteAdapter,
	"internal/serve/restore.go":         sqliteAdapter,
	"internal/serve/engine_postgres.go": postgresAdapter,
	"cmd/stage/db.go":                   sqliteAdapter,
	"cmd/stage/db_postgres.go":          postgresAdapter,
	"internal/db/schema/schema.go":      sqliteCatalog,
}

// rawSQL matches a SQL statement in a string literal.
var rawSQL = regexp.MustCompile(`\bSELECT\b[\s\S]*\bFROM\b|\bINSERT\s+(OR\s+[A-Z]+\s+)?INTO\b|\bUPDATE\s+\w+\s+SET\b|\bDELETE\s+FROM\b|\b(CREATE|ALTER|DROP)\s+(TABLE|INDEX|TRIGGER|VIEW)\b|\bPRAGMA\s+\w+`)

// TestDriverImportBoundary scans source regardless of build tags. Drivers
// stay in their adapter (tests included). Production code outside adapters
// uses the ports, with only the exact imports above, and holds no SQL.
func TestDriverImportBoundary(t *testing.T) {
	t.Run("imports", testStorageImports)
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files++
		checkFile(rel, f, t.Errorf)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no Go files scanned")
	}
}

func inTree(rel, dir string) bool {
	return rel == dir || strings.HasPrefix(rel, dir+"/")
}

// adapterOf accepts a module-relative filename or package path.
func adapterOf(rel string) string {
	for dir := range adapters {
		if inTree(rel, dir) {
			return dir
		}
	}
	return ""
}

// storageTestHelper: only tests and other helpers may import these.
func storageTestHelper(rel string) bool {
	return inTree(rel, "internal/capability/captest") || inTree(rel, "internal/db/dbtest") || inTree(rel, "internal/db/storetest") ||
		inTree(rel, sqliteAdapter+"/sqlitetest") || inTree(rel, postgresAdapter+"/pgtest")
}

func checkFile(rel string, f *ast.File, report func(string, ...any)) {
	adapter := adapterOf(rel)
	// The catalog must stay driver-free even though it lives under sqlite.
	if inTree(rel, sqliteCatalog) {
		adapter = ""
	}
	test := strings.HasSuffix(rel, "_test.go")
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			report("%s: import %s: %v", rel, imp.Path.Value, err)
			continue
		}
		for dir, drivers := range adapters {
			for _, driver := range drivers {
				if inTree(path, driver) && adapter != dir {
					report("%s imports %s: only %s may import its driver; reach storage through internal/db", rel, path, dir)
				}
			}
		}
		if test {
			continue
		}
		if path == "database/sql" && adapter == "" {
			report("%s imports database/sql: SQL access belongs in a storage adapter (internal/db/<engine>)", rel)
		}
		pkg, local := strings.CutPrefix(path, serverModule)
		if !local {
			continue
		}
		if storageTestHelper(pkg) && !storageTestHelper(rel) {
			report("%s imports %s: storage test helpers are test-only", rel, path)
			continue
		}
		if target := adapterOf(pkg); target != "" && target != adapter &&
			adapterImports[rel] != pkg && !inTree(rel, "internal/db/dbtest") {
			report("%s imports %s: reach storage through internal/db or its ports", rel, path)
		}
	}
	if adapter != "" || test {
		return
	}
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if s, err := strconv.Unquote(lit.Value); err == nil && rawSQL.MatchString(s) {
			report("%s: SQL statement in a string literal (%q): move it into a storage adapter repository", rel, firstLine(s))
		}
		return true
	})
}

func testStorageImports(t *testing.T) {
	const (
		sqlite      = serverModule + sqliteAdapter
		postgres    = serverModule + postgresAdapter
		catalog     = serverModule + sqliteCatalog
		dbtest      = serverModule + "internal/db/dbtest"
		schemaFile  = "internal/db/schema/schema.go"
		catalogFile = sqliteCatalog + "/catalog.go"
	)
	for _, tc := range []struct {
		file, path string
		allowed    bool
	}{
		{"internal/serve/engine.go", sqlite, true},
		{"internal/serve/restore.go", sqlite, true},
		{"internal/serve/engine_postgres.go", postgres, true},
		{"cmd/stage/db.go", sqlite, true},
		{"cmd/stage/db_postgres.go", postgres, true},
		{"internal/serve/engine.go", postgres, false},
		{"internal/serve/restore.go", catalog, false},
		{"cmd/stage/db_postgres.go", postgres + "/nested", false},
		{"internal/serve/serve.go", sqlite, false},
		{"internal/service/exe.go", sqlite, false},
		{"internal/db/store/ports.go", postgres + "/nested/pkg", false},
		{schemaFile, catalog, true},
		{schemaFile, sqlite, false},
		{schemaFile, catalog + "/nested", false},
		{"internal/db/schema/other.go", catalog, false},
		{catalogFile, "embed", true},
		{catalogFile, "database/sql", false},
		{catalogFile, "modernc.org/sqlite/lib", false},
		{catalogFile, sqlite, false},
		{catalogFile, dbtest, false},
		{"internal/db/sqlite/open.go", catalog, true},
		{"internal/db/sqlite/open.go", postgres, false},
		{"internal/db/sqlite/open.go", sqlite + "/sqlitetest", false},
		{"internal/db/postgres/open.go", postgres + "/pgtest", false},
		{"internal/db/dbtest/dbtest.go", sqlite + "/sqlitetest", true},
		{"internal/db/dbtest/engine_postgres.go", postgres + "/pgtest", true},
		{"internal/db/storetest/core.go", dbtest, true},
		{"internal/db/store.go", dbtest + "/migrationfixture", false},
		{"internal/db/store.go", serverModule + "internal/db/storetest", false},
		{"internal/db/store.go", "database/sql", false},
		{"internal/db/store_test.go", "database/sql", true},
		{"internal/db/store_test.go", postgres, true},
		{"internal/db/store_test.go", "github.com/jackc/pgx/v5", false},
	} {
		src := "//go:build postgres\n\npackage fixture\nimport alias " + strconv.Quote(tc.path)
		f, err := parser.ParseFile(token.NewFileSet(), tc.file, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		allowed := true
		checkFile(tc.file, f, func(string, ...any) { allowed = false })
		if allowed != tc.allowed {
			t.Errorf("%s importing %s: allowed = %t, want %t", tc.file, tc.path, allowed, tc.allowed)
		}
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}
