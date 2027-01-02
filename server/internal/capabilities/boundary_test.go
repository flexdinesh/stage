package capabilities_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Capabilities compose through ids, the caller session and the server, never
// by calling each other (ADR 0049). Their tests may use the whole product.
func TestCapabilitiesDoNotImportEachOther(t *testing.T) {
	const capabilities = "github.com/flexdinesh/stage/server/internal/capabilities"
	files, err := filepath.Glob("*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("capability files: %v %v", files, err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == capabilities || strings.HasPrefix(path, capabilities+"/") {
				t.Errorf("%s imports %s. Take its id and let the server resolve it, or move what both need to package capability.", name, path)
			}
		}
	}
}
