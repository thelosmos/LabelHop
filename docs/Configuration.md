# Configuration

All settings are environment variables. There is no configuration file.

## Agent

| Variable | Default | Meaning |
|---|---|---|
| `LH_HUB` | required | The hub's address, as `host:port` |
| `LH_TOKEN` | required, or `LH_TOKEN_FILE` | The token from `token create` |
| `LH_TOKEN_FILE` | none | File that holds the token. Ignored if `LH_TOKEN` is set |
| `LH_EXPOSED_BY_DEFAULT` | `true` | `false` reports only containers with `traefik.enable=true`. The example sets `false` |
| `LH_HOST_ADDRESS` | `127.0.0.1` | Where the agent reaches containers that use host networking |
| `LH_SERVER_NAME` | host part of `LH_HUB` | TLS server name. Needed only [behind Traefik's own port](#let-agents-in-through-port-443) with an IP address in `LH_HUB` |

These settings only control what the agent reports. Traefik still applies its own `exposedByDefault` and `constraints`.

## Hub

| Variable | Default | Meaning |
|---|---|---|
| `LH_LISTEN` | `:7443` | Address on which agents connect, inside the container |
| `LH_ADVERTISE_ADDRESS` | the container's only IPv4 address | IP address at which Traefik reaches the hub. Set it if the hub has several networks |
| `LH_OFFLINE_GRACE` | `15s` | How long routes stay after a connection is lost |
| `LH_DATA` | `/data` | Where the hub keeps its key and its list of hosts |

## Both

| Variable | Default | Meaning |
|---|---|---|
| `DOCKER_HOST` | `unix:///var/run/docker.sock` | The Docker to watch: `unix:///path` or `tcp://host:port`. On the hub, `none` leaves out the Traefik host's own containers |
| `LH_SOCKET` | `/run/labelhop/docker.sock` | The hub's Docker API for Traefik. The agent uses it for its health check |
| `LH_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

## Commands

The program is `/labelhop` in the container.

| Command | Meaning |
|---|---|
| `hub` | Run beside Traefik |
| `agent` | Run on a remote host |
| `token create <name>` | Let a host join, and print its token once |
| `token revoke <name>` | Disconnect a host and refuse its token |
| `token list` | List the hosts that may join |
| `status` | Show connected hosts and their containers. Hub only |
| `healthcheck` | Exit with 0 if this container works. Docker runs it every 15 seconds |
| `version` | Print the version. It is `dev` if you built the image yourself without `--build-arg VERSION=…` |

## Ports

| Port | Where | Who connects |
|---|---|---|
| 7443/tcp | Published on the Traefik host | Agents |
| 20000 to 32767 | Hub container only, never published | Traefik |

## Let agents in through port 443

If you don't want to open port 7443, Traefik can pass the agents' connections on without decrypting them. Remove `ports` from the hub and add these labels, using a name that resolves to the Traefik host:

```yaml
    labels:
      - traefik.enable=true
      - traefik.docker.network=labelhop_hub # <project>_hub; see "docker network ls"
      - traefik.tcp.routers.agents.rule=HostSNI(`agents.example.com`)
      - traefik.tcp.routers.agents.entrypoints=websecure
      - traefik.tcp.routers.agents.tls.passthrough=true
      - traefik.tcp.services.agents.loadbalancer.server.port=7443
```

Agents then use `LH_HUB=agents.example.com:443`. This makes the agents depend on Traefik being up, but so do the apps they serve.
