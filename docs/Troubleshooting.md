# Troubleshooting

## Find the broken part

On the Traefik host:

```sh
docker compose exec hub /labelhop status
```

- If the host is `offline` or missing, go to [The agent doesn't connect](#the-agent-doesnt-connect).
- If the host is `online` but the container is missing, go to [The container isn't listed](#the-container-isnt-listed).
- If the container is listed, go to [The container is listed but the app doesn't open](#the-container-is-listed-but-the-app-doesnt-open).

Then check the logs:

```sh
docker compose logs hub      # on the Traefik host
docker compose logs agent    # on the remote host
```

For more detail, set `LH_LOG_LEVEL` to `debug`.

## The image doesn't download

| The error says | Cause and fix |
|---|---|
| `unauthorized` or `denied` | This user isn't signed in, or the GitHub token expired or lacks `read:packages`. [Sign in again](Getting-Started.md#1-get-the-files-and-sign-in), as the user that runs `docker compose` |
| `no matching manifest` | The machine has a 32-bit system. The image needs 64-bit Intel/AMD or ARM |

## The agent doesn't connect

Look for `Not connected to the hub` in the agent's log.

| The error says | Cause and fix |
|---|---|
| `connection refused` | Nothing is listening at that address. Check that the hub runs, and that `LH_HUB` and the hub's `LAN_IP` are the same address |
| `i/o timeout`, `no route to host` or `deadline exceeded` | The network or a firewall blocks port 7443. Test with `nc -vz 192.168.1.10 7443` |
| `the hub refused this agent: unknown or revoked token` | [Replace the token](Manage-Hosts.md#replace-a-token) |
| `the server's key does not match the token` | The token is from another hub, or `hub-data` was deleted. Create new tokens. If neither applies, something else is answering at that address |
| `malformed token` | Part of the token is missing. Copy the whole line |

If the agent connects and disconnects over and over, and the hub logs `Agent connected again, closing its earlier connection` each time, two hosts use the same token.

## The container isn't listed

- The container has no `traefik.enable=true` label. The example agent reports only containers that have it.
- The container was created before you added the label. Run `docker compose up -d` to recreate it.
- The agent can't read Docker. Its log says `Lost Docker, retrying`, with the reason.

## The container is listed but the app doesn't open

| You see | Likely cause |
|---|---|
| `404 page not found` | Traefik has no matching route. Check the hostname in the rule, the entrypoint, and that the container isn't `unhealthy` |
| `502 Bad Gateway` | The agent can't reach the container's port. Its log says `Cannot reach container`, with the reason |
| `503` or `no available server` | Traefik's health check for the service fails |
| Certificate warning | This comes from Traefik. Check the certificate resolver on the Traefik host |

The reasons after `Cannot reach container` mean:

- `connection refused`: the app listens on another port, or only on `127.0.0.1` inside its container. Set `loadbalancer.server.port` to the right one.
- `i/o timeout` or `no route to host`: the agent can't reach the container's network. See [macvlan and rootless Docker](Limitations.md#macvlan-and-rootless-docker).
- `container has no network address`: the container has just stopped, or has no network.

If `status` shows no port for the container, the image exposes none. Add the `loadbalancer.server.port` label.

Traefik's own log and dashboard show routes with errors, such as a router name that is used twice.

## Local apps stopped working after adding the hub

- Traefik logs `Failed to retrieve information of the docker client`: the socket volume or the endpoint is wrong. Compare with [Add to an existing Traefik](Add-to-an-Existing-Traefik.md#2-change-traefik). A few such lines at startup are normal.
- `504 Gateway Timeout`: Traefik picked a network that it doesn't share with the app. Set `providers.docker.network`.

## The hub doesn't start

| The log says | Fix |
|---|---|
| `found 2 IPv4 addresses` (or another number) | Attach the hub to a single network, or set `LH_ADVERTISE_ADDRESS` to its address on the one shared with Traefik |
| `set it to this host's LAN address` | Create `.env` with `LAN_IP`, as in [Getting started](Getting-Started.md#2-start-traefik-and-the-hub) |
| `cannot assign requested address` | `LAN_IP` isn't an address of this machine |

## Messages that need no action

- `Another host has a different container with the same name`: see [Different apps with the same name](Label-Your-Apps.md#different-apps-with-the-same-name).
- `Refused a connection`: something connected to port 7443 without a valid token, such as a port scanner. If you see it often from one of your hosts, that host's token is wrong.
