package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"
)

type bunStore struct {
	db *bun.DB
}

type plugRow struct {
	bun.BaseModel `bun:"table:plugs"`
	Plug          `bun:",extend"`
	LastTotal     *float64
}

type readingRow struct {
	bun.BaseModel `bun:"table:readings"`
	Topic         string
	Reading       `bun:",extend"`
}

type hourRow struct {
	bun.BaseModel `bun:"table:hours"`
	Topic         string
	Hour          `bun:",extend"`
}

type switchRow struct {
	bun.BaseModel `bun:"table:switches"`
	ID            int64 `bun:",pk,autoincrement"`
	Topic         string
	Switch        `bun:",extend"`
}

type userRow struct {
	bun.BaseModel `bun:"table:users"`
	User          `bun:",extend"`
}

type sessionRow struct {
	bun.BaseModel `bun:"table:sessions"`
	Session       `bun:",extend"`
}

func (s *bunStore) Close() error { return s.db.Close() }

func (s *bunStore) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *bunStore) Plugs(ctx context.Context) ([]Plug, error) {
	plugs := []Plug{}
	err := s.db.NewSelect().Model((*plugRow)(nil)).Column("topic", "name", "locked").Scan(ctx, &plugs)
	return plugs, err
}

func (s *bunStore) SavePlug(ctx context.Context, plug Plug) error {
	_, err := s.db.NewInsert().Model(&plugRow{Plug: plug}).Column("topic", "name", "locked").
		On("CONFLICT (topic) DO UPDATE").
		Set("name = EXCLUDED.name").
		Set("locked = EXCLUDED.locked").
		Exec(ctx)
	return err
}

func (s *bunStore) AddReading(ctx context.Context, topic string, reading Reading) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var last *float64
		err := tx.NewSelect().Model((*plugRow)(nil)).Column("last_total").Where("topic = ?", topic).Scan(ctx, &last)
		if err != nil {
			return err
		}
		inserted, err := tx.NewInsert().Model(&readingRow{Topic: topic, Reading: reading}).
			On("CONFLICT DO NOTHING").Exec(ctx)
		if err != nil {
			return err
		}
		if n, err := inserted.RowsAffected(); err != nil || n == 0 {
			return err
		}
		hour := Hour{
			Start: reading.At - reading.At%3600, Samples: 1,
			PowerSum: reading.Power, PowerMax: reading.Power, KWh: energyUsed(last, reading.TotalKWh),
		}
		_, err = tx.NewInsert().Model(&hourRow{Topic: topic, Hour: hour}).
			On("CONFLICT (topic, start) DO UPDATE").
			Set("samples = ?TableAlias.samples + 1").
			Set("power_sum = ?TableAlias.power_sum + EXCLUDED.power_sum").
			Set("power_max = CASE WHEN EXCLUDED.power_max > ?TableAlias.power_max THEN EXCLUDED.power_max ELSE ?TableAlias.power_max END").
			Set("kwh = ?TableAlias.kwh + EXCLUDED.kwh").
			Exec(ctx)
		if err != nil {
			return err
		}
		_, err = tx.NewUpdate().Model((*plugRow)(nil)).Set("last_total = ?", reading.TotalKWh).Where("topic = ?", topic).Exec(ctx)
		return err
	})
}

func energyUsed(last *float64, total float64) float64 {
	switch {
	case last == nil:
		return 0
	case total < *last:
		return total
	default:
		return total - *last
	}
}

func (s *bunStore) LastReading(ctx context.Context, topic string) (*Reading, error) {
	var row readingRow
	err := s.db.NewSelect().Model(&row).Where("topic = ?", topic).OrderExpr("? DESC", bun.Ident("at")).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.Reading, nil
}

func (s *bunStore) Power(ctx context.Context, topic string, from time.Time, bucket time.Duration) ([]PowerPoint, error) {
	points := []PowerPoint{}
	slot := bun.Ident("at")
	err := s.db.NewSelect().Model((*readingRow)(nil)).
		ColumnExpr("?TableAlias.at - ?TableAlias.at % ? AS ?", int64(bucket.Seconds()), slot).
		ColumnExpr("avg(power) AS average").
		ColumnExpr("max(power) AS peak").
		Where("topic = ?", topic).Where("?TableAlias.at >= ?", from.Unix()).
		GroupExpr("1").OrderExpr("1").
		Scan(ctx, &points)
	return points, err
}

func (s *bunStore) Hours(ctx context.Context, topic string, from time.Time) ([]Hour, error) {
	hours := []Hour{}
	err := s.db.NewSelect().Model((*hourRow)(nil)).
		Column("start", "samples", "power_sum", "power_max", "kwh").
		Where("topic = ?", topic).Where("start >= ?", from.Unix()).
		OrderExpr("start").Scan(ctx, &hours)
	return hours, err
}

func (s *bunStore) AddSwitch(ctx context.Context, topic string, change Switch) error {
	_, err := s.db.NewInsert().Model(&switchRow{Topic: topic, Switch: change}).Exec(ctx)
	return err
}

func (s *bunStore) Switches(ctx context.Context, topic string, limit int64) ([]Switch, error) {
	changes := []Switch{}
	err := s.db.NewSelect().Model((*switchRow)(nil)).Column("at", "on", "actor").
		Where("topic = ?", topic).OrderExpr("id DESC").Limit(limit).Scan(ctx, &changes)
	return changes, err
}

func (s *bunStore) HasUser(ctx context.Context) (bool, error) {
	return s.db.NewSelect().Model((*userRow)(nil)).Exists(ctx)
}

func (s *bunStore) AddUser(ctx context.Context, user User) error {
	_, err := s.db.NewInsert().Model(&userRow{User: user}).Exec(ctx)
	return err
}

func (s *bunStore) User(ctx context.Context, name string) (*User, error) {
	var row userRow
	err := s.db.NewSelect().Model(&row).Where("name = ?", name).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.User, nil
}

func (s *bunStore) ResetUsers(ctx context.Context) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, sessions := tx.NewDelete().Model((*sessionRow)(nil)).Where("TRUE").Exec(ctx)
		_, users := tx.NewDelete().Model((*userRow)(nil)).Where("TRUE").Exec(ctx)
		return errors.Join(sessions, users)
	})
}

func (s *bunStore) AddSession(ctx context.Context, session Session) error {
	_, err := s.db.NewInsert().Model(&sessionRow{Session: session}).Exec(ctx)
	return err
}

func (s *bunStore) Session(ctx context.Context, tokenHash string) (*Session, error) {
	var row sessionRow
	err := s.db.NewSelect().Model(&row).
		Where("token_hash = ?", tokenHash).Where("expires > ?", time.Now().Unix()).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.Session, nil
}

func (s *bunStore) ExtendSession(ctx context.Context, tokenHash string, expires int64) error {
	_, err := s.db.NewUpdate().Model((*sessionRow)(nil)).Set("expires = ?", expires).Where("token_hash = ?", tokenHash).Exec(ctx)
	return err
}

func (s *bunStore) EndSessions(ctx context.Context) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("TRUE").Exec(ctx)
	return err
}

func (s *bunStore) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("token_hash = ?", tokenHash).Exec(ctx)
	return err
}

func (s *bunStore) Prune(ctx context.Context, readingsBefore time.Time) error {
	_, readings := s.db.NewDelete().Model((*readingRow)(nil)).Where("? < ?", bun.Ident("at"), readingsBefore.Unix()).Exec(ctx)
	_, sessions := s.db.NewDelete().Model((*sessionRow)(nil)).Where("expires <= ?", time.Now().Unix()).Exec(ctx)
	return errors.Join(readings, sessions)
}
