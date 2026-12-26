package relay

import (
	"io"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/fakeplug"
	"github.com/xlanor/tasplug/internal/plugs"
	"github.com/xlanor/tasplug/internal/store"
)

type setup struct {
	t        *testing.T
	registry *plugs.Registry
	store    store.Store
	relay    *Relay
	plug     *fakeplug.Plug
	other    paho.Client

	mu   sync.Mutex
	seen map[string]string
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer listener.Close()
	return listener.Addr().String()
}

func otherBroker(t *testing.T, addr string) {
	t.Helper()
	server := mqtt.New(&mqtt.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	must(t, server.AddHook(new(auth.AllowHook), nil))
	must(t, server.AddListener(listeners.NewTCP(listeners.Config{ID: "other", Address: addr})))
	must(t, server.Serve())
	t.Cleanup(func() { server.Close() })
}

func start(t *testing.T, commands bool) *setup {
	t.Helper()
	t.Parallel()
	s := &setup{t: t, seen: map[string]string{}}
	var err error
	s.store, err = store.Open(t.Context(), "sqlite://"+t.TempDir()+"/plugs.db")
	must(t, err)
	t.Cleanup(func() { s.store.Close() })
	s.registry, err = plugs.NewRegistry(t.Context(), s.store, 10*time.Second)
	must(t, err)

	here, there := freeAddress(t), freeAddress(t)
	otherBroker(t, there)
	broker, err := plugs.StartBroker(plugs.BrokerConfig{Addr: here, Username: "plugs", Password: "p"}, s.registry)
	must(t, err)
	t.Cleanup(func() { broker.Close() })

	s.plug, err = fakeplug.Connect(fakeplug.Config{Broker: here, Username: "plugs", Password: "p", Topic: "lamp"})
	must(t, err)
	t.Cleanup(s.plug.Close)
	s.eventually("plug is ready", func() bool { p, ok := s.registry.Get("lamp"); return ok && p.On != nil })
	unlocked := false
	_, err = s.registry.Update(t.Context(), "lamp", plugs.Change{Locked: &unlocked})
	must(t, err)

	s.other = paho.NewClient(paho.NewClientOptions().AddBroker("tcp://" + there).SetClientID("other"))
	must(t, wait(s.other.Connect()))
	t.Cleanup(func() { s.other.Disconnect(50) })
	must(t, wait(s.other.Subscribe("#", 0, func(_ paho.Client, m paho.Message) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seen[m.Topic()] = string(m.Payload())
	})))

	target, err := url.Parse("mqtt://" + there)
	must(t, err)
	s.relay, err = Start(config.Relay{URL: target, Commands: commands}, NewClientID(), broker, s.registry)
	must(t, err)
	s.eventually("known plugs are announced", func() bool { return s.last("tele/lamp/LWT") == "Online" })
	return s
}

func wait(token paho.Token) error {
	token.Wait()
	return token.Error()
}

func (s *setup) last(topic string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[topic]
}

func (s *setup) isOn() bool {
	p, _ := s.registry.Get("lamp")
	return p.On != nil && *p.On
}

func (s *setup) command(name, value string) {
	s.t.Helper()
	must(s.t, wait(s.other.Publish("cmnd/lamp/"+name, 0, false, value)))
}

func (s *setup) eventually(what string, done func() bool) {
	s.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	s.t.Fatalf("never happened: %s", what)
}

func TestReportsReachTheOtherBroker(t *testing.T) {
	s := start(t, false)
	defer s.relay.Close()
	must(t, s.plug.Report(75, 3))
	s.eventually("reading arrives", func() bool { return s.last("tele/lamp/SENSOR") != "" })
	s.plug.PressButton()
	s.eventually("state arrives", func() bool { return s.last("stat/lamp/POWER") == "OFF" })
	s.plug.Publish("tasmota/discovery/AABBCC/config", `{"t":"lamp"}`)
	s.eventually("discovery arrives", func() bool { return s.last("tasmota/discovery/AABBCC/config") != "" })
}

func TestCommandsAreIgnoredUnlessEnabled(t *testing.T) {
	s := start(t, false)
	defer s.relay.Close()
	s.command("POWER", "OFF")
	time.Sleep(300 * time.Millisecond)
	if !s.isOn() {
		t.Fatal("the other broker switched the plug")
	}
}

func TestCommandsSwitchThePlug(t *testing.T) {
	s := start(t, true)
	defer s.relay.Close()
	time.Sleep(200 * time.Millisecond)
	s.command("POWER", "OFF")
	s.eventually("plug turns off", func() bool { return !s.isOn() })
	s.command("Power1", "toggle")
	s.eventually("plug turns on", s.isOn)
	changes, err := s.store.Switches(t.Context(), "lamp", 1)
	must(t, err)
	if changes[0].Actor != "relay" {
		t.Fatalf("unexpected history %+v", changes)
	}
	s.command("Restart", "1")
	s.command("STATE", "")
	s.eventually("state is repeated", func() bool { return s.last("stat/lamp/RESULT") == `{"POWER":"ON"}` })
}

func TestLockedPlugsStayLocked(t *testing.T) {
	s := start(t, true)
	defer s.relay.Close()
	locked := true
	_, err := s.registry.Update(t.Context(), "lamp", plugs.Change{Locked: &locked})
	must(t, err)
	time.Sleep(200 * time.Millisecond)
	s.command("POWER", "OFF")
	s.eventually("the real state is sent back", func() bool { return s.last("stat/lamp/POWER") == "ON" })
	if !s.isOn() {
		t.Fatal("a locked plug was switched")
	}
}

func TestClosingMarksPlugsOffline(t *testing.T) {
	s := start(t, false)
	s.relay.Close()
	s.eventually("plug is marked offline", func() bool { return s.last("tele/lamp/LWT") == "Offline" })
}

func TestRelayCannotPointAtItself(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), "sqlite://"+t.TempDir()+"/plugs.db")
	must(t, err)
	defer st.Close()
	registry, err := plugs.NewRegistry(t.Context(), st, 10*time.Second)
	must(t, err)
	addr, id := freeAddress(t), NewClientID()
	broker, err := plugs.StartBroker(plugs.BrokerConfig{Addr: addr, Username: "plugs", Password: "p", RefuseClient: id}, registry)
	must(t, err)
	defer broker.Close()
	client := paho.NewClient(paho.NewClientOptions().AddBroker("tcp://" + addr).SetClientID(id).SetUsername("plugs").SetPassword("p"))
	if wait(client.Connect()) == nil {
		t.Fatal("the relay connected to its own server")
	}
}
