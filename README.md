# LabelHop

One Traefik, containers on many Docker hosts, ordinary `traefik.*` labels.

An **agent** on each remote host opens one encrypted connection to a **hub** next to Traefik. Container discovery and application traffic both use that connection, so remote apps publish no ports. Traefik itself is unmodified.

```
 browser ──▶ Traefik ──▶ hub ◀══ TLS 1.3, dialled by the agent ══ agent ──▶ app
                │          │                                        │
                └─ Docker API ─┘ (Unix socket, read-only)           └─ Docker socket
```

The hub offers Traefik a Docker API that lists the containers of every host. Traefik's own Docker provider reads the labels, so routers, middlewares, `name@docker` references, health checks, default rules, constraints, load balancing, TCP and UDP behave as they do for local containers. For a remote container, the hub replaces the address and ports with its own and forwards what arrives there.

## Documentation

Start with [Getting started](docs/Getting-Started.md), or [add LabelHop to the Traefik you already run](docs/Add-to-an-Existing-Traefik.md).

| | |
|---|---|
| [Label your apps](docs/Label-Your-Apps.md) | Examples for web, HTTPS, middlewares, TCP, UDP and load balancing |
| [Manage hosts](docs/Manage-Hosts.md) | Add and remove hosts, replace tokens |
| [Configuration](docs/Configuration.md) | Every setting and command |
| [Troubleshooting](docs/Troubleshooting.md) | Symptoms and fixes |
| [Upgrade and back up](docs/Upgrade-and-Back-Up.md) | Including moving to another machine |
| [How it works](docs/How-It-Works.md) | Discovery, traffic and what happens when something stops |
| [Security](docs/Security.md) | What is protected and what a hijacked host could do |
| [Limitations](docs/Limitations.md) | Differences from a local container |
| [Development](docs/Development.md) | Code layout, tests and conventions |

## At a glance

On the Traefik host:

```sh
docker build -t labelhop .
cd examples/gateway
echo "LAN_IP=192.168.1.10" > .env      # this host's LAN address
docker compose up -d
docker compose exec hub /labelhop token create media-server
```

On each remote host, with the image loaded, `LH_HUB` and `LH_TOKEN` go into `examples/remote/.env`, and `docker compose up -d` starts the agent. Then label your apps as usual.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains the branches, the labels and how a version is published.

## License

[MIT](LICENSE). The multiplexing library [go-yamux](https://github.com/libp2p/go-yamux) that it builds on is under the Mozilla Public License 2.0.
