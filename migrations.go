package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// runMigrations applies any *.sql file under dir that isn't already recorded
// in schema_migrations, in filename order (hence the 0001_, 0002_, ...
// numbering). This replaces the old inline `CREATE TABLE IF NOT EXISTS`
// in initDB() — schema changes now only happen through a numbered file,
// never a one-off manual statement.
func runMigrations(db *sql.DB, dir string) error {
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("could not create schema_migrations table: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("could not read migrations dir %q: %w", dir, err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		var alreadyApplied bool
		err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE filename=$1)", name).Scan(&alreadyApplied)
		if err != nil {
			return fmt.Errorf("could not check migration status for %q: %w", name, err)
		}
		if alreadyApplied {
			continue
		}

		contents, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("could not read migration %q: %w", name, err)
		}

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("could not start transaction for %q: %w", name, err)
		}
		if _, err := tx.Exec(string(contents)); err != nil {
			tx.Rollback()
			return fmt.Errorf("could not apply migration %q: %w", name, err)
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations(filename) VALUES ($1)", name); err != nil {
			tx.Rollback()
			return fmt.Errorf("could not record migration %q: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("could not commit migration %q: %w", name, err)
		}
		log.Println("applied migration:", name)
	}

	return nil
}
