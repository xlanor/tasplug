package plugs

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"strings"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

type Broker struct {
	server *mqtt.Server
}

type BrokerConfig struct {
	Addr         string
	Username     string
	Password     string
	RefuseClient string
}

type Report struct {
	Topic   string
	Payload []byte
	Retain  bool
}

var reportFilters = []string{"tele/+/+", "stat/+/+", "tasmota/#"}

func StartBroker(cfg BrokerConfig, registry *Registry) (*Broker, error) {
	server := mqtt.New(&mqtt.Options{InlineClient: true, Logger: slog.Default().With("part", "mqtt")})
	b := &Broker{server: server}
	registry.publish = b.command

	if err := server.AddHook(&plugAccess{cfg: cfg, subscribed: registry.configure}, nil); err != nil {
		return nil, err
	}
	if err := server.AddListener(listeners.NewTCP(listeners.Config{ID: "plugs", Address: cfg.Addr})); err != nil {
		return nil, err
	}
	for i, filter := range []string{"tele/+/+", "stat/+/+"} {
		err := server.Subscribe(filter, i+1, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
			registry.receive(pk.TopicName, pk.Payload)
		})
		if err != nil {
			return nil, err
		}
	}
	return b, server.Serve()
}

func (b *Broker) OnReport(handle func(Report)) error {
	for i, filter := range reportFilters {
		err := b.server.Subscribe(filter, 100+i, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
			handle(Report{Topic: pk.TopicName, Payload: pk.Payload, Retain: pk.FixedHeader.Retain})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *Broker) Retained() []Report {
	var reports []Report
	for _, filter := range reportFilters {
		for _, pk := range b.server.Topics.Messages(filter) {
			reports = append(reports, Report{Topic: pk.TopicName, Payload: pk.Payload, Retain: true})
		}
	}
	return reports
}

func (b *Broker) command(topic, name, value string) error {
	return b.server.Publish("cmnd/"+topic+"/"+name, []byte(value), false, 0)
}

func (b *Broker) Close() error { return b.server.Close() }

type plugAccess struct {
	mqtt.HookBase
	cfg        BrokerConfig
	subscribed func(topic string)
}

func (*plugAccess) ID() string { return "plug-access" }

func (*plugAccess) Provides(hook byte) bool {
	return hook == mqtt.OnConnectAuthenticate || hook == mqtt.OnACLCheck || hook == mqtt.OnSubscribed
}

func (h *plugAccess) OnConnectAuthenticate(_ *mqtt.Client, pk packets.Packet) bool {
	if h.cfg.RefuseClient != "" && pk.Connect.ClientIdentifier == h.cfg.RefuseClient {
		slog.Error("the relay is pointed at this server itself")
		return false
	}
	return same(pk.Connect.Username, h.cfg.Username) && same(pk.Connect.Password, h.cfg.Password)
}

func (*plugAccess) OnACLCheck(_ *mqtt.Client, topic string, write bool) bool {
	prefix, _, _ := strings.Cut(topic, "/")
	if write {
		return prefix == "tele" || prefix == "stat" || prefix == "tasmota"
	}
	return prefix == "cmnd"
}

func (h *plugAccess) OnSubscribed(_ *mqtt.Client, pk packets.Packet, _ []byte) {
	for _, sub := range pk.Filters {
		if parts := strings.Split(sub.Filter, "/"); len(parts) == 3 && parts[0] == "cmnd" {
			h.subscribed(parts[1])
		}
	}
}

func same(given []byte, want string) bool {
	a, b := sha256.Sum256(given), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
