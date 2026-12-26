# Plugs Helm chart

Built on the [bjw-s common library](https://github.com/bjw-s-labs/helm-charts), so every option of that library works
here too.

Create a secret with the settings that must stay private. Keys are the environment variables in the main README:

```sh
kubectl create secret generic plugs --from-literal=MQTT_PASSWORD=your-mqtt-password
```

Then set the image and address, and install:

```yaml
controllers:
  plugs:
    containers:
      app:
        image:
          repository: registry.example.com/plugs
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
helm dependency build charts/plugs
helm install plugs charts/plugs --values my-values.yaml
```

Use `ingress` instead of `route` if you don't run a Gateway API controller.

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
