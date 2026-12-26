package relay

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/plugs"
)

const (
	actor         = "relay"
	reportsQueued = 1024
	commandsQueue = 32
	sendWithin    = 5 * time.Second
	closeWithin   = time.Second
)

type command struct {
	topic string
	value string
}

type Relay struct {
	cfg      config.Relay
	broker   *plugs.Broker
	registry *plugs.Registry
	client   mqtt.Client
	reports  chan plugs.Report
	commands chan command
	stop     context.CancelFunc
	workers  sync.WaitGroup
}

func NewClientID() string { return "tasplug-relay-" + rand.Text()[:8] }

func Start(cfg config.Relay, clientID string, broker *plugs.Broker, registry *plugs.Registry) (*Relay, error) {
	ctx, stop := context.WithCancel(context.Background())
	r := &Relay{
		cfg:      cfg,
		broker:   broker,
		registry: registry,
		reports:  make(chan plugs.Report, reportsQueued),
		commands: make(chan command, commandsQueue),
		stop:     stop,
	}
	r.client = mqtt.NewClient(mqtt.NewClientOptions().
		AddBroker(address(cfg)).SetClientID(clientID).
		SetUsername(cfg.Username).SetPassword(cfg.Password).
		SetConnectRetry(true).SetConnectRetryInterval(5 * time.Second).SetMaxReconnectInterval(time.Minute).
		SetOnConnectHandler(r.connected).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { slog.Warn("relay disconnected", "error", err) }))

	if err := broker.OnReport(r.queue); err != nil {
		stop()
		return nil, err
	}
	r.workers.Go(func() { r.forward(ctx) })
	r.workers.Go(func() { r.obey(ctx) })
	r.client.Connect()
	return r, nil
}

func address(cfg config.Relay) string {
	scheme, port := "tcp", "1883"
	if cfg.URL.Scheme == "mqtts" {
		scheme, port = "ssl", "8883"
	}
	if given := cfg.URL.Port(); given != "" {
		port = given
	}
	return scheme + "://" + net.JoinHostPort(cfg.URL.Hostname(), port)
}

func (r *Relay) connected(client mqtt.Client) {
	slog.Info("relay connected", "broker", r.cfg.URL.Host, "commands", r.cfg.Commands)
	for _, report := range r.broker.Retained() {
		r.queue(report)
	}
	if r.cfg.Commands {
		client.Subscribe("cmnd/+/+", 1, r.received)
	}
}

func (r *Relay) queue(report plugs.Report) {
	select {
	case r.reports <- report:
	default:
	}
}

func (r *Relay) forward(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case report := <-r.reports:
			if r.client.IsConnectionOpen() {
				r.send(report, sendWithin)
			}
		}
	}
}

func (r *Relay) send(report plugs.Report, within time.Duration) {
	var qos byte
	if report.Retain {
		qos = 1
	}
	r.client.Publish(report.Topic, qos, report.Retain, report.Payload).WaitTimeout(within)
}

func (r *Relay) received(_ mqtt.Client, message mqtt.Message) {
	parts := strings.Split(message.Topic(), "/")
	if message.Retained() || len(parts) != 3 {
		return
	}
	wanted := command{topic: parts[1], value: strings.ToUpper(strings.TrimSpace(string(message.Payload())))}
	switch strings.ToUpper(parts[2]) {
	case "POWER", "POWER1":
	case "STATE":
		wanted.value = ""
	default:
		return
	}
	select {
	case r.commands <- wanted:
	default:
		slog.Warn("relay dropped a command", "topic", wanted.topic)
	}
}

func (r *Relay) obey(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case wanted := <-r.commands:
			if err := r.apply(ctx, wanted); err != nil {
				slog.Warn("relay command refused", "topic", wanted.topic, "error", err)
				r.repeatState(wanted.topic)
			}
		}
	}
}

func (r *Relay) apply(ctx context.Context, wanted command) error {
	plug, known := r.registry.Get(wanted.topic)
	if !known {
		return plugs.ErrUnknown
	}
	var on bool
	switch wanted.value {
	case "":
		return r.registry.AskState(wanted.topic)
	case "ON", "1", "TRUE":
		on = true
	case "OFF", "0", "FALSE":
	case "TOGGLE", "2":
		if plug.On == nil {
			return plugs.ErrOffline
		}
		on = !*plug.On
	default:
		return errors.New("unknown power value")
	}
	_, err := r.registry.Switch(ctx, wanted.topic, on, actor)
	return err
}

func (r *Relay) repeatState(topic string) {
	plug, known := r.registry.Get(topic)
	if !known || plug.On == nil {
		return
	}
	state := "OFF"
	if *plug.On {
		state = "ON"
	}
	r.queue(plugs.Report{Topic: "stat/" + topic + "/RESULT", Payload: []byte(`{"POWER":"` + state + `"}`)})
	r.queue(plugs.Report{Topic: "stat/" + topic + "/POWER", Payload: []byte(state)})
}

func (r *Relay) Close() {
	r.stop()
	r.workers.Wait()
	if r.client.IsConnectionOpen() {
		for _, plug := range r.registry.List() {
			if plug.Online {
				r.send(plugs.Report{Topic: "tele/" + plug.Topic + "/LWT", Payload: []byte("Offline"), Retain: true}, closeWithin)
			}
		}
	}
	r.client.Disconnect(250)
}
