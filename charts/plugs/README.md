# Plugs Helm chart

Built on the [bjw-s common library](https://github.com/bjw-s-labs/helm-charts), so every option of that library works
here too.

Create a secret with the settings that must stay private. Keys are the environment variables in the main README:

```sh
kubectl create secret generic plugs --from-literal=MQTT_PASSWORD=your-mqtt-password
```

Then set the address, and install:

```yaml
controllers:
  plugs:
    containers:
      app:
        env:
          PUBLIC_URL: https://plugs.example.com

route:
  web:
    parentRefs:
      - name: my-gateway
        namespace: gateway-system
    hostnames: [plugs.example.com]
    rules:
      - backendRefs:
          - identifier: web
            port: 8080
```

```sh
helm install plugs oci://ghcr.io/xlanor/charts/plugs --version 0.3.0 --values my-values.yaml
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
    hostnames: [plugs-api.example.com]
    rules:
      - matches:
          - path: {type: PathPrefix, value: /api/v1/auth}
          - path: {type: PathPrefix, value: /api/v1/sessions}
          - path: {type: PathPrefix, value: /api/v1/session}
          - path: {type: PathPrefix, value: /api/v1/me}
          - path: {type: PathPrefix, value: /api/v1/plugs}
          - path: {type: PathPrefix, value: /api/v1/events}
        backendRefs:
          - identifier: web
            port: 8080
```

First-run setup is left out on purpose, so it can only be done from the internal page. With `AUTH_MODE=both`, the local
username and password also work through this route; use `oidc` to allow only your provider.

A native app signs in with your provider using its own public client, set in `OIDC_NATIVE_CLIENT_ID`. It uses the
authorization code flow with PKCE, then sends the ID token to `/api/v1/sessions`.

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
