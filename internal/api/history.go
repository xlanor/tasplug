package api

import (
	"context"
	"time"

	"github.com/xlanor/tasplug/internal/store"
)

type span struct {
	recent     time.Duration
	days       int
	powerEvery time.Duration
}

var spans = map[string]span{
	"1h":  {recent: time.Hour, powerEvery: 30 * time.Second},
	"24h": {powerEvery: 5 * time.Minute},
	"7d":  {days: 7, powerEvery: 30 * time.Minute},
	"30d": {days: 30, powerEvery: 4 * time.Hour},
	"90d": {days: 90, powerEvery: 12 * time.Hour},
}

type energyPoint struct {
	At  int64   `json:"at"`
	KWh float64 `json:"kwh"`
}

type history struct {
	Range        string             `json:"range"`
	From         int64              `json:"from"`
	To           int64              `json:"to"`
	PowerEvery   int64              `json:"power_every"`
	Power        []store.PowerPoint `json:"power"`
	EnergyPeriod string             `json:"energy_period"`
	Energy       []energyPoint      `json:"energy"`
	TotalKWh     float64            `json:"total_kwh"`
	PeakPower    float64            `json:"peak_power"`
}

func (s span) starts(now time.Time) (starts []time.Time, period string) {
	hour := now.Truncate(time.Hour)
	if s.recent > 0 {
		return []time.Time{hour.Add(-s.recent), hour}, "hour"
	}
	if s.days == 0 {
		for back := 23; back >= 0; back-- {
			starts = append(starts, hour.Add(-time.Duration(back)*time.Hour))
		}
		return starts, "hour"
	}
	for back := s.days - 1; back >= 0; back-- {
		starts = append(starts, time.Date(now.Year(), now.Month(), now.Day()-back, 0, 0, 0, 0, now.Location()))
	}
	return starts, "day"
}

func loadHistory(ctx context.Context, st store.Store, topic, name string, s span, now time.Time) (history, error) {
	starts, period := s.starts(now)
	from := starts[0]
	hours, err := st.Hours(ctx, topic, from)
	if err != nil {
		return history{}, err
	}
	powerFrom := from
	if s.recent > 0 {
		powerFrom = now.Add(-s.recent)
	}
	h := history{
		Range: name, From: powerFrom.Unix(), To: now.Unix(), PowerEvery: int64(s.powerEvery.Seconds()),
		EnergyPeriod: period, Energy: make([]energyPoint, len(starts)),
	}
	for i, start := range starts {
		h.Energy[i].At = start.Unix()
	}
	slot := 0
	for _, hour := range hours {
		for slot+1 < len(starts) && hour.Start >= starts[slot+1].Unix() {
			slot++
		}
		h.Energy[slot].KWh += hour.KWh
		h.TotalKWh += hour.KWh
		h.PeakPower = max(h.PeakPower, hour.PowerMax)
	}
	if s.powerEvery < time.Hour {
		h.Power, err = st.Power(ctx, topic, powerFrom, s.powerEvery)
		return h, err
	}
	h.Power = powerFromHours(hours, h.PowerEvery)
	return h, nil
}

func powerFromHours(hours []store.Hour, every int64) []store.PowerPoint {
	points := []store.PowerPoint{}
	var sum float64
	var samples int64
	for _, hour := range hours {
		at := hour.Start - hour.Start%every
		if len(points) == 0 || points[len(points)-1].At != at {
			points = append(points, store.PowerPoint{At: at})
			sum, samples = 0, 0
		}
		sum += hour.PowerSum
		samples += hour.Samples
		last := &points[len(points)-1]
		last.Average = sum / float64(samples)
		last.Peak = max(last.Peak, hour.PowerMax)
	}
	return points
}
