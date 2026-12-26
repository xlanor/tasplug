package store

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func eachDatabase(t *testing.T, test func(t *testing.T, st Store)) {
	t.Run("sqlite", func(t *testing.T) {
		st, err := Open(t.Context(), "sqlite://"+t.TempDir()+"/plugs.db")
		must(t, err)
		t.Cleanup(func() { st.Close() })
		test(t, st)
	})
	t.Run("postgres", func(t *testing.T) {
		databaseURL := os.Getenv("TEST_POSTGRES_URL")
		if databaseURL == "" {
			t.Skip("TEST_POSTGRES_URL is not set")
		}
		db, err := connect(databaseURL)
		must(t, err)
		_, err = db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
		must(t, err)
		must(t, db.Close())
		st, err := Open(t.Context(), databaseURL)
		must(t, err)
		t.Cleanup(func() { st.Close() })
		test(t, st)
	})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func addLamp(t *testing.T, st Store) {
	t.Helper()
	must(t, st.SavePlug(t.Context(), Plug{Topic: "lamp", Name: "Lamp"}))
}

func TestPlugsKeepTheirSettings(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		addLamp(t, st)
		must(t, st.AddReading(t.Context(), "lamp", Reading{At: 10, TotalKWh: 5}))
		must(t, st.SavePlug(t.Context(), Plug{Topic: "lamp", Name: "Desk", Locked: true}))
		must(t, st.AddReading(t.Context(), "lamp", Reading{At: 20, TotalKWh: 5.5}))

		plugs, err := st.Plugs(t.Context())
		must(t, err)
		same(t, plugs, []Plug{{Topic: "lamp", Name: "Desk", Locked: true}})
		hours, err := st.Hours(t.Context(), "lamp", time.Unix(0, 0))
		must(t, err)
		same(t, hours[0].KWh, 0.5)
	})
}

func TestReadingsRollUpIntoHours(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		addLamp(t, st)
		for _, r := range []Reading{
			{At: 3600, Power: 100, TotalKWh: 10},
			{At: 3610, Power: 300, TotalKWh: 10.25},
			{At: 7200, Power: 50, TotalKWh: 11.25},
			{At: 7200, Power: 9999, TotalKWh: 99},
			{At: 7210, Power: 70, TotalKWh: 0.5},
		} {
			must(t, st.AddReading(t.Context(), "lamp", r))
		}
		hours, err := st.Hours(t.Context(), "lamp", time.Unix(3600, 0))
		must(t, err)
		same(t, hours, []Hour{
			{Start: 3600, Samples: 2, PowerSum: 400, PowerMax: 300, KWh: 0.25},
			{Start: 7200, Samples: 2, PowerSum: 120, PowerMax: 70, KWh: 1.5},
		})
		points, err := st.Power(t.Context(), "lamp", time.Unix(3600, 0), 5*time.Minute)
		must(t, err)
		same(t, points, []PowerPoint{{At: 3600, Average: 200, Peak: 300}, {At: 7200, Average: 60, Peak: 70}})
	})
}

func TestLastReading(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		addLamp(t, st)
		none, err := st.LastReading(t.Context(), "lamp")
		must(t, err)
		same(t, none, (*Reading)(nil))
		want := Reading{At: 20, Power: 12.5, Voltage: 241, Current: 0.06, Factor: 0.9, TotalKWh: 3.125}
		must(t, st.AddReading(t.Context(), "lamp", Reading{At: 10}))
		must(t, st.AddReading(t.Context(), "lamp", want))
		got, err := st.LastReading(t.Context(), "lamp")
		must(t, err)
		same(t, got, &want)
	})
}

func TestSwitchesAreNewestFirst(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		addLamp(t, st)
		for _, s := range []Switch{{At: 5, On: true, Actor: "a"}, {At: 5, Actor: "plug"}, {At: 6, On: true, Actor: "b"}} {
			must(t, st.AddSwitch(t.Context(), "lamp", s))
		}
		got, err := st.Switches(t.Context(), "lamp", 2)
		must(t, err)
		same(t, got, []Switch{{At: 6, On: true, Actor: "b"}, {At: 5, Actor: "plug"}})
	})
}

func TestSessionsExpireAndEnd(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		soon := time.Now().Add(time.Hour).Unix()
		must(t, st.AddSession(t.Context(), Session{TokenHash: "live", Actor: "me", Method: "local", Created: 7, Expires: soon}))
		must(t, st.AddSession(t.Context(), Session{TokenHash: "old", Actor: "me", Method: "local", Expires: 1}))
		live, err := st.Session(t.Context(), "live")
		must(t, err)
		same(t, live, &Session{TokenHash: "live", Actor: "me", Method: "local", Created: 7, Expires: soon})
		old, err := st.Session(t.Context(), "old")
		must(t, err)
		same(t, old, (*Session)(nil))
		must(t, st.ExtendSession(t.Context(), "live", soon+60))
		live, err = st.Session(t.Context(), "live")
		must(t, err)
		same(t, live.Expires, soon+60)
		must(t, st.AddSession(t.Context(), Session{TokenHash: "other", Actor: "me", Method: "local", Expires: soon}))
		must(t, st.EndSessions(t.Context()))
		other, err := st.Session(t.Context(), "other")
		must(t, err)
		same(t, other, (*Session)(nil))
		must(t, st.AddSession(t.Context(), Session{TokenHash: "live", Actor: "me", Method: "local", Expires: soon}))
		must(t, st.DeleteSession(t.Context(), "live"))
		gone, err := st.Session(t.Context(), "live")
		must(t, err)
		same(t, gone, (*Session)(nil))
	})
}

func TestPruneKeepsHours(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		addLamp(t, st)
		must(t, st.AddReading(t.Context(), "lamp", Reading{At: 100, Power: 5, TotalKWh: 1}))
		must(t, st.AddReading(t.Context(), "lamp", Reading{At: 9000, Power: 5, TotalKWh: 2}))
		must(t, st.Prune(t.Context(), time.Unix(5000, 0)))
		points, err := st.Power(t.Context(), "lamp", time.Unix(0, 0), time.Minute)
		must(t, err)
		same(t, len(points), 1)
		hours, err := st.Hours(t.Context(), "lamp", time.Unix(0, 0))
		must(t, err)
		same(t, len(hours), 2)
	})
}

func TestReopeningKeepsData(t *testing.T) {
	databaseURL := "sqlite://" + t.TempDir() + "/plugs.db"
	for range 2 {
		st, err := Open(context.Background(), databaseURL)
		must(t, err)
		addLamp(t, st)
		must(t, st.Close())
	}
}

func TestOpenRejectsUnknownDatabases(t *testing.T) {
	if _, err := Open(t.Context(), "mysql://localhost/plugs"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestUsers(t *testing.T) {
	eachDatabase(t, func(t *testing.T, st Store) {
		has, err := st.HasUser(t.Context())
		must(t, err)
		same(t, has, false)
		must(t, st.AddUser(t.Context(), User{Name: "admin", PasswordHash: "h"}))
		has, err = st.HasUser(t.Context())
		must(t, err)
		same(t, has, true)
		found, err := st.User(t.Context(), "admin")
		must(t, err)
		same(t, found, &User{Name: "admin", PasswordHash: "h"})
		missing, err := st.User(t.Context(), "other")
		must(t, err)
		same(t, missing, (*User)(nil))
		must(t, st.ResetUsers(t.Context()))
		has, err = st.HasUser(t.Context())
		must(t, err)
		same(t, has, false)
	})
}
