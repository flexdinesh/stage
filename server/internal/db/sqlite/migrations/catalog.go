// Package migrations embeds the SQL migrations without loading the SQLite driver.
package migrations

import (
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var files embed.FS

// Files provides the SQL sources to the SQLite migration runner.
func Files() fs.FS { return files }

// MaxVersion returns the highest version in the embedded SQL filenames.
func MaxVersion() int64 {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		panic(err)
	}
	var highest int64
	for _, n := range names {
		v, err := goose.NumericComponent(n)
		if err != nil {
			panic(fmt.Sprintf("migration %s: %v", n, err))
		}
		highest = max(highest, v)
	}
	return highest
}
