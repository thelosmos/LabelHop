# Label your apps

Use the labels from [Traefik's Docker documentation](https://doc.traefik.io/traefik/reference/routing-configuration/other-providers/docker/). There are no LabelHop labels, and a remote app needs no `ports:` section.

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

Name the port **inside the container**. Without this label, Traefik uses the lowest port that the image exposes.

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

A middleware defined by a label on any host can be used on every host, as `name@docker`. Defined on the Traefik host:

```yaml
      - traefik.http.middlewares.secure.headers.stsSeconds=31536000
```

Used on a remote host:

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

Run the same Compose project, with the same service name and the same Traefik labels, on each host. Traefik balances between them, and carries on with the others when one host is gone. Add a health check as above, so that Traefik stops using a lost host sooner.

## Different apps with the same name

Two hosts may each have, say, a project `web` with a service `app` that have nothing to do with each other. LabelHop sees that their Traefik labels differ and keeps them apart, by adding the host's name to one's default service name. Nothing changes for you, unless you refer to that service by its automatic name. Then name the service yourself with a label.

**Router names are yours to keep unique.** If two apps define a router with the same name and different rules, Traefik rejects it, as it does on a single host.

## TCP

Needs an entrypoint on the Traefik host, for example `--entrypoints.postgres.address=:5432` with that port published.

```yaml
      - traefik.tcp.routers.db.rule=HostSNI(`*`)
      - traefik.tcp.routers.db.entrypoints=postgres
      - traefik.tcp.services.db.loadbalancer.server.port=5432
```

## UDP

Also needs an entrypoint, for example `--entrypoints.dns.address=:53/udp`.

```yaml
      - traefik.udp.routers.dns.entrypoints=dns
      - traefik.udp.services.dns.loadbalancer.server.port=53
```

## Host networking and shared networks

Containers with `network_mode: host` or `network_mode: service:other` work too. Add the `server.port` label, because Docker lists no exposed port for them.

## Container on several networks

The agent reaches it on any of them. To choose one, use `traefik.docker.network=<network name on that host>`.
