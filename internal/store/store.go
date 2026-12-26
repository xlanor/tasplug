package store

import (
	"context"
	"time"
)

type Store interface {
	Plugs(ctx context.Context) ([]Plug, error)
	SavePlug(ctx context.Context, plug Plug) error

	AddReading(ctx context.Context, topic string, reading Reading) error
	LastReading(ctx context.Context, topic string) (*Reading, error)
	Power(ctx context.Context, topic string, from time.Time, bucket time.Duration) ([]PowerPoint, error)
	Hours(ctx context.Context, topic string, from time.Time) ([]Hour, error)

	AddSwitch(ctx context.Context, topic string, change Switch) error
	Switches(ctx context.Context, topic string, limit int64) ([]Switch, error)

	HasUser(ctx context.Context) (bool, error)
	AddUser(ctx context.Context, user User) error
	User(ctx context.Context, name string) (*User, error)
	ResetUsers(ctx context.Context) error

	AddSession(ctx context.Context, session Session) error
	Session(ctx context.Context, tokenHash string) (*Session, error)
	ExtendSession(ctx context.Context, tokenHash string, expires int64) error
	EndSessions(ctx context.Context) error
	DeleteSession(ctx context.Context, tokenHash string) error

	Prune(ctx context.Context, readingsBefore time.Time) error
	Ping(ctx context.Context) error
	Close() error
}

type Plug struct {
	Topic  string
	Name   string
	Locked bool
}

type Reading struct {
	At       int64   `json:"at"`
	Power    float64 `json:"power"`
	Voltage  float64 `json:"voltage"`
	Current  float64 `json:"current"`
	Factor   float64 `json:"factor"`
	TotalKWh float64 `json:"total_kwh" bun:"total_kwh"`
}

type PowerPoint struct {
	At      int64   `json:"at"`
	Average float64 `json:"average"`
	Peak    float64 `json:"peak"`
}

type Hour struct {
	Start    int64
	Samples  int64
	PowerSum float64
	PowerMax float64
	KWh      float64 `bun:"kwh"`
}

type Switch struct {
	At    int64  `json:"at"`
	On    bool   `json:"on"`
	Actor string `json:"actor"`
}

type User struct {
	Name         string
	PasswordHash string
}

type Session struct {
	TokenHash string
	Actor     string
	Method    string
	Created   int64
	Expires   int64
}
