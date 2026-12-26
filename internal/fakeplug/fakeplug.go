package fakeplug

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Config struct {
	Broker   string
	Username string
	Password string
	Topic    string
	Watts    float64
	Every    time.Duration
}

type Plug struct {
	cfg    Config
	client mqtt.Client
	stop   chan struct{}

	mu     sync.Mutex
	on     bool
	total  float64
	period string
	silent bool
	web    string
}

func Connect(cfg Config) (*Plug, error) {
	p := &Plug{cfg: cfg, stop: make(chan struct{}), on: true, total: 12.5}
	p.client = mqtt.NewClient(mqtt.NewClientOptions().
		AddBroker("tcp://"+cfg.Broker).SetClientID("fake-"+cfg.Topic).
		SetUsername(cfg.Username).SetPassword(cfg.Password).
		SetWill("tele/"+cfg.Topic+"/LWT", "Offline", 1, true).
		SetOnConnectHandler(p.connected))
	if token := p.client.Connect(); token.Wait() && token.Error() != nil {
		return nil, token.Error()
	}
	if cfg.Every > 0 {
		go p.report()
	}
	return p, nil
}

func (p *Plug) connected(client mqtt.Client) {
	client.Publish("tele/"+p.cfg.Topic+"/LWT", 1, true, "Online").Wait()
	client.Subscribe("cmnd/"+p.cfg.Topic+"/#", 0, p.command)
}

func (p *Plug) command(client mqtt.Client, message mqtt.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	payload := string(message.Payload())
	switch message.Topic() {
	case "cmnd/" + p.cfg.Topic + "/TelePeriod":
		p.period = payload
		client.Publish("stat/"+p.cfg.Topic+"/RESULT", 0, false, fmt.Sprintf(`{"TelePeriod":%q}`, payload))
	case "cmnd/" + p.cfg.Topic + "/WebPassword":
		p.web = payload
	case "cmnd/" + p.cfg.Topic + "/Upgrade":
		client.Publish("stat/"+p.cfg.Topic+"/UPGRADE", 0, false, "Successful. Restarting")
	case "cmnd/" + p.cfg.Topic + "/Status":
		switch payload {
		case "2":
			client.Publish("stat/"+p.cfg.Topic+"/STATUS2", 0, false, `{"StatusFWR":{"Version":"14.2.0(tasmota)"}}`)
		case "5":
			client.Publish("stat/"+p.cfg.Topic+"/STATUS5", 0, false, `{"StatusNET":{"Hostname":"fake","IPAddress":"192.0.2.20"}}`)
		}
	case "cmnd/" + p.cfg.Topic + "/POWER":
		if p.silent {
			return
		}
		if payload != "" {
			p.on = payload == "ON"
		}
		p.announce(client)
	}
}

func (p *Plug) announce(client mqtt.Client) {
	state := "OFF"
	if p.on {
		state = "ON"
	}
	client.Publish("stat/"+p.cfg.Topic+"/RESULT", 0, false, fmt.Sprintf(`{"POWER":%q}`, state))
	client.Publish("stat/"+p.cfg.Topic+"/POWER", 0, false, state)
}

func (p *Plug) PressButton() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.on = !p.on
	p.announce(p.client)
}

func (p *Plug) IgnoreCommands() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.silent = true
}

func (p *Plug) WebPassword() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.web
}

func (p *Plug) Period() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.period
}

func (p *Plug) Publish(topic, payload string) {
	p.client.Publish(topic, 0, false, payload).Wait()
}

func (p *Plug) Report(watts, total float64) error {
	payload, err := json.Marshal(map[string]any{
		"Time": time.Now().Format("2006-01-02T15:04:05"),
		"ENERGY": map[string]any{
			"TotalStartTime": "2026-01-01T00:00:00", "Total": total, "Yesterday": 0.4, "Today": 0.2, "Period": 0,
			"Power": watts, "ApparentPower": watts + 1, "ReactivePower": 12, "Factor": 0.98,
			"Voltage": 240, "Current": math.Round(watts/240*1000) / 1000,
		},
	})
	if err != nil {
		return err
	}
	token := p.client.Publish("tele/"+p.cfg.Topic+"/SENSOR", 0, false, payload)
	token.Wait()
	return token.Error()
}

func (p *Plug) ReportState(uptime time.Duration) {
	p.mu.Lock()
	state := "OFF"
	if p.on {
		state = "ON"
	}
	p.mu.Unlock()
	p.Publish("tele/"+p.cfg.Topic+"/STATE", fmt.Sprintf(`{"UptimeSec":%d,"POWER":%q,"Wifi":{"RSSI":74,"Signal":-63}}`, int(uptime.Seconds()), state))
}

func (p *Plug) report() {
	started := time.Now()
	tick := time.NewTicker(p.cfg.Every)
	defer tick.Stop()
	for {
		p.mu.Lock()
		watts := 0.0
		if p.on {
			watts = math.Round(p.cfg.Watts * (0.85 + 0.3*rand.Float64()))
		}
		p.total += watts * p.cfg.Every.Hours() / 1000
		total := p.total
		p.mu.Unlock()
		p.Report(watts, total)
		p.ReportState(time.Since(started))
		select {
		case <-tick.C:
		case <-p.stop:
			return
		}
	}
}

func (p *Plug) Close() {
	close(p.stop)
	p.client.Publish("tele/"+p.cfg.Topic+"/LWT", 1, true, "Offline").Wait()
	p.client.Disconnect(100)
}
