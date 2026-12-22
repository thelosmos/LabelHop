# LabelHop

One Traefik, containers on many Docker hosts, ordinary `traefik.*` labels.

An **agent** on each remote host opens one encrypted connection to a **hub** next to Traefik. Container discovery and application traffic both use that connection, so remote apps publish no ports. Traefik itself is unmodified.

```
 browser ──▶ Traefik ──▶ hub ◀══ TLS 1.3, dialled by the agent ══ agent ──▶ app
                │          │                                        │
                └─ Docker API ─┘ (Unix socket, read-only)           └─ Docker socket
```

The hub offers Traefik a Docker API that lists the containers of every host. Traefik's own Docker provider reads the labels, so routers, middlewares, `name@docker` references, health checks, default rules, constraints, load balancing, TCP and UDP behave as they do for local containers. For a remote container, the hub replaces the address and ports with its own and forwards what arrives there.

## Set up

You need Docker with Compose on every host. Clone this repository on each one.

**1. On the Traefik host**

```sh
cd examples/gateway
echo "LAN_IP=192.168.1.10" > .env      # this host's LAN address
docker compose up -d --build
docker compose exec hub /labelhop token create media-server
```

The last command prints a token once. Create one per remote host.

To add the hub to a Traefik you already run, copy the `hub` service, its network and its volumes from [examples/gateway/compose.yml](examples/gateway/compose.yml), then change three things on Traefik:

- `providers.docker.endpoint` becomes `unix:///run/labelhop/docker.sock`
- mount the `labelhop` volume at `/run/labelhop`, in place of `/var/run/docker.sock`
- join the `hub` network

Keep the rest of your Traefik configuration. Local containers keep working through the hub. If they are on a different network from the hub, as they should be, set `providers.docker.network` or the `traefik.docker.network` label as usual for a Traefik with several networks.

**2. On each remote host**

```sh
cd examples/remote
printf 'LH_HUB=192.168.1.10:7443\nTR_TOKEN=<the token>\n' > .env && chmod 600 .env
docker compose up -d --build
```

**3. Label an app on that host**, exactly as you would next to Traefik. [examples/remote/whoami.yml](examples/remote/whoami.yml) is one to try.

Check the result on the Traefik host:

```sh
docker compose exec hub /labelhop status
```

## Security

**How the two sides know each other.** A token holds the host's name, a random 256-bit secret, and the hash of the hub's public key. The agent refuses any server whose key doesn't match, before it sends anything. The hub then checks the secret, of which it stores only a hash. The connection is always TLS 1.3 and can't be downgraded or turned off.

**Adding and removing hosts.** `token create <name>` and `token revoke <name>`. A revoked host is disconnected, and its routes removed, within a few seconds. To replace a leaked token, revoke it and create a new one.

**What is exposed.** Port 7443 on the gateway's LAN address. Remote hosts open no ports. The hub's Docker API is a Unix socket shared with Traefik alone; it is read-only and leaves out environment variables, mounts and commands, which never leave their host either.

**If a remote host is compromised**, the attacker holds a trusted label source, just like someone who can start containers on the Traefik host today. They can:

- claim any hostname, including one that belongs to another host, and receive its traffic
- use `loadbalancer.server.url` to make Traefik connect to other addresses it can reach
- expose Traefik's own dashboard through `api@internal`

They can't run anything on the gateway through the hub, read other hosts' containers, or reach other agents. Revoke the host's token to cut it off.

**If the gateway is compromised**, the attacker can reach the labelled ports of reported containers on each host. The agent refuses other ports and containers, and it accepts no commands.

**The Docker socket.** The agent and the hub mount it, and access to that socket amounts to root on the host. Both only send read requests. The `:ro` on the mount does not enforce that; to enforce it, run a socket proxy that allows `CONTAINERS` and `EVENTS` and set `DOCKER_HOST=tcp://...`.

## Good to know

- **Same name on two hosts.** Containers with the same Compose project, service and Traefik labels are treated as replicas and load-balanced. If their labels differ, the hub appends the host's name to one's default service name so that unrelated apps don't mix, and logs it.
- **Lost connections.** A host's routes stay for 15 seconds after its connection drops, then disappear. Requests to it fail with 502 meanwhile. An agent that is stopped normally is removed at once. A cable that is silently cut takes up to about 20 seconds more to notice.
- **TCP health checks and retries.** The hub accepts a connection before the container does. Traefik's TCP health check therefore succeeds even if the container's port is closed, and the `retry` middleware may not retry. HTTP health checks are accurate.
- **UDP** travels inside a TCP connection, which adds delay when packets are lost.
- **macvlan and rootless Docker.** The agent reaches containers from the host's network, which can't reach these. Instead, attach the agent to a Docker network that it shares with the apps.
- **Swarm** services aren't covered, only containers.
- **`server.url` labels** are resolved from the Traefik host.

## Settings

| Variable | For | Default | Meaning |
|---|---|---|---|
| `LH_HUB` | agent | required | Hub address, `host:port` |
| `LH_TOKEN`, `LH_TOKEN_FILE` | agent | required | Token, or a file that holds it |
| `LH_EXPOSED_BY_DEFAULT` | agent | `true` | `false` reports only containers with `traefik.enable=true` |
| `LH_HOST_ADDRESS` | agent | `127.0.0.1` | Where host-networked containers are reached |
| `LH_SERVER_NAME` | agent | from `LH_HUB` | TLS server name |
| `LH_LISTEN` | hub | `:7443` | Address for agents |
| `LH_ADVERTISE_ADDRESS` | hub | its only IPv4 | Address at which Traefik reaches the hub |
| `LH_OFFLINE_GRACE` | hub | `15s` | How long routes outlive a lost connection |
| `LH_DATA` | hub | `/data` | The hub's key and agent list |
| `LH_SOCKET` | both | `/run/labelhop/docker.sock` | Local socket |
| `DOCKER_HOST` | both | `unix:///var/run/docker.sock` | Docker to watch; `none` on the hub ignores the local host |
| `LH_LOG_LEVEL` | both | `info` | `debug`, `info`, `warn` or `error` |

## Develop

`go test -race ./...` runs the tests. They need no Docker. Code is formatted with `gofmt` and documented with [Go doc comments](https://go.dev/doc/comment); run `go doc -all ./internal/hub` to read them.
