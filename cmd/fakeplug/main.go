package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xlanor/tasplug/internal/fakeplug"
)

func main() {
	cfg := fakeplug.Config{Password: os.Getenv("MQTT_PASSWORD")}
	flag.StringVar(&cfg.Broker, "broker", "localhost:1883", "MQTT broker host and port")
	flag.StringVar(&cfg.Username, "username", "plugs", "MQTT username")
	flag.StringVar(&cfg.Topic, "topic", "fake_lamp", "topic of the pretend plug")
	flag.Float64Var(&cfg.Watts, "watts", 60, "typical power draw")
	flag.DurationVar(&cfg.Every, "every", 2*time.Second, "time between readings")
	flag.Parse()

	plug, err := fakeplug.Connect(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer plug.Close()
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	<-done
}
