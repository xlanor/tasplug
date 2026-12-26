package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr      string
	MQTTAddr      string
	DatabaseURL   string
	PublicURL     *url.URL
	MQTTUsername  string
	MQTTPassword  string
	Telemetry     time.Duration
	RetentionDays int
	Auth          Auth
	Relay         *Relay
}

type Relay struct {
	URL      *url.URL
	Username string
	Password string
	Commands bool
}

type Auth struct {
	Disabled bool
	Local    bool
	OIDC     *OIDC
}

type OIDC struct {
	Issuer         string
	ClientID       string
	ClientSecret   string
	NativeClientID string
	ProviderName   string
	AllowedEmails  []string
	AllowedGroups  []string
	AllowAnyone    bool
}

func Load() (Config, error) {
	var errs []error
	c := Config{
		HTTPAddr:     env("HTTP_ADDR", ":8080"),
		MQTTAddr:     env("MQTT_ADDR", ":1883"),
		DatabaseURL:  env("DATABASE_URL", "sqlite:///data/plugs.db"),
		MQTTUsername: env("MQTT_USERNAME", "plugs"),
		MQTTPassword: os.Getenv("MQTT_PASSWORD"),
	}
	if c.MQTTPassword == "" {
		errs = append(errs, errors.New("MQTT_PASSWORD is required"))
	}

	public, err := url.Parse(strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/"))
	if err != nil || (public.Scheme != "http" && public.Scheme != "https") || public.Host == "" || public.Path != "" {
		errs = append(errs, errors.New("PUBLIC_URL must look like https://tasplug.example.com, without a path"))
	}
	c.PublicURL = public

	seconds, err := number("TELEMETRY_SECONDS", 10, 10, 300)
	errs = append(errs, err)
	c.Telemetry = time.Duration(seconds) * time.Second

	c.RetentionDays, err = number("RETENTION_DAYS", 90, 8, 36500)
	errs = append(errs, err)

	c.Auth, err = loadAuth()
	errs = append(errs, err)

	c.Relay, err = loadRelay()
	errs = append(errs, err)

	return c, errors.Join(errs...)
}

func loadRelay() (*Relay, error) {
	raw := os.Getenv("RELAY_URL")
	if raw == "" {
		return nil, nil
	}
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "mqtt" && target.Scheme != "mqtts") || target.Hostname() == "" || target.User != nil {
		return nil, errors.New("RELAY_URL must look like mqtt://broker.example.com:1883 or mqtts://broker.example.com:8883, without a username or password")
	}
	return &Relay{
		URL:      target,
		Username: os.Getenv("RELAY_USERNAME"),
		Password: os.Getenv("RELAY_PASSWORD"),
		Commands: os.Getenv("RELAY_COMMANDS") == "true",
	}, nil
}

func loadAuth() (Auth, error) {
	switch mode := env("AUTH_MODE", "local"); mode {
	case "disabled":
		return Auth{Disabled: true}, nil
	case "local":
		return Auth{Local: true}, nil
	case "oidc", "both":
		o, err := loadOIDC()
		return Auth{Local: mode == "both", OIDC: o}, err
	default:
		return Auth{}, errors.New("AUTH_MODE must be local, oidc, both or disabled")
	}
}

func loadOIDC() (*OIDC, error) {
	o := &OIDC{
		Issuer:         os.Getenv("OIDC_ISSUER"),
		ClientID:       os.Getenv("OIDC_CLIENT_ID"),
		ClientSecret:   os.Getenv("OIDC_CLIENT_SECRET"),
		NativeClientID: os.Getenv("OIDC_NATIVE_CLIENT_ID"),
		ProviderName:   env("OIDC_PROVIDER_NAME", "single sign-on"),
		AllowedEmails:  list("OIDC_ALLOWED_EMAILS"),
		AllowedGroups:  list("OIDC_ALLOWED_GROUPS"),
		AllowAnyone:    os.Getenv("OIDC_ALLOW_ANYONE") == "true",
	}
	if o.Issuer == "" || o.ClientID == "" {
		return o, errors.New("this AUTH_MODE needs OIDC_ISSUER and OIDC_CLIENT_ID")
	}
	if len(o.AllowedEmails) == 0 && len(o.AllowedGroups) == 0 && !o.AllowAnyone {
		return o, errors.New("set OIDC_ALLOWED_EMAILS or OIDC_ALLOWED_GROUPS, or OIDC_ALLOW_ANYONE=true to admit every account at the provider")
	}
	return o, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func list(key string) []string {
	var out []string
	for part := range strings.SplitSeq(os.Getenv(key), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func number(key string, fallback, low, high int) (int, error) {
	n, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%s must be a whole number from %d to %d", key, low, high)
	}
	return n, nil
}
