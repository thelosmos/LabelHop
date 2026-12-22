# Limitations

Almost everything works as it does for a container beside Traefik. These are the exceptions.

## Losing a host takes a moment to notice

If a machine loses power or its network, its apps return errors for up to about 35 seconds before their routes disappear. A Traefik [health check](Label-Your-Apps.md#health-check) with a short interval shortens this for apps that run on several hosts.

## TCP health checks and retries

The hub accepts Traefik's connection before the agent has reached the container. So:

- Traefik's **TCP** health check succeeds even if the container's port is closed. HTTP health checks are accurate.
- The `retry` middleware may not retry after a failed connection, because from Traefik's side it didn't fail.

## UDP

UDP travels inside a TCP connection. On a LAN this is rarely noticeable. When packets are lost, they arrive late instead of never, which suits DNS better than games or calls.

## macvlan and rootless Docker

The example agent uses the host's network, from which containers on macvlan networks and in rootless Docker can't be reached. Instead of `network_mode: host`, attach the agent to a Docker network that it shares with the apps:

```yaml
services:
  agent:
    networks: [apps]

networks:
  apps:
    external: true
```

The agent then picks that network for containers that are on several.

## `server.url` labels

`loadbalancer.server.url` is resolved from the Traefik host, not from the app's host. Use `loadbalancer.server.port` for containers.

## `useBindPortIP`

This Traefik option has no effect on remote containers. They are reached through the hub in any case.

## Swarm

Swarm services aren't covered, only containers. Traefik's separate Swarm provider keeps working beside the hub.

## Tested versions

All features were tested with Traefik v3.8.3, and basic web routing with v3.0. Traefik v2 is untested.
