package plugs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xlanor/plugs/internal/store"
)

var (
	ErrUnknown = errors.New("no such plug")
	ErrLocked  = errors.New("this plug is locked")
	ErrOffline = errors.New("this plug is offline")
	ErrTimeout = errors.New("the plug did not confirm the change")
)

const (
	confirmWithin = 5 * time.Second
	actorPlug     = ""
)

type Plug struct {
	Topic   string         `json:"topic"`
	Name    string         `json:"name"`
	Locked  bool           `json:"locked"`
	Online  bool           `json:"online"`
	On      *bool          `json:"on"`
	Reading *store.Reading `json:"reading"`
	Meter   *Meter         `json:"meter"`
	Device  Device         `json:"device"`
}

type Meter struct {
	Apparent  float64 `json:"apparent_power"`
	Reactive  float64 `json:"reactive_power"`
	Today     float64 `json:"today_kwh"`
	Yesterday float64 `json:"yesterday_kwh"`
}

type Device struct {
	Firmware string `json:"firmware,omitempty"`
	IP       string `json:"ip,omitempty"`
	Signal   int    `json:"signal_dbm,omitempty"`
	Uptime   int64  `json:"uptime,omitempty"`
	Upgrade  string `json:"upgrade,omitempty"`
}

type Change struct {
	Name   *string `json:"name"`
	Locked *bool   `json:"locked"`
}

type request struct {
	on    bool
	any   bool
	actor string
	at    time.Time
}

type Registry struct {
	store     store.Store
	telemetry time.Duration
	publish   func(topic, name, value string) error

	mu       sync.Mutex
	plugs    map[string]Plug
	recorded map[string]bool
	requests map[string]request
	watchers map[chan Plug]struct{}
	log      *messageLog
}

func NewRegistry(ctx context.Context, st store.Store, telemetry time.Duration) (*Registry, error) {
	r := &Registry{
		store:     st,
		telemetry: telemetry,
		plugs:     map[string]Plug{},
		recorded:  map[string]bool{},
		requests:  map[string]request{},
		watchers:  map[chan Plug]struct{}{},
		log:       newMessageLog(),
	}
	saved, err := st.Plugs(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range saved {
		reading, err := st.LastReading(ctx, p.Topic)
		if err != nil {
			return nil, err
		}
		r.plugs[p.Topic] = Plug{Topic: p.Topic, Name: p.Name, Locked: p.Locked, Reading: reading}
		last, err := st.Switches(ctx, p.Topic, 1)
		if err != nil {
			return nil, err
		}
		if len(last) == 1 {
			r.recorded[p.Topic] = last[0].On
		}
	}
	return r, nil
}

func (r *Registry) List() []Plug {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.SortedFunc(maps.Values(r.plugs), func(a, b Plug) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Topic, b.Topic))
	})
}

func (r *Registry) Get(topic string) (Plug, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plugs[topic]
	return p, ok
}

func (r *Registry) Watch() (<-chan Plug, func()) {
	ch := make(chan Plug, 64)
	r.mu.Lock()
	r.watchers[ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.watchers, ch)
		r.mu.Unlock()
	}
}

func (r *Registry) Update(ctx context.Context, topic string, change Change) (Plug, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plugs[topic]
	if !ok {
		return Plug{}, ErrUnknown
	}
	if change.Name != nil {
		p.Name = *change.Name
	}
	if change.Locked != nil {
		p.Locked = *change.Locked
	}
	if err := r.store.SavePlug(ctx, store.Plug{Topic: p.Topic, Name: p.Name, Locked: p.Locked}); err != nil {
		return Plug{}, err
	}
	r.set(p)
	return p, nil
}

func (r *Registry) Switch(ctx context.Context, topic string, on bool, actor string) (Plug, error) {
	updates, stop := r.Watch()
	defer stop()

	p, err := r.request(topic, on, actor)
	if err != nil || (p.On != nil && *p.On == on) {
		return p, err
	}
	value := "OFF"
	if on {
		value = "ON"
	}
	if err := r.publish(topic, "POWER", value); err != nil {
		return p, err
	}

	ctx, cancel := context.WithTimeout(ctx, confirmWithin)
	defer cancel()
	for {
		select {
		case p := <-updates:
			if p.Topic == topic && p.On != nil && *p.On == on {
				return p, nil
			}
		case <-ctx.Done():
			return p, ErrTimeout
		}
	}
}

func (r *Registry) AskState(topic string) error {
	if _, known := r.Get(topic); !known {
		return ErrUnknown
	}
	return r.publish(topic, "POWER", "")
}

func (r *Registry) request(topic string, on bool, actor string) (Plug, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plugs[topic]
	switch {
	case !ok:
		return p, ErrUnknown
	case p.Locked:
		return p, ErrLocked
	case !p.Online:
		return p, ErrOffline
	}
	if p.On == nil || *p.On != on {
		r.requests[topic] = request{on: on, actor: actor, at: time.Now()}
	}
	return p, nil
}

func (r *Registry) configure(topic string) {
	if _, known := r.Get(topic); !known {
		return
	}
	period := strconv.Itoa(int(r.telemetry.Seconds()))
	err := errors.Join(
		r.publish(topic, "TelePeriod", period),
		r.publish(topic, "POWER", ""),
		r.publish(topic, "Status", "2"),
		r.publish(topic, "Status", "5"),
	)
	if err != nil {
		slog.Error("configure plug", "topic", topic, "error", err)
	}
}

func (r *Registry) receive(path string, payload []byte) {
	parts := strings.Split(path, "/")
	if len(parts) != 3 || parts[1] == "" {
		return
	}
	topic := parts[1]

	r.mu.Lock()
	defer r.mu.Unlock()
	var err error
	switch parts[0] + "/" + parts[2] {
	case "tele/LWT":
		err = r.connection(topic, string(payload) == "Online")
	case "tele/SENSOR":
		err = r.sensor(topic, payload)
	case "tele/STATE":
		r.health(topic, payload)
		err = r.result(topic, payload)
	case "stat/RESULT":
		err = r.result(topic, payload)
	case "stat/UPGRADE":
		r.upgradeReport(topic, string(payload))
	case "stat/STATUS2", "stat/STATUS5":
		r.identity(topic, payload)
	case "stat/POWER":
		err = r.power(topic, string(payload))
	}
	if _, known := r.plugs[topic]; known {
		r.log.add(topic, path, string(payload))
	}
	if err != nil {
		slog.Error("record plug message", "topic", path, "error", err)
	}
}

func (r *Registry) connection(topic string, online bool) error {
	p, ok := r.plugs[topic]
	if !ok {
		p = Plug{Topic: topic, Name: topic, Locked: true}
		if err := r.store.SavePlug(context.Background(), store.Plug{Topic: topic, Name: topic, Locked: true}); err != nil {
			return err
		}
		slog.Info("new plug", "topic", topic)
	}
	p.Online = online
	if !online {
		p.On = nil
	}
	r.set(p)
	return nil
}

func (r *Registry) sensor(topic string, payload []byte) error {
	p, ok := r.plugs[topic]
	if !ok {
		return nil
	}
	var message struct {
		ENERGY *struct {
			Total, Today, Yesterday             float64
			Power, ApparentPower, ReactivePower float64
			Factor, Voltage, Current            float64
		}
	}
	if err := json.Unmarshal(payload, &message); err != nil || message.ENERGY == nil {
		return err
	}
	e := message.ENERGY
	reading := store.Reading{
		At: time.Now().Unix(), Power: e.Power, Voltage: e.Voltage,
		Current: e.Current, Factor: e.Factor, TotalKWh: e.Total,
	}
	if err := r.store.AddReading(context.Background(), topic, reading); err != nil {
		return err
	}
	p.Reading = &reading
	p.Meter = &Meter{Apparent: e.ApparentPower, Reactive: e.ReactivePower, Today: e.Today, Yesterday: e.Yesterday}
	r.set(p)
	return nil
}

func (r *Registry) result(topic string, payload []byte) error {
	var state struct{ POWER string }
	if json.Unmarshal(payload, &state) != nil {
		return nil
	}
	return r.power(topic, state.POWER)
}

func (r *Registry) health(topic string, payload []byte) {
	p, ok := r.plugs[topic]
	var message struct {
		UptimeSec int64
		Wifi      struct{ Signal int }
	}
	if !ok || json.Unmarshal(payload, &message) != nil {
		return
	}
	p.Device.Uptime = message.UptimeSec
	p.Device.Signal = message.Wifi.Signal
	r.set(p)
}

func (r *Registry) identity(topic string, payload []byte) {
	p, ok := r.plugs[topic]
	var message struct {
		StatusFWR struct{ Version string }
		StatusNET struct{ IPAddress string }
	}
	if !ok || json.Unmarshal(payload, &message) != nil {
		return
	}
	p.Device.Firmware = cmp.Or(message.StatusFWR.Version, p.Device.Firmware)
	p.Device.IP = cmp.Or(message.StatusNET.IPAddress, p.Device.IP)
	r.set(p)
}

func (r *Registry) power(topic, value string) error {
	p, ok := r.plugs[topic]
	if !ok || (value != "ON" && value != "OFF") {
		return nil
	}
	on := value == "ON"
	if p.On != nil && *p.On == on {
		return nil
	}
	if last, seen := r.recorded[topic]; !seen || last != on {
		now := time.Now()
		actor := actorPlug
		if q, ok := r.requests[topic]; ok && (q.any || q.on == on) && now.Sub(q.at) < 2*confirmWithin {
			actor = q.actor
		}
		if err := r.store.AddSwitch(context.Background(), topic, store.Switch{At: now.Unix(), On: on, Actor: actor}); err != nil {
			return err
		}
		r.recorded[topic] = on
	}
	delete(r.requests, topic)
	p.On = &on
	r.set(p)
	return nil
}

func (r *Registry) set(p Plug) {
	r.plugs[p.Topic] = p
	for ch := range r.watchers {
		select {
		case ch <- p:
		default:
		}
	}
}
