# Label your apps

Use the labels from [Traefik's Docker documentation](https://doc.traefik.io/traefik/reference/routing-configuration/other-providers/docker/). LabelHop adds no labels of its own, and a remote app doesn't need a `ports:` section.

The example agent reports only containers that have `traefik.enable=true`.

## Web app

```yaml
services:
  app:
    image: nginx
    labels:
      - traefik.enable=true
      - traefik.http.routers.app.rule=Host(`app.example.com`)
```

## App that listens on a particular port

Give the port the app uses inside the container. Without this label, Traefik uses the lowest port that the image exposes.

```yaml
      - traefik.http.services.app.loadbalancer.server.port=3000
```

## HTTPS

Certificates stay on the Traefik host. This assumes that it defines an entrypoint `websecure` and a certificate resolver `letsencrypt`:

```yaml
      - traefik.http.routers.app.rule=Host(`app.example.com`)
      - traefik.http.routers.app.entrypoints=websecure
      - traefik.http.routers.app.tls.certresolver=letsencrypt
```

## Middleware

If you define a middleware with a label on one host, you can use it on every host as `name@docker`. For example, define it on the Traefik host:

```yaml
      - traefik.http.middlewares.secure.headers.stsSeconds=31536000
```

Then use it on a remote host:

```yaml
      - traefik.http.routers.app.middlewares=secure@docker
```

Middlewares from a file work the same way, as `name@file`.

## Health check

Docker health checks work as usual: Traefik leaves an unhealthy container out. Traefik's own check also works through the tunnel:

```yaml
      - traefik.http.services.app.loadbalancer.healthcheck.path=/health
      - traefik.http.services.app.loadbalancer.healthcheck.interval=10s
```

## The same app on several hosts

Run the same Compose project, with the same service name and the same Traefik labels, on each host. Traefik balances between them, and if one host goes down it keeps using the others. With a health check as above, Traefik stops using a lost host sooner.

## Different apps with the same name

Two hosts may each have, say, a project `web` with a service `app` that have nothing to do with each other. LabelHop sees that their Traefik labels differ and keeps them apart by adding the host's name to the default service name of one of them. This only matters if you refer to that service by its automatic name. If you do, name the service yourself with a label.

You still have to keep router names unique. If two apps define a router with the same name and different rules, Traefik rejects it, as it does on a single host.

## TCP

TCP needs an entrypoint on the Traefik host, for example `--entrypoints.postgres.address=:5432` with that port published.

```yaml
      - traefik.tcp.routers.db.rule=HostSNI(`*`)
      - traefik.tcp.routers.db.entrypoints=postgres
      - traefik.tcp.services.db.loadbalancer.server.port=5432
```

## UDP

UDP also needs an entrypoint, for example `--entrypoints.dns.address=:53/udp`.

```yaml
      - traefik.udp.routers.dns.entrypoints=dns
      - traefik.udp.services.dns.loadbalancer.server.port=53
```

## Host networking and shared networks

Containers with `network_mode: host` or `network_mode: service:other` work too. Add the `server.port` label, because Docker lists no exposed port for them.

## Container on several networks

If a container is on several networks, the agent can reach it on any of them. To choose one, use the label `traefik.docker.network=<network name on that host>`.
