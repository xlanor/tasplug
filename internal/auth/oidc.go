package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/respond"
)

const (
	flowCookie = "plugs_signin"
	flowLength = 10 * time.Minute
)

var errNotAllowed = errors.New("account is not on the allowed list")

type provider struct {
	cfg      config.OIDC
	callback string

	mu         sync.Mutex
	discovered *oidc.Provider
}

type claims struct {
	Subject       string   `json:"sub"`
	Nonce         string   `json:"nonce"`
	Email         string   `json:"email"`
	EmailVerified any      `json:"email_verified"`
	Username      string   `json:"preferred_username"`
	Groups        []string `json:"groups"`
}

func newProvider(cfg config.OIDC, callback string) *provider {
	return &provider{cfg: cfg, callback: callback}
}

func (p *provider) discover(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.discovered == nil {
		found, err := oidc.NewProvider(context.WithoutCancel(ctx), p.cfg.Issuer)
		if err != nil {
			return nil, nil, err
		}
		p.discovered = found
	}
	return p.discovered, &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     p.discovered.Endpoint(),
		RedirectURL:  p.callback,
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}, nil
}

func (p *provider) exchange(ctx context.Context, code, verifier, nonce string) (string, error) {
	_, flow, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	token, err := flow.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return "", err
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return "", errors.New("provider returned no ID token")
	}
	who, err := p.verify(ctx, raw, p.cfg.ClientID)
	if err != nil {
		return "", err
	}
	if !equal(who.Nonce, nonce) {
		return "", errors.New("ID token nonce does not match")
	}
	if len(p.cfg.AllowedGroups) > 0 && len(who.Groups) == 0 {
		if who.Groups, err = p.userInfoGroups(ctx, token, who.Subject); err != nil {
			return "", err
		}
	}
	return p.admit(who)
}

func (p *provider) native(ctx context.Context, rawIDToken string) (string, error) {
	who, err := p.verify(ctx, rawIDToken, p.cfg.NativeClientID)
	if err != nil {
		return "", err
	}
	return p.admit(who)
}

func (p *provider) verify(ctx context.Context, raw, clientID string) (claims, error) {
	found, _, err := p.discover(ctx)
	if err != nil {
		return claims{}, err
	}
	token, err := found.Verifier(&oidc.Config{ClientID: clientID}).Verify(ctx, raw)
	if err != nil {
		return claims{}, err
	}
	var who claims
	err = token.Claims(&who)
	return who, err
}

func (p *provider) admit(who claims) (string, error) {
	if !p.allowed(who) {
		return "", fmt.Errorf("%w: subject %s", errNotAllowed, who.Subject)
	}
	return who.label(), nil
}

func (p *provider) userInfoGroups(ctx context.Context, token *oauth2.Token, subject string) ([]string, error) {
	found, _, err := p.discover(ctx)
	if err != nil {
		return nil, err
	}
	info, err := found.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return nil, err
	}
	if info.Subject != subject {
		return nil, errors.New("user info is for a different account")
	}
	var who claims
	err = info.Claims(&who)
	return who.Groups, err
}

func (p *provider) allowed(who claims) bool {
	if p.cfg.AllowAnyone {
		return true
	}
	verified := who.EmailVerified == true || who.EmailVerified == "true"
	if verified && slices.ContainsFunc(p.cfg.AllowedEmails, func(email string) bool { return strings.EqualFold(email, who.Email) }) {
		return true
	}
	return slices.ContainsFunc(p.cfg.AllowedGroups, func(group string) bool { return slices.Contains(who.Groups, group) })
}

func (c claims) label() string {
	for _, name := range []string{c.Username, c.Email} {
		if name != "" {
			return name
		}
	}
	return c.Subject
}

func (a *Auth) begin(w http.ResponseWriter, r *http.Request) {
	a.startFlow(w, r, "")
}

func (a *Auth) beginApp(w http.ResponseWriter, r *http.Request) {
	challenge := r.FormValue("challenge")
	if !validChallenge(challenge) {
		respond.Error(w, http.StatusBadRequest, "send an S256 challenge")
		return
	}
	a.startFlow(w, r, challenge)
}

func (a *Auth) startFlow(w http.ResponseWriter, r *http.Request, appChallenge string) {
	if setup, err := a.setupRequired(r.Context()); err != nil || setup {
		a.backToPage(w, r, "setup_first")
		return
	}
	_, flow, err := a.provider.discover(r.Context())
	if err != nil {
		slog.Error("reach sign-in provider", "error", err)
		a.backToPage(w, r, "unavailable")
		return
	}
	state, nonce, verifier := rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	a.setCookie(w, flowCookie, strings.Join([]string{state, nonce, verifier, appChallenge}, "."), flowLength)
	http.Redirect(w, r, flow.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusSeeOther)
}

func (a *Auth) callback(w http.ResponseWriter, r *http.Request) {
	a.setCookie(w, flowCookie, "", -time.Second)
	cookie, err := r.Cookie(flowCookie)
	if err != nil {
		a.backToPage(w, r, "expired")
		return
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 4 || !equal(r.FormValue("state"), parts[0]) {
		a.backToPage(w, r, "expired")
		return
	}
	if problem := r.FormValue("error"); problem != "" {
		slog.Warn("provider refused sign-in", "error", problem)
		a.backToPage(w, r, "refused")
		return
	}
	if setup, err := a.setupRequired(r.Context()); err != nil || setup {
		a.backToPage(w, r, "setup_first")
		return
	}
	actor, err := a.provider.exchange(r.Context(), r.FormValue("code"), parts[2], parts[1])
	if err != nil {
		slog.Warn("sign-in failed", "error", err)
		if errors.Is(err, errNotAllowed) {
			a.backToPage(w, r, "not_allowed")
			return
		}
		a.backToPage(w, r, "failed")
		return
	}
	if parts[3] != "" {
		http.Redirect(w, r, appCallback+a.apps.issue(actor, parts[3]), http.StatusSeeOther)
		return
	}
	session, err := a.newSession(r.Context(), actor, methodOIDC)
	if err != nil {
		slog.Error("save session", "error", err)
		a.backToPage(w, r, "failed")
		return
	}
	a.setCookie(w, sessionCookie, session.Token, sessionLimit)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *Auth) backToPage(w http.ResponseWriter, r *http.Request, problem string) {
	http.Redirect(w, r, "/?signin="+problem, http.StatusSeeOther)
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
