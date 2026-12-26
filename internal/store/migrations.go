package store

import (
	"context"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
	"github.com/uptrace/bun/migrate"
)

func migrateSchema(ctx context.Context, db *bun.DB) error {
	migrations := migrate.NewMigrations()
	migrations.Add(migrate.Migration{Name: "0001", Comment: "initial", Up: inTransaction(createTables)})
	migrations.Add(migrate.Migration{Name: "0002", Comment: "session created", Up: inTransaction(addSessionCreated)})

	migrator := migrate.NewMigrator(db, migrations, migrate.WithMarkAppliedOnSuccess(true))
	if err := migrator.Init(ctx); err != nil {
		return err
	}
	_, err := migrator.Migrate(ctx)
	return err
}

func inTransaction(change func(ctx context.Context, tx bun.Tx) error) func(context.Context, *migrate.Migrator, *migrate.Migration) error {
	return func(ctx context.Context, migrator *migrate.Migrator, _ *migrate.Migration) error {
		return migrator.DB().RunInTx(ctx, nil, change)
	}
}

func createTables(ctx context.Context, tx bun.Tx) error {
	switchID := "INTEGER PRIMARY KEY"
	if tx.Dialect().Name() == dialect.PG {
		switchID = "BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY"
	}
	for _, statement := range []string{
		`CREATE TABLE plugs (
			topic TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			locked BOOLEAN NOT NULL,
			last_total DOUBLE PRECISION
		)`,
		`CREATE TABLE readings (
			topic TEXT NOT NULL REFERENCES plugs (topic),
			"at" BIGINT NOT NULL,
			power DOUBLE PRECISION NOT NULL,
			voltage DOUBLE PRECISION NOT NULL,
			"current" DOUBLE PRECISION NOT NULL,
			factor DOUBLE PRECISION NOT NULL,
			total_kwh DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (topic, "at")
		)`,
		`CREATE INDEX readings_at ON readings ("at")`,
		`CREATE TABLE hours (
			topic TEXT NOT NULL REFERENCES plugs (topic),
			start BIGINT NOT NULL,
			samples BIGINT NOT NULL,
			power_sum DOUBLE PRECISION NOT NULL,
			power_max DOUBLE PRECISION NOT NULL,
			kwh DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (topic, start)
		)`,
		`CREATE TABLE switches (
			id ` + switchID + `,
			topic TEXT NOT NULL REFERENCES plugs (topic),
			"at" BIGINT NOT NULL,
			"on" BOOLEAN NOT NULL,
			actor TEXT NOT NULL
		)`,
		`CREATE INDEX switches_topic ON switches (topic, id)`,
		`CREATE TABLE users (
			name TEXT PRIMARY KEY,
			password_hash TEXT NOT NULL
		)`,
		`CREATE TABLE sessions (
			token_hash TEXT PRIMARY KEY,
			actor TEXT NOT NULL,
			method TEXT NOT NULL,
			expires BIGINT NOT NULL
		)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func addSessionCreated(ctx context.Context, tx bun.Tx) error {
	for _, statement := range []string{
		`ALTER TABLE sessions ADD COLUMN created BIGINT NOT NULL DEFAULT 0`,
		`UPDATE sessions SET created = expires - 604800`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
