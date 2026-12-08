package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
)

type Config struct {
	DatabasePath  string
	BusyTimeoutMs int
}

type StorageEngine struct {
	db     *sql.DB
	config Config
}

type sqliteConnector struct {
	driver *sqlite.Driver
	path   string
}

func (c sqliteConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.driver.Open(c.path)
}

func (c sqliteConnector) Driver() driver.Driver {
	return c.driver
}

func NewStorageEngine(config Config) (*StorageEngine, error) {
	if strings.TrimSpace(config.DatabasePath) == "" {
		return nil, ErrInvalidConfig
	}

	if config.BusyTimeoutMs <= 0 {
		config.BusyTimeoutMs = 5000
	}

	return &StorageEngine{
		config: config,
	}, nil
}

func (e *StorageEngine) Open() error {
	if e.db != nil {
		return nil
	}

	path := e.config.DatabasePath

	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return fmt.Errorf("%w: failed to create database directory %s: %v", ErrStorageInitialization, dir, err)
			}
		}
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		fmt.Sprintf("PRAGMA busy_timeout = %d;", e.config.BusyTimeoutMs),
		"PRAGMA synchronous = NORMAL;",
	}
	sqliteDriver := &sqlite.Driver{}
	sqliteDriver.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		for _, pragma := range pragmas {
			if _, err := conn.ExecContext(context.Background(), pragma, nil); err != nil {
				return fmt.Errorf("%w (%s): %w", ErrPragmaFailed, pragma, err)
			}
		}
		return nil
	})

	db := sql.OpenDB(sqliteConnector{driver: sqliteDriver, path: path})
	const wal = "PRAGMA journal_mode = WAL;"
	if _, err := db.Exec(wal); err != nil {
		_ = db.Close()
		return fmt.Errorf("%w (%s): %w", ErrPragmaFailed, wal, err)
	}

	e.db = db
	return nil
}

func (e *StorageEngine) Close() error {
	if e.db == nil {
		return nil
	}

	err := e.db.Close()
	e.db = nil
	if err != nil {
		return fmt.Errorf("storage: failed to close database: %w", err)
	}

	return nil
}

func (e *StorageEngine) DB() *sql.DB {
	return e.db
}
