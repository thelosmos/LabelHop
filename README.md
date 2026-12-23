# LabelHop

LabelHop lets one Traefik route to containers on many Docker hosts, using ordinary `traefik.*` labels.

Each remote host runs an agent, which opens one encrypted connection to a hub next to Traefik. Container discovery and application traffic both use that connection, so remote apps don't have to publish any ports. You don't need to modify Traefik.

```
 browser ──▶ Traefik ──▶ hub ◀══ TLS 1.3, dialled by the agent ══ agent ──▶ app
                │          │                                        │
                └─ Docker API ─┘ (Unix socket, read-only)           └─ Docker socket
```

The hub gives Traefik a Docker API that lists the containers on every host. Traefik's own Docker provider reads the labels from it, so routers, middlewares, `name@docker` references, health checks, default rules, constraints, load balancing, TCP and UDP behave as they do for local containers. For a remote container, the hub replaces the address and ports with its own and forwards what arrives there.

> LabelHop is an independent project. It is not affiliated with or endorsed by Traefik Labs.
>
> It has not had an independent security review. Read [Security](docs/Security.md) before you use it.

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
mkdir labelhop && cd labelhop
curl -fLO https://raw.githubusercontent.com/thelosmos/LabelHop/main/examples/gateway/compose.yml
echo "LAN_IP=192.168.1.10" > .env      # this host's LAN address
docker compose up -d
docker compose exec hub /labelhop token create media-server
```

On each remote host, with the token in place of `lh1.…`:

```sh
mkdir labelhop-agent && cd labelhop-agent
curl -fLO https://raw.githubusercontent.com/thelosmos/LabelHop/main/examples/remote/compose.yml
echo "LH_HUB=192.168.1.10:7443" > .env
echo "LH_TOKEN=lh1.…" >> .env
chmod 600 .env
docker compose up -d
```

Then label your apps as usual.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains the branches, the labels and how a version is published.

## License

LabelHop is under the [MIT license](LICENSE). It uses the multiplexing library [go-yamux](https://github.com/libp2p/go-yamux), which is under the Mozilla Public License 2.0.
