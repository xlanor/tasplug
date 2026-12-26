package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/respond"
	"github.com/xlanor/tasplug/internal/store"
)

const (
	sessionCookie = "plugs_session"
	sessionIdle   = 30 * 24 * time.Hour
	sessionLimit  = 90 * 24 * time.Hour
	renewAfter    = 24 * time.Hour
	failureDelay  = time.Second

	methodLocal = "local"
	methodOIDC  = "oidc"
)

var errSetupFirst = errors.New("create the local user first")

type actorKey struct{}

type Auth struct {
	cfg      config.Auth
	store    store.Store
	secure   bool
	provider *provider
	apps     *appCodes
	local    *localUsers
}

type session struct {
	Token   string `json:"token"`
	User    string `json:"user"`
	Expires int64  `json:"expires"`
}

type credentials struct {
	Code     string `json:"code"`
	Verifier string `json:"verifier"`
	Username string `json:"username"`
	Password string `json:"password"`
	IDToken  string `json:"id_token"`
}

type methods struct {
	Disabled      bool         `json:"disabled"`
	SetupRequired bool         `json:"setup_required"`
	Local         bool         `json:"local"`
	OIDC          *oidcMethods `json:"oidc"`
}

type oidcMethods struct {
	Name           string `json:"name"`
	Issuer         string `json:"issuer"`
	NativeClientID string `json:"native_client_id,omitempty"`
}

func New(cfg config.Auth, st store.Store, public *url.URL) *Auth {
	a := &Auth{cfg: cfg, store: st, secure: public.Scheme == "https", apps: newAppCodes()}
	if !cfg.Disabled {
		a.local = &localUsers{store: st}
	}
	if cfg.OIDC != nil {
		a.provider = newProvider(*cfg.OIDC, public.String()+"/auth/callback")
	}
	return a
}

func Actor(ctx context.Context) string {
	actor, _ := ctx.Value(actorKey{}).(string)
	return actor
}

func (a *Auth) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth", a.describe)
	mux.HandleFunc("POST /api/v1/sessions", a.createSession)
	mux.HandleFunc("DELETE /api/v1/session", a.endSession)
	mux.HandleFunc("POST /auth/session", a.createCookie)
	if a.local != nil {
		mux.HandleFunc("POST /api/v1/setup", a.setup)
	}
	if a.provider != nil {
		mux.HandleFunc("GET /auth/oidc", a.begin)
		mux.HandleFunc("GET /auth/app", a.beginApp)
		mux.HandleFunc("GET /auth/callback", a.callback)
	}
}

func (a *Auth) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor := "web"
		if !a.cfg.Disabled {
			found, err := a.store.Session(r.Context(), hash(presentedToken(r)))
			if err != nil {
				slog.Error("read session", "error", err)
				respond.Error(w, http.StatusInternalServerError, "could not check your sign-in")
				return
			}
			if found == nil || !a.accepts(found.Method) {
				respond.Error(w, http.StatusUnauthorized, "sign in first")
				return
			}
			a.renew(r.Context(), *found)
			actor = found.Actor
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, actor)))
	})
}

func presentedToken(r *http.Request) string {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return token
	}
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		return cookie.Value
	}
	return ""
}

func (a *Auth) Start(ctx context.Context) error {
	_, err := a.setupRequired(ctx)
	return err
}

func (a *Auth) SetupCode(ctx context.Context) (string, error) {
	if a.local == nil {
		return "", nil
	}
	return a.local.setupCode(ctx)
}

func (a *Auth) setupRequired(ctx context.Context) (bool, error) {
	code, err := a.SetupCode(ctx)
	return code != "", err
}

func (a *Auth) accepts(method string) bool {
	return (method == methodLocal && a.cfg.Local) || (method == methodOIDC && a.provider != nil)
}

func (a *Auth) describe(w http.ResponseWriter, r *http.Request) {
	setup, err := a.setupRequired(r.Context())
	if err != nil {
		slog.Error("check for a local user", "error", err)
		respond.Error(w, http.StatusInternalServerError, "could not check sign-in")
		return
	}
	available := methods{Disabled: a.cfg.Disabled, SetupRequired: setup, Local: a.cfg.Local && !setup}
	if o := a.cfg.OIDC; o != nil && !setup {
		available.OIDC = &oidcMethods{Name: o.ProviderName, Issuer: o.Issuer, NativeClientID: o.NativeClientID}
	}
	respond.JSON(w, http.StatusOK, available)
}

func (a *Auth) setup(w http.ResponseWriter, r *http.Request) {
	var given struct {
		Code     string `json:"code"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !respond.Decode(w, r, &given) {
		return
	}
	err := a.local.create(r.Context(), given.Code, given.Username, given.Password)
	switch {
	case err == nil:
		slog.Info("local user created", "username", given.Username)
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, errBadUser):
		respond.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errWrongCode):
		respond.Error(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errAlreadySetUp):
		respond.Error(w, http.StatusConflict, err.Error())
	default:
		slog.Error("create local user", "error", err)
		respond.Error(w, http.StatusInternalServerError, "could not create the user")
	}
}

func (a *Auth) createSession(w http.ResponseWriter, r *http.Request) {
	if created, ok := a.signIn(w, r); ok {
		respond.JSON(w, http.StatusCreated, created)
	}
}

func (a *Auth) createCookie(w http.ResponseWriter, r *http.Request) {
	if created, ok := a.signIn(w, r); ok {
		a.setCookie(w, sessionCookie, created.Token, sessionLimit)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *Auth) signIn(w http.ResponseWriter, r *http.Request) (session, bool) {
	var given credentials
	if !respond.Decode(w, r, &given) {
		return session{}, false
	}
	actor, method, err := a.identify(r.Context(), given)
	if err != nil {
		slog.Warn("sign-in failed", "remote", r.RemoteAddr, "error", err)
		if errors.Is(err, errNotAllowed) {
			respond.Error(w, http.StatusForbidden, "that account is not allowed to use this app")
		} else {
			respond.Error(w, http.StatusUnauthorized, "those sign-in details were not accepted")
		}
		return session{}, false
	}
	created, err := a.newSession(r.Context(), actor, method)
	if err != nil {
		slog.Error("save session", "error", err)
		respond.Error(w, http.StatusInternalServerError, "could not sign you in")
		return session{}, false
	}
	return created, true
}

func (a *Auth) identify(ctx context.Context, given credentials) (actor, method string, err error) {
	if given.Code != "" {
		actor, ok := a.apps.redeem(given.Code, given.Verifier)
		if !ok || a.provider == nil {
			return "", "", errors.New("app sign-in code is wrong or expired")
		}
		return actor, methodOIDC, nil
	}
	if given.IDToken == "" {
		if !a.cfg.Local {
			return "", "", errors.New("local sign-in is off")
		}
		return given.Username, methodLocal, a.local.check(ctx, given.Username, given.Password)
	}
	if a.provider == nil || a.cfg.OIDC.NativeClientID == "" {
		return "", "", errors.New("native sign-in is not configured")
	}
	if setup, err := a.setupRequired(ctx); err != nil || setup {
		return "", "", errors.Join(err, errSetupFirst)
	}
	actor, err = a.provider.native(ctx, given.IDToken)
	return actor, methodOIDC, err
}

func (a *Auth) newSession(ctx context.Context, actor, method string) (session, error) {
	now := time.Now()
	created := session{Token: rand.Text(), User: actor, Expires: now.Add(sessionIdle).Unix()}
	err := a.store.AddSession(ctx, store.Session{TokenHash: hash(created.Token), Actor: actor, Method: method, Created: now.Unix(), Expires: created.Expires})
	return created, err
}

func (a *Auth) renew(ctx context.Context, current store.Session) {
	limit := time.Unix(current.Created, 0).Add(sessionLimit)
	expires := time.Now().Add(sessionIdle)
	if expires.After(limit) {
		expires = limit
	}
	if expires.Unix()-current.Expires < int64(renewAfter.Seconds()) {
		return
	}
	if err := a.store.ExtendSession(ctx, current.TokenHash, expires.Unix()); err != nil {
		slog.Error("renew session", "error", err)
	}
}

func (a *Auth) endSession(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteSession(r.Context(), hash(presentedToken(r))); err != nil {
		slog.Error("delete session", "error", err)
		respond.Error(w, http.StatusInternalServerError, "could not sign you out")
		return
	}
	a.setCookie(w, sessionCookie, "", -time.Second)
	w.WriteHeader(http.StatusNoContent)
}

func (a *Auth) setCookie(w http.ResponseWriter, name, value string, age time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(age.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode,
	})
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
