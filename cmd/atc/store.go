package main

import (
	"path/filepath"

	"github.com/schoollabsio/atc/store"
)

// openServerStore opens the persistent SQLite store at <dataDir>/atc.db.
func openServerStore(dataDir string) (*store.SQLite, error) {
	return store.OpenSQLite(filepath.Join(dataDir, "atc.db"))
}
