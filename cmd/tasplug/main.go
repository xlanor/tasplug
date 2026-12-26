package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/xlanor/tasplug/internal/api"
	"github.com/xlanor/tasplug/internal/auth"
	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/page"
	"github.com/xlanor/tasplug/internal/plugs"
	"github.com/xlanor/tasplug/internal/relay"
	"github.com/xlanor/tasplug/internal/store"
)

const longPassword = 32

func main() {
	run := serve
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			run = healthcheck
		case "end-sessions":
			run = endSessions
		case "reset-user":
			run = resetUser
		default:
			run = func() error { return errors.New("usage: tasplug [healthcheck | end-sessions | reset-user]") }
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(cfg.MQTTPassword) > longPassword {
		slog.Warn("MQTT_PASSWORD is long; some Tasmota plugs cannot save more than about 32 characters")
	}

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	registry, err := plugs.NewRegistry(ctx, st, cfg.Telemetry)
	if err != nil {
		return err
	}
	static, err := page.Handler()
	if err != nil {
		return err
	}
	relayID := relay.NewClientID()
	broker, err := plugs.StartBroker(plugs.BrokerConfig{
		Addr: cfg.MQTTAddr, Username: cfg.MQTTUsername, Password: cfg.MQTTPassword, RefuseClient: relayID,
	}, registry)
	if err != nil {
		return err
	}
	defer broker.Close()
	if cfg.Relay != nil {
		link, err := relay.Start(*cfg.Relay, relayID, broker, registry)
		if err != nil {
			return err
		}
		defer link.Close()
	}

	signIn := auth.New(cfg.Auth, st, cfg.PublicURL)
	if err := signIn.Start(ctx); err != nil {
		return err
	}

	go prune(ctx, st, cfg.RetentionDays)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.Handler(registry, st, signIn, static),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("ready", "http", cfg.HTTPAddr, "mqtt", cfg.MQTTAddr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	closing, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(closing)
}

func prune(ctx context.Context, st store.Store, days int) {
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	for {
		if err := st.Prune(ctx, time.Now().AddDate(0, 0, -days)); err != nil && ctx.Err() == nil {
			slog.Error("delete old readings", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-daily.C:
		}
	}
}

func resetUser() error {
	return maintain(store.Store.ResetUsers, "The local user was removed and everyone was signed out. Open the page to set up again.")
}

func endSessions() error {
	return maintain(store.Store.EndSessions, "Everyone was signed out.")
}

func maintain(change func(store.Store, context.Context) error, done string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := change(st, ctx); err != nil {
		return err
	}
	fmt.Println(done)
	return nil
}

func healthcheck() error {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New(response.Status)
	}
	return nil
}
