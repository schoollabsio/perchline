package main

import (
	"path/filepath"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// openServerStore opens the persistent SQLite store at <dataDir>/perchline.db.
func openServerStore(dataDir string) (perchline.Store, error) {
	return store.OpenSQLite(filepath.Join(dataDir, "perchline.db"))
}
