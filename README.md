# Tasplug

Self-hosted control and energy history for single-socket Tasmota smart plugs, in one container. Tested with LocalBytes
plugs.

| Device | Support |
|---|---|
| Single plug with power monitoring, on Tasmota | Everything |
| Single plug or switch without power monitoring, on Tasmota | On and off, without readings |
| Power strips and switches with several relays | Not supported |
| Bulbs, sensors and blinds | Not supported |
| Plugs on other firmware, such as ESPHome | Not supported |

## What it does

- Turn plugs on and off from a web page or an API
- Live power, voltage and current, plus hourly and daily energy use
- A record of every change and who made it
- A lock for plugs that must stay as they are, such as a fridge
- Sign-in with a local user, any OpenID Connect (OAuth) provider, or both
- A console on each plug for Tasmota commands and live MQTT messages
- Plug password reset, settings backup and firmware upgrade
- An optional relay that forwards everything to another MQTT broker
- SQLite by default, PostgreSQL if you prefer

The MQTT broker is built in, so there is nothing else to run.

## Run it

```sh
cp .env.example .env
```

Fill in `MQTT_PASSWORD`, then:

```sh
docker compose up -d
```

Open <http://localhost:8080> and create the first user. The page asks for a setup code, which is in the log:

```sh
docker compose logs tasplug
```

On Kubernetes, use the [Helm chart](charts/tasplug/README.md).

## Connect a plug

In the plug's Tasmota console, using this server's address:

```text
Backlog MqttHost 192.0.2.10; MqttPort 1883; MqttUser plugs; MqttPassword your-mqtt-password; Topic desk
```

Use an MQTT password of 8 to 32 letters and numbers. Some plugs cannot save a longer one and then fail to connect with
`rc 5`.

The plug restarts to apply this, which can cut the power for a moment, so take care with anything that must stay on.

Give each plug a different `Topic`. The plug restarts and appears on the page by itself. The server then sets its
`TelePeriod` so that it reports at the interval you chose.

New plugs start locked, so nothing can be switched off by accident. Unlock a plug on its page when you want to
control it. The console of a locked plug only accepts commands that read information, such as `Status 1`.

A Tasmota plug talks to one broker at a time, so this replaces any broker it used before. Keep Tasmota's default
`FullTopic`. Plugs with one relay are supported.

Check a reading against a known load and calibrate the plug in Tasmota if it is off.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `MQTT_PASSWORD` | required | Password the plugs use |
| `MQTT_USERNAME` | `plugs` | Username the plugs use |
| `DATABASE_URL` | `sqlite:///data/plugs.db` | `sqlite://` path or `postgres://` address |
| `PUBLIC_URL` | `http://localhost:8080` | Address people open. Use `https://` behind a TLS proxy |
| `TELEMETRY_SECONDS` | `10` | Time between readings, 10 to 300 |
| `RETENTION_DAYS` | `90` | How long to keep raw readings. Hourly totals are kept |
| `TZ` | `UTC` | Time zone that decides when a day starts |
| `HTTP_ADDR`, `MQTT_ADDR` | `:8080`, `:1883` | Listen addresses |

Changing `DATABASE_URL` starts with an empty database; existing history is not moved. Keep a SQLite file on a local
disk, not a network share. Run one copy of the server at a time with either database.

## Relay to another MQTT broker

A Tasmota plug can only use one broker. If something else needs the plugs too, such as Home Assistant or Node-RED, this
server can pass everything on to a second broker under the same topics.

| Variable | Meaning |
|---|---|
| `RELAY_URL` | `mqtt://broker.example.com:1883`, or `mqtts://` for TLS |
| `RELAY_USERNAME`, `RELAY_PASSWORD` | Sign-in for that broker, if it needs one |
| `RELAY_COMMANDS` | `true` lets the other broker switch plugs. Off by default |

With commands on, `cmnd/<topic>/POWER` accepts `ON`, `OFF` and `TOGGLE`. Locked plugs stay locked, and the switch
history shows `relay`. Other Tasmota commands are not passed on. Anyone who can publish to that broker can switch your
plugs, so protect it.

Readings are not saved up while the other broker is unreachable. They are still recorded here.

## Sign-in

Every new install starts by creating a local user, whichever mode you set. After that, `AUTH_MODE` decides how people
sign in:

| `AUTH_MODE` | Local user | OpenID Connect |
|---|---|---|
| `local` (default) | Yes | No |
| `both` | Yes | Yes |
| `oidc` | Only for the first setup | Yes |
| `disabled` | No sign-in: anyone who can reach the page has full control | |

`both` keeps the local user as a way in if your provider is down. Changing the mode ends sessions that used a method you
turned off.

| Variable | Meaning |
|---|---|
| `OIDC_ISSUER` | Issuer address of your OpenID Connect provider |
| `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | The client you registered for the web page |
| `OIDC_NATIVE_CLIENT_ID` | A public client for native apps, if you have one |
| `OIDC_PROVIDER_NAME` | Name on the sign-in button |
| `OIDC_ALLOWED_EMAILS` | Comma-separated emails. The provider must mark them as verified |
| `OIDC_ALLOWED_GROUPS` | Comma-separated values from the `groups` claim |
| `OIDC_ALLOW_ANYONE` | `true` admits every account at the provider |

Register `PUBLIC_URL` followed by `/auth/callback` as the redirect address. A session ends after 30 days without use, and after 90
days at most. Removing someone from the allowed list only stops them signing in again, so sign everyone out as well:

```sh
docker compose exec tasplug /tasplug end-sessions
```

If you forget the local password, this removes the local user and signs everyone out, so you can set up again:

```sh
docker compose exec tasplug /tasplug reset-user
```

## Security

MQTT and the web page are not encrypted by themselves. Keep port 1883 on a network you trust, and put the page behind
an HTTPS proxy or a VPN if you use it away from home. Plugs share one MQTT login, which can report readings but cannot
send commands to other plugs.

## API

Everything the page does is available under `/api/v1`, described in
[openapi.yaml](internal/api/openapi.yaml) and served at `/api/v1/openapi.yaml`. Native apps sign in with
`POST /api/v1/sessions` and send the token as `Authorization: Bearer`.

## Develop

Needs Go, Node.js and Docker.

```sh
npm --prefix web ci
npm --prefix web run demo
```

That shows the page with made-up data. To run the tests on SQLite and PostgreSQL:

```sh
scripts/test.sh -race
```

To add a pretend plug to a running server:

```sh
MQTT_PASSWORD=your-mqtt-password go run ./cmd/fakeplug -topic desk -watts 80
```

To support another database, implement the `Store` interface in [store.go](internal/store/store.go) and add it to the
shared tests.

## Release

Push a version tag. GitHub Actions runs the tests, then publishes the image, the Helm chart and a GitHub release:

```sh
git tag v0.5.0
git push origin v0.5.0
```

## Licence

[Apache 2.0](LICENSE)

Tasplug is an independent project. It is not affiliated with or endorsed by LocalBytes or the Tasmota project, whose names
are used only to say what it works with.
