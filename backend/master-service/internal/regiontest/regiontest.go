// Package regiontest opens an in-memory sqlite database with the tables the
// region master touches (regions, locations, employees), for tests. The DDL is
// written by hand because AutoMigrate emits Postgres-only defaults
// (gen_random_uuid); the partial unique index mirrors models.Region.
package regiontest

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const ddl = `
CREATE TABLE regions (
	id TEXT PRIMARY KEY, code TEXT NOT NULL, name TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'DOMESTIC', description TEXT, head_employee_id TEXT,
	sort_order INTEGER NOT NULL DEFAULT 0, is_active NUMERIC DEFAULT 1,
	created_at DATETIME, updated_at DATETIME, deleted_at DATETIME);
CREATE UNIQUE INDEX uq_regions_code_live ON regions (code) WHERE deleted_at IS NULL;
CREATE TABLE locations (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, address TEXT NOT NULL DEFAULT '', city TEXT NOT NULL DEFAULT '',
	province TEXT, postal_code TEXT, country TEXT DEFAULT 'Indonesia', latitude REAL, longitude REAL,
	is_active NUMERIC DEFAULT 1, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME,
	company_id TEXT, parent_location_id TEXT, level INTEGER, office_code TEXT,
	office_function TEXT NOT NULL DEFAULT 'operational', head_employee_id TEXT, region_id TEXT);
CREATE TABLE employees (id TEXT PRIMARY KEY, full_name TEXT NOT NULL, deleted_at DATETIME);
`

// Open returns a single-connection in-memory database with the tables.
func Open(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1) // each ":memory:" connection is its own database
	if err := db.Exec(ddl).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	return db
}

// AddLocation inserts a live location and returns its id.
func AddLocation(t *testing.T, db *gorm.DB, name string, regionID *uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if err := db.Exec(`INSERT INTO locations (id, name, city, province, country, region_id) VALUES (?, ?, 'Kota Surabaya', 'Jawa Timur', 'Indonesia', ?)`,
		id, name, regionID).Error; err != nil {
		t.Fatalf("insert location: %v", err)
	}
	return id
}

// AddEmployee inserts a live employee and returns its id.
func AddEmployee(t *testing.T, db *gorm.DB, fullName string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if err := db.Exec(`INSERT INTO employees (id, full_name) VALUES (?, ?)`, id, fullName).Error; err != nil {
		t.Fatalf("insert employee: %v", err)
	}
	return id
}
