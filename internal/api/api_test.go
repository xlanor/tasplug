package api

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/xlanor/tasplug/internal/auth"
	"github.com/xlanor/tasplug/internal/config"
	"github.com/xlanor/tasplug/internal/fakeplug"
	"github.com/xlanor/tasplug/internal/plugs"
	"github.com/xlanor/tasplug/internal/store"
)

const mqttPassword = "plug*secret"

type app struct {
	t      *testing.T
	url    string
	broker string
	store  store.Store
	auth   *auth.Auth
	token  string
}

func start(t *testing.T, signIn config.Auth) *app {
	t.Parallel()
	t.Helper()
	st, err := store.Open(t.Context(), "sqlite://"+t.TempDir()+"/plugs.db")
	must(t, err)
	registry, err := plugs.NewRegistry(t.Context(), st, 10*time.Second)
	must(t, err)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	addr := free.Addr().String()
	must(t, free.Close())
	broker, err := plugs.StartBroker(plugs.BrokerConfig{Addr: addr, Username: "plugs", Password: mqttPassword}, registry)
	must(t, err)

	server := httptest.NewUnstartedServer(nil)
	public, err := url.Parse("http://" + server.Listener.Addr().String())
	must(t, err)
	gate := auth.New(signIn, st, public)
	server.Config.Handler = Handler(registry, st, gate, http.NotFoundHandler())
	server.Start()
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
		broker.Close()
		st.Close()
	})
	return &app{t: t, url: server.URL, broker: addr, store: st, auth: gate}
}

func open(t *testing.T) *app { return start(t, config.Auth{Disabled: true}) }

func (a *app) plug(topic string) *fakeplug.Plug {
	a.t.Helper()
	p, err := fakeplug.Connect(fakeplug.Config{Broker: a.broker, Username: "plugs", Password: mqttPassword, Topic: topic})
	must(a.t, err)
	a.t.Cleanup(p.Close)
	a.eventually(func() bool { found, ok := a.find(topic); return ok && found.Online && found.On != nil })
	if found, _ := a.find(topic); !found.Locked {
		a.t.Fatal("a new plug should start locked")
	}
	status(a.t, a.call("PUT", "/api/v1/plugs/"+topic+"/power", `{"on":false}`, nil), 409)
	status(a.t, a.call("PATCH", "/api/v1/plugs/"+topic, `{"locked":false}`, nil), 200)
	return p
}

func (a *app) call(method, path, body string, into any) int {
	a.t.Helper()
	request, err := http.NewRequest(method, a.url+path, strings.NewReader(body))
	must(a.t, err)
	if a.token != "" {
		request.Header.Set("Authorization", "Bearer "+a.token)
	}
	response, err := http.DefaultClient.Do(request)
	must(a.t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	must(a.t, err)
	if into != nil {
		if err := json.Unmarshal(data, into); err != nil {
			a.t.Fatalf("%s %s: %d %s", method, path, response.StatusCode, data)
		}
	}
	return response.StatusCode
}

func (a *app) find(topic string) (plugs.Plug, bool) {
	var all []plugs.Plug
	a.call("GET", "/api/v1/plugs", "", &all)
	for _, p := range all {
		if p.Topic == topic {
			return p, true
		}
	}
	return plugs.Plug{}, false
}

func (a *app) eventually(done func() bool) {
	a.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	a.t.Fatal("condition was not met in time")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func status(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("status %d, want %d", got, want)
	}
}

func TestPlugAppearsAndIsConfigured(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	a.eventually(func() bool { return p.Period() == "10" })
}

func TestPlugDetails(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	p.ReportState(90 * time.Second)
	want := plugs.Device{Firmware: "14.2.0(tasmota)", IP: "192.0.2.20", Signal: -63, Uptime: 90}
	a.eventually(func() bool { found, _ := a.find("lamp"); return found.Device == want })
}

func TestConsole(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	a.eventually(func() bool { return p.Period() == "10" })
	send := func(command string) int {
		body, err := json.Marshal(map[string]string{"command": command})
		must(t, err)
		return a.call("POST", "/api/v1/plugs/lamp/commands", string(body), nil)
	}
	status(t, send(" TelePeriod  30 "), 204)
	a.eventually(func() bool { return p.Period() == "30" })
	status(t, send("WebPassword hidden-value"), 204)

	stream, err := http.Get(a.url + "/api/v1/plugs/lamp/messages")
	must(t, err)
	defer stream.Body.Close()
	var seen strings.Builder
	lines := bufio.NewScanner(stream.Body)
	for lines.Scan() {
		seen.WriteString(lines.Text())
		if strings.Contains(lines.Text(), "cmnd/lamp/WebPassword") {
			break
		}
	}
	if !strings.Contains(seen.String(), `{\"TelePeriod\":\"30\"}`) || strings.Contains(seen.String(), "hidden-value") {
		t.Fatalf("unexpected messages %s", seen.String())
	}

	for _, bad := range []string{"", "  ", "a/b 1", "# 1", "Power\nON", strings.Repeat("x", 501)} {
		status(t, send(bad), 400)
	}
	status(t, send("POWER OFF"), 204)
	a.eventually(func() bool { found, _ := a.find("lamp"); return !*found.On })
	var changes []store.Switch
	a.call("GET", "/api/v1/plugs/lamp/switches", "", &changes)
	if changes[0].Actor != "web" {
		t.Fatalf("unexpected history %+v", changes)
	}
	status(t, a.call("PATCH", "/api/v1/plugs/lamp", `{"locked":true}`, nil), 200)
	status(t, send("POWER ON"), 409)
	for _, reads := range []string{"Status", "status 1", "Status 13", "PowerOnState", "POWER", "Rule1", "SetOption73", "Timer16"} {
		status(t, send(reads), 204)
	}
	for _, changes := range []string{
		"PowerOnState 0", "POWER 0", "Power TOGGLE", "Power2", "Status 14", "Status 1;Power OFF", "SetOption73 1", "Rule1 1",
		"Restart", "Restart 1", "Reset", "Backlog", "Backlog Power OFF", "Upgrade", "WebPassword", "Timer17", "PowerSet",
	} {
		status(t, send(changes), 409)
	}
	time.Sleep(200 * time.Millisecond)
	if found, _ := a.find("lamp"); *found.On {
		t.Fatal("a locked plug was switched from the console")
	}
	status(t, a.call("POST", "/api/v1/plugs/lamp/upgrade", "", nil), 409)
	status(t, a.call("PUT", "/api/v1/plugs/lamp/web-password", `{"password":"short"}`, nil), 400)
	status(t, a.call("PUT", "/api/v1/plugs/lamp/web-password", `{"password":"longenough1"}`, nil), 204)
	a.eventually(func() bool { return p.WebPassword() == "longenough1" })
	status(t, a.call("PATCH", "/api/v1/plugs/lamp", `{"locked":false}`, nil), 200)
	status(t, a.call("POST", "/api/v1/plugs/lamp/upgrade", "", nil), 204)
	a.eventually(func() bool { found, _ := a.find("lamp"); return found.Device.Upgrade == "Successful. Restarting" })
	status(t, a.call("GET", "/api/v1/plugs/ghost/messages", "", nil), 404)
}

func TestSwitching(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	var after plugs.Plug
	status(t, a.call("PUT", "/api/v1/plugs/lamp/power", `{"on":false}`, &after), 200)
	if after.On == nil || *after.On {
		t.Fatal("plug should be off")
	}
	p.PressButton()
	a.eventually(func() bool { found, _ := a.find("lamp"); return *found.On })

	var changes []store.Switch
	a.call("GET", "/api/v1/plugs/lamp/switches", "", &changes)
	if len(changes) != 2 || changes[0].Actor != "" || !changes[0].On || changes[1].Actor != "web" || changes[1].On {
		t.Fatalf("unexpected history %+v", changes)
	}
}

func TestSwitchingIsRefused(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	status(t, a.call("PUT", "/api/v1/plugs/ghost/power", `{"on":true}`, nil), 404)
	status(t, a.call("PUT", "/api/v1/plugs/lamp/power", `{}`, nil), 400)
	status(t, a.call("PATCH", "/api/v1/plugs/lamp", `{"locked":true,"name":" Fridge "}`, nil), 200)
	status(t, a.call("PUT", "/api/v1/plugs/lamp/power", `{"on":false}`, nil), 409)
	if found, _ := a.find("lamp"); found.Name != "Fridge" || !*found.On {
		t.Fatalf("unexpected plug %+v", found)
	}
	status(t, a.call("PATCH", "/api/v1/plugs/lamp", `{"locked":false}`, nil), 200)
	p.IgnoreCommands()
	status(t, a.call("PUT", "/api/v1/plugs/lamp/power", `{"on":false}`, nil), 504)
}

func TestTelemetryReachesHistoryAndEvents(t *testing.T) {
	a := open(t)
	p := a.plug("lamp")
	must(t, p.Report(100, 5))
	a.eventually(func() bool { found, _ := a.find("lamp"); return found.Reading != nil })
	time.Sleep(1100 * time.Millisecond)
	must(t, p.Report(60, 5.25))

	a.eventually(func() bool {
		found, _ := a.find("lamp")
		return found.Meter != nil && *found.Meter == plugs.Meter{Apparent: 61, Reactive: 12, Today: 0.2, Yesterday: 0.4}
	})
	stream, err := http.Get(a.url + "/api/v1/events")
	must(t, err)
	defer stream.Body.Close()
	lines := bufio.NewScanner(stream.Body)
	for lines.Scan() && !strings.Contains(lines.Text(), `"power":60`) {
	}
	must(t, lines.Err())

	for _, name := range []string{"1h", "24h", "7d", "30d", "90d"} {
		var h history
		status(t, a.call("GET", "/api/v1/plugs/lamp/history?range="+name, "", &h), 200)
		if h.TotalKWh != 0.25 || h.PeakPower != 100 || len(h.Power) == 0 || h.Energy[len(h.Energy)-1].KWh != 0.25 {
			t.Fatalf("%s: unexpected history %+v", name, h)
		}
	}
	status(t, a.call("GET", "/api/v1/plugs/lamp/history?range=1y", "", nil), 400)
}

func TestPlugsCannotUseWrongPasswordOrCommandOthers(t *testing.T) {
	a := open(t)
	for _, wrong := range []string{"", "plug", "plugXsecret", "plug*other"} {
		if _, err := fakeplug.Connect(fakeplug.Config{Broker: a.broker, Username: "plugs", Password: wrong, Topic: "bad"}); err == nil {
			t.Fatalf("password %q was accepted", wrong)
		}
	}
	a.plug("lamp")
	intruder, err := fakeplug.Connect(fakeplug.Config{Broker: a.broker, Username: "plugs", Password: mqttPassword, Topic: "intruder"})
	must(t, err)
	defer intruder.Close()
	intruder.Publish("cmnd/lamp/POWER", "OFF")
	time.Sleep(200 * time.Millisecond)
	if found, _ := a.find("lamp"); !*found.On {
		t.Fatal("one plug switched another")
	}
}

func (a *app) setUp() {
	a.t.Helper()
	code, err := a.auth.SetupCode(a.t.Context())
	must(a.t, err)
	status(a.t, a.call("POST", "/api/v1/setup", `{"code":"`+code+`","username":"admin","password":"correct horse"}`, nil), 204)
}

func (a *app) methods() (m struct {
	SetupRequired bool `json:"setup_required"`
	Local         bool
	OIDC          any
}) {
	a.t.Helper()
	status(a.t, a.call("GET", "/api/v1/auth", "", &m), 200)
	return m
}

const localUser = `{"username":"admin","password":"correct horse"}`

func TestLocalSetupAndSignIn(t *testing.T) {
	a := start(t, config.Auth{Local: true})
	if m := a.methods(); !m.SetupRequired || m.Local {
		t.Fatalf("unexpected methods %+v", m)
	}
	status(t, a.call("POST", "/api/v1/sessions", localUser, nil), 401)
	status(t, a.call("POST", "/api/v1/setup", `{"code":"guess","username":"admin","password":"correct horse"}`, nil), 403)
	status(t, a.call("POST", "/api/v1/setup", `{"code":"","username":"admin","password":"correct horse"}`, nil), 403)
	code, err := a.auth.SetupCode(t.Context())
	must(t, err)
	status(t, a.call("POST", "/api/v1/setup", `{"code":"`+code+`","username":"admin","password":"short"}`, nil), 400)
	a.setUp()
	status(t, a.call("POST", "/api/v1/setup", `{"code":"`+code+`","username":"second","password":"correct horse"}`, nil), 409)
	if m := a.methods(); m.SetupRequired || !m.Local || m.OIDC != nil {
		t.Fatalf("unexpected methods %+v", m)
	}

	for _, path := range []string{"/plugs", "/me", "/events", "/plugs/lamp/history?range=24h"} {
		status(t, a.call("GET", "/api/v1"+path, "", nil), 401)
	}
	status(t, a.call("POST", "/api/v1/sessions", `{"username":"admin","password":"wrong"}`, nil), 401)
	status(t, a.call("POST", "/api/v1/sessions", `{"username":"other","password":"correct horse"}`, nil), 401)
	status(t, a.call("POST", "/api/v1/sessions", `{"id_token":"x"}`, nil), 401)
	var created struct{ Token, User string }
	status(t, a.call("POST", "/api/v1/sessions", localUser, &created), 201)
	a.token = created.Token
	status(t, a.call("GET", "/api/v1/me", "", nil), 200)
	status(t, a.call("DELETE", "/api/v1/session", "", nil), 204)
	status(t, a.call("GET", "/api/v1/me", "", nil), 401)
	if created.User != "admin" {
		t.Fatalf("signed in as %q", created.User)
	}
}

func TestOIDCOpensAfterLocalSetup(t *testing.T) {
	for name, local := range map[string]bool{"both": true, "oidc": false} {
		t.Run(name, func(t *testing.T) { opensAfterSetup(t, local) })
	}
}

func opensAfterSetup(t *testing.T, local bool) {
	p := newProvider(t)
	p.claims = map[string]any{"groups": []string{"home"}, "preferred_username": "alex"}
	mode := p.auth()
	mode.Local = local
	a := start(t, mode)
	native := func() int {
		return a.call("POST", "/api/v1/sessions", `{"id_token":"`+p.token(t, "plugs-app", "")+`"}`, nil)
	}
	browser := func() string {
		jar, err := cookiejar.New(nil)
		must(t, err)
		landed, err := (&http.Client{Jar: jar}).Get(a.url + "/auth/oidc")
		must(t, err)
		landed.Body.Close()
		return landed.Request.URL.RequestURI()
	}
	if m := a.methods(); !m.SetupRequired || m.OIDC != nil {
		t.Fatalf("unexpected methods %+v", m)
	}
	status(t, native(), 401)
	if got := browser(); got != "/?signin=setup_first" {
		t.Fatalf("landed on %s", got)
	}
	a.setUp()
	if m := a.methods(); m.SetupRequired || m.Local != local || m.OIDC == nil {
		t.Fatalf("unexpected methods %+v", m)
	}
	status(t, native(), 201)
	want := 401
	if local {
		want = 201
	}
	status(t, a.call("POST", "/api/v1/sessions", localUser, nil), want)
	if got := browser(); got != "/" {
		t.Fatalf("landed on %s", got)
	}
}

func TestSessionsEndWhenTheirMethodIsTurnedOff(t *testing.T) {
	p := newProvider(t)
	a := start(t, p.auth())
	a.setUp()
	must(t, a.store.AddSession(t.Context(), store.Session{
		TokenHash: "2bb80d537b1da3e38bd30361aa855686bde0eacd7162fef6a25fe97bf527a25b",
		Actor:     "admin", Method: "local", Expires: time.Now().Add(time.Hour).Unix(),
	}))
	a.token = "secret"
	status(t, a.call("GET", "/api/v1/me", "", nil), 401)
	status(t, a.call("POST", "/api/v1/sessions", localUser, nil), 401)
}

func TestOtherSitesCannotSwitchPlugs(t *testing.T) {
	a := open(t)
	request, err := http.NewRequest("PUT", a.url+"/api/v1/plugs/lamp/power", bytes.NewBufferString(`{"on":false}`))
	must(t, err)
	request.Header.Set("Origin", "https://evil.example")
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	response, err := http.DefaultClient.Do(request)
	must(t, err)
	response.Body.Close()
	status(t, response.StatusCode, 403)
}

type identityProvider struct {
	*httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
	query  url.Values
}

func newProvider(t *testing.T) *identityProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	p := &identityProvider{key: key, claims: map[string]any{}}
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		write(w, map[string]any{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		write(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		p.query = r.URL.Query()
		back := p.query.Get("redirect_uri") + "?code=abc&state=" + url.QueryEscape(p.query.Get("state"))
		http.Redirect(w, r, back, http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code_verifier") == "" || p.query.Get("code_challenge_method") != "S256" {
			http.Error(w, "PKCE missing", http.StatusBadRequest)
			return
		}
		write(w, map[string]any{
			"access_token": "at", "token_type": "Bearer", "id_token": p.token(t, "plugs-web", p.query.Get("nonce")),
		})
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

func (p *identityProvider) token(t *testing.T, audience, nonce string) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: p.key, KeyID: "k"}}, nil)
	must(t, err)
	all := map[string]any{"iss": p.URL, "aud": audience, "sub": "1", "nonce": nonce, "exp": time.Now().Add(time.Minute).Unix()}
	for k, v := range p.claims {
		all[k] = v
	}
	raw, err := jwt.Signed(signer).Claims(all).Serialize()
	must(t, err)
	return raw
}

func (p *identityProvider) auth() config.Auth {
	return config.Auth{OIDC: &config.OIDC{
		Issuer: p.URL, ClientID: "plugs-web", ClientSecret: "s", NativeClientID: "plugs-app", ProviderName: "Test",
		AllowedEmails: []string{"me@example.com"}, AllowedGroups: []string{"home"},
	}}
}

func TestBrowserOIDC(t *testing.T) {
	for name, test := range map[string]struct {
		claims map[string]any
		lands  string
	}{
		"allowed email":    {map[string]any{"email": "Me@example.com", "email_verified": true, "groups": []string{"x"}}, "/"},
		"allowed group":    {map[string]any{"groups": []string{"home"}, "preferred_username": "alex"}, "/"},
		"unverified email": {map[string]any{"email": "me@example.com", "email_verified": false, "groups": []string{"x"}}, "/?signin=not_allowed"},
		"stranger":         {map[string]any{"email": "you@example.com", "email_verified": true, "groups": []string{"x"}}, "/?signin=not_allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t)
			p.claims = test.claims
			a := start(t, p.auth())
			a.setUp()
			jar, err := cookiejar.New(nil)
			must(t, err)
			browser := &http.Client{Jar: jar}
			landed, err := browser.Get(a.url + "/auth/oidc")
			must(t, err)
			landed.Body.Close()
			if got := landed.Request.URL.RequestURI(); got != test.lands {
				t.Fatalf("landed on %s, want %s", got, test.lands)
			}
			me, err := browser.Get(a.url + "/api/v1/me")
			must(t, err)
			me.Body.Close()
			want := 401
			if test.lands == "/" {
				want = 200
			}
			status(t, me.StatusCode, want)
		})
	}
}

func TestCallbackWithoutStartedSignInIsRejected(t *testing.T) {
	a := start(t, newProvider(t).auth())
	a.setUp()
	response, err := http.Get(a.url + "/auth/callback?code=abc&state=guess")
	must(t, err)
	response.Body.Close()
	if got := response.Request.URL.RequestURI(); got != "/?signin=expired" {
		t.Fatalf("landed on %s", got)
	}
}

func TestNativeAppOIDC(t *testing.T) {
	p := newProvider(t)
	p.claims = map[string]any{"groups": []string{"home"}, "preferred_username": "alex"}
	a := start(t, p.auth())
	a.setUp()
	signIn := func(audience string, into any) int {
		return a.call("POST", "/api/v1/sessions", `{"id_token":"`+p.token(t, audience, "")+`"}`, into)
	}
	status(t, signIn("another-app", nil), 401)
	var created struct{ Token, User string }
	status(t, signIn("plugs-app", &created), 201)
	a.token = created.Token
	status(t, a.call("GET", "/api/v1/me", "", nil), 200)
	if created.User != "alex" {
		t.Fatalf("signed in as %q", created.User)
	}
	p.claims = map[string]any{"groups": []string{"other"}}
	status(t, signIn("plugs-app", nil), 403)
}

func TestAppSignIn(t *testing.T) {
	p := newProvider(t)
	p.claims = map[string]any{"groups": []string{"home"}, "preferred_username": "alex"}
	a := start(t, p.auth())
	a.setUp()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	obtainCode := func() string {
		jar, err := cookiejar.New(nil)
		must(t, err)
		var last *url.URL
		browser := &http.Client{Jar: jar, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			last = r.URL
			if r.URL.Scheme == "tasplug" {
				return http.ErrUseLastResponse
			}
			return nil
		}}
		response, err := browser.Get(a.url + "/auth/app?challenge=" + challenge)
		must(t, err)
		response.Body.Close()
		if last.Scheme != "tasplug" || last.Host != "signin" {
			t.Fatalf("landed on %s", last)
		}
		return last.Query().Get("code")
	}
	redeem := func(code, verifier string, into any) int {
		return a.call("POST", "/api/v1/sessions", `{"code":"`+code+`","verifier":"`+verifier+`"}`, into)
	}
	code := obtainCode()
	status(t, redeem(code, "wrong", nil), 401)
	status(t, redeem(code, verifier, nil), 401)
	code = obtainCode()
	var created struct{ Token, User string }
	status(t, redeem(code, verifier, &created), 201)
	status(t, redeem(code, verifier, nil), 401)
	a.token = created.Token
	status(t, a.call("GET", "/api/v1/me", "", nil), 200)
	if created.User != "alex" {
		t.Fatalf("signed in as %q", created.User)
	}
	status(t, a.call("GET", "/auth/app?challenge=short", "", nil), 400)
}

func TestSessionsRenewUpToTheirLimit(t *testing.T) {
	a := start(t, config.Auth{Local: true})
	a.setUp()
	const secretHash = "2bb80d537b1da3e38bd30361aa855686bde0eacd7162fef6a25fe97bf527a25b"
	a.token = "secret"
	now := time.Now()
	day := 24 * time.Hour
	for age, left := range map[time.Duration]time.Duration{5 * day: 30 * day, 80 * day: 10 * day} {
		must(t, a.store.EndSessions(t.Context()))
		must(t, a.store.AddSession(t.Context(), store.Session{
			TokenHash: secretHash, Actor: "admin", Method: "local", Created: now.Add(-age).Unix(), Expires: now.Add(2 * day).Unix(),
		}))
		status(t, a.call("GET", "/api/v1/me", "", nil), 200)
		renewed, err := a.store.Session(t.Context(), secretHash)
		must(t, err)
		if off := renewed.Expires - now.Add(left).Unix(); off < -5 || off > 5 {
			t.Fatalf("a session %s old expires %ds away from the expected time", age, off)
		}
	}
}

func TestDaysStartAtLocalMidnight(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	must(t, err)
	starts, period := spans["7d"].starts(time.Date(2026, 10, 27, 15, 0, 0, 0, london))
	if period != "day" || len(starts) != 7 {
		t.Fatalf("got %d %s", len(starts), period)
	}
	for _, s := range starts {
		if s.Hour() != 0 {
			t.Fatalf("%s is not midnight", s)
		}
	}
}
