package api

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xlanor/tasplug/internal/auth"
	"github.com/xlanor/tasplug/internal/plugbackup"
	"github.com/xlanor/tasplug/internal/plugs"
	"github.com/xlanor/tasplug/internal/respond"
	"github.com/xlanor/tasplug/internal/store"
)

const (
	maxName        = 60
	switchesShown  = 50
	keepAliveEvery = 25 * time.Second
)

//go:embed openapi.yaml
var spec []byte

type API struct {
	registry *plugs.Registry
	store    store.Store
	backups  *plugbackup.Client
}

func Handler(registry *plugs.Registry, st store.Store, signIn *auth.Auth, page http.Handler) http.Handler {
	a := &API{registry: registry, store: st, backups: plugbackup.New()}

	private := http.NewServeMux()
	private.HandleFunc("GET /api/v1/me", a.me)
	private.HandleFunc("GET /api/v1/plugs", a.list)
	private.HandleFunc("PATCH /api/v1/plugs/{topic}", a.update)
	private.HandleFunc("PUT /api/v1/plugs/{topic}/power", a.power)
	private.HandleFunc("GET /api/v1/plugs/{topic}/history", a.history)
	private.HandleFunc("GET /api/v1/plugs/{topic}/switches", a.switches)
	private.HandleFunc("POST /api/v1/plugs/{topic}/commands", a.command)
	private.HandleFunc("PUT /api/v1/plugs/{topic}/web-password", a.webPassword)
	private.HandleFunc("POST /api/v1/plugs/{topic}/upgrade", a.upgrade)
	private.HandleFunc("POST /api/v1/plugs/{topic}/backup", a.backup)
	private.HandleFunc("GET /api/v1/plugs/{topic}/messages", a.messages)
	private.HandleFunc("GET /api/v1/events", a.events)

	mux := http.NewServeMux()
	signIn.Routes(mux)
	mux.Handle("/api/", signIn.Require(private))
	mux.HandleFunc("GET /api/v1/openapi.yaml", a.spec)
	mux.HandleFunc("GET /healthz", a.health)
	mux.Handle("/", page)
	return http.NewCrossOriginProtection().Handler(secureHeaders(mux))
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (a *API) spec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Write(spec)
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Ping(r.Context()); err != nil {
		respond.Error(w, http.StatusServiceUnavailable, "the database is not reachable")
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	respond.JSON(w, http.StatusOK, map[string]string{"user": auth.Actor(r.Context())})
}

func (a *API) list(w http.ResponseWriter, _ *http.Request) {
	respond.JSON(w, http.StatusOK, a.registry.List())
}

func (a *API) update(w http.ResponseWriter, r *http.Request) {
	var change plugs.Change
	if !respond.Decode(w, r, &change) {
		return
	}
	if change.Name != nil {
		name := strings.TrimSpace(*change.Name)
		if name == "" || utf8.RuneCountInString(name) > maxName {
			respond.Error(w, http.StatusBadRequest, fmt.Sprintf("a name must be 1 to %d characters", maxName))
			return
		}
		change.Name = &name
	}
	plug, err := a.registry.Update(r.Context(), r.PathValue("topic"), change)
	reply(w, plug, err)
}

func (a *API) power(w http.ResponseWriter, r *http.Request) {
	var wanted struct {
		On *bool `json:"on"`
	}
	if !respond.Decode(w, r, &wanted) {
		return
	}
	if wanted.On == nil {
		respond.Error(w, http.StatusBadRequest, `send {"on": true} or {"on": false}`)
		return
	}
	plug, err := a.registry.Switch(r.Context(), r.PathValue("topic"), *wanted.On, auth.Actor(r.Context()))
	reply(w, plug, err)
}

func (a *API) history(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("range")
	chosen, ok := spans[name]
	if !ok {
		respond.Error(w, http.StatusBadRequest, "range must be 1h, 24h, 7d, 30d or 90d")
		return
	}
	topic := r.PathValue("topic")
	if _, known := a.registry.Get(topic); !known {
		reply(w, nil, plugs.ErrUnknown)
		return
	}
	found, err := loadHistory(r.Context(), a.store, topic, name, chosen, time.Now())
	reply(w, found, err)
}

func (a *API) switches(w http.ResponseWriter, r *http.Request) {
	topic := r.PathValue("topic")
	if _, known := a.registry.Get(topic); !known {
		reply(w, nil, plugs.ErrUnknown)
		return
	}
	found, err := a.store.Switches(r.Context(), topic, switchesShown)
	reply(w, found, err)
}

func (a *API) command(w http.ResponseWriter, r *http.Request) {
	var given struct {
		Command string `json:"command"`
	}
	if !respond.Decode(w, r, &given) {
		return
	}
	finish(w, a.registry.Command(r.PathValue("topic"), given.Command, auth.Actor(r.Context())))
}

func (a *API) webPassword(w http.ResponseWriter, r *http.Request) {
	var given struct {
		Password string `json:"password"`
	}
	if !respond.Decode(w, r, &given) {
		return
	}
	finish(w, a.registry.SetWebPassword(r.PathValue("topic"), given.Password, auth.Actor(r.Context())))
}

func (a *API) upgrade(w http.ResponseWriter, r *http.Request) {
	finish(w, a.registry.Upgrade(r.PathValue("topic"), auth.Actor(r.Context())))
}

func (a *API) backup(w http.ResponseWriter, r *http.Request) {
	var given struct {
		Password string `json:"password"`
	}
	if !respond.Decode(w, r, &given) {
		return
	}
	plug, known := a.registry.Get(r.PathValue("topic"))
	if !known {
		reply(w, nil, plugs.ErrUnknown)
		return
	}
	file, err := a.backups.Fetch(r.Context(), plug.Device.IP, given.Password)
	if err != nil {
		reply(w, nil, err)
		return
	}
	slog.Info("plug backup downloaded", "topic", plug.Topic, "user", auth.Actor(r.Context()))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(file)
}

func finish(w http.ResponseWriter, err error) {
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) messages(w http.ResponseWriter, r *http.Request) {
	recent, updates, stop, err := a.registry.Messages(r.PathValue("topic"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	defer stop()
	stream(w, r, "message", recent, updates)
}

func (a *API) events(w http.ResponseWriter, r *http.Request) {
	updates, stop := a.registry.Watch()
	defer stop()
	stream(w, r, "plug", a.registry.List(), updates)
}

func stream[T any](w http.ResponseWriter, r *http.Request, name string, first []T, updates <-chan T) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out := http.NewResponseController(w)
	send := func(item T) error {
		data, err := json.Marshal(item)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
		return err
	}
	for _, item := range first {
		if send(item) != nil {
			return
		}
	}
	keepAlive := time.NewTicker(keepAliveEvery)
	defer keepAlive.Stop()
	for {
		if out.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case item := <-updates:
			if send(item) != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
		}
	}
}

func reply(w http.ResponseWriter, body any, err error) {
	switch {
	case err == nil:
		respond.JSON(w, http.StatusOK, body)
	case errors.Is(err, plugs.ErrUnknown):
		respond.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, plugs.ErrLocked), errors.Is(err, plugs.ErrReadOnly), errors.Is(err, plugs.ErrOffline):
		respond.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, plugs.ErrBadCommand), errors.Is(err, plugs.ErrBadPassword):
		respond.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, plugbackup.ErrPassword):
		respond.Error(w, http.StatusForbidden, err.Error())
	case errors.Is(err, plugbackup.ErrUnreachable), errors.Is(err, plugbackup.ErrUnexpected):
		respond.Error(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, plugs.ErrTimeout):
		respond.Error(w, http.StatusGatewayTimeout, err.Error())
	default:
		slog.Error("handle request", "error", err)
		respond.Error(w, http.StatusInternalServerError, "something went wrong")
	}
}
