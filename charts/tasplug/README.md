# Tasplug Helm chart

Built on the [bjw-s common library](https://github.com/bjw-s-labs/helm-charts), so every option of that library works
here too.

Create a secret with the settings that must stay private. Keys are the environment variables in the main README:

```sh
kubectl create secret generic tasplug --from-literal=MQTT_PASSWORD=your-mqtt-password
```

Then set the address, and install:

```yaml
controllers:
  tasplug:
    containers:
      app:
        env:
          PUBLIC_URL: https://tasplug.example.com

route:
  web:
    parentRefs:
      - name: my-gateway
        namespace: gateway-system
    hostnames: [tasplug.example.com]
    rules:
      - backendRefs:
          - identifier: web
            port: 8080
```

```sh
helm install tasplug oci://ghcr.io/xlanor/charts/tasplug --version 0.5.0 --values my-values.yaml
```

Use `ingress` instead of `route` if you don't run a Gateway API controller.

## Only the API from outside

The page and the API share one port, so you can keep the page internal and expose just what a native app needs. Add a
second route on your external gateway:

```yaml
route:
  api:
    parentRefs:
      - name: my-external-gateway
        namespace: gateway-system
    hostnames: [tasplug-api.example.com]
    rules:
      - matches:
          - path: {type: PathPrefix, value: /api/v1/auth}
          - path: {type: PathPrefix, value: /api/v1/sessions}
          - path: {type: PathPrefix, value: /api/v1/session}
          - path: {type: PathPrefix, value: /api/v1/me}
          - path: {type: PathPrefix, value: /api/v1/plugs}
          - path: {type: PathPrefix, value: /api/v1/events}
          - path: {type: PathPrefix, value: /auth/app}
          - path: {type: PathPrefix, value: /auth/callback}
        backendRefs:
          - identifier: web
            port: 8080
```

First-run setup is left out on purpose, so it can only be done from the internal page. With `AUTH_MODE=both`, the local
username and password also work through this route; use `oidc` to allow only your provider.

Apps sign in through `/auth/app`, which uses the same provider and client as the page. `PUBLIC_URL` must be the address
the app uses, because the provider sends people back there.

## PostgreSQL

Add `DATABASE_URL` to the secret and turn off the volume:

```yaml
persistence:
  data:
    enabled: false
```

## Things to know

- Run one replica. The MQTT broker and live plug state are in the process.
- The `mqtt` service is a LoadBalancer so plugs outside the cluster can reach it. MQTT is not encrypted, so keep it on a
  network you trust.
- With SQLite, use a storage class backed by a disk rather than a network share such as NFS.
- The volume is kept when you uninstall the chart.
