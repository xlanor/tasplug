package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/dialect/sqlitedialect"
	_ "modernc.org/sqlite"
)

const connectWithin = 30 * time.Second

func Open(ctx context.Context, databaseURL string) (Store, error) {
	db, err := connect(databaseURL)
	if err != nil {
		return nil, err
	}
	if err := waitUntilReady(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	if err := migrateSchema(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return &bunStore{db: db}, nil
}

func connect(databaseURL string) (*bun.DB, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid URL")
	}
	switch parsed.Scheme {
	case "sqlite":
		query := url.Values{
			"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"},
			"_txlock": {"immediate"},
		}
		file := url.URL{Scheme: "file", Opaque: parsed.Host + parsed.EscapedPath(), RawQuery: query.Encode()}
		db, err := sql.Open("sqlite", file.String())
		if err != nil {
			return nil, err
		}
		return bun.NewDB(db, sqlitedialect.New()), nil
	case "postgres", "postgresql":
		db, err := sql.Open("pgx", databaseURL)
		if err != nil {
			return nil, err
		}
		return bun.NewDB(db, pgdialect.New()), nil
	default:
		return nil, errors.New("DATABASE_URL must start with sqlite:// or postgres://")
	}
}

func waitUntilReady(ctx context.Context, db *bun.DB) error {
	ctx, cancel := context.WithTimeout(ctx, connectWithin)
	defer cancel()
	for {
		err := db.PingContext(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}
