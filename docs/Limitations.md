# Limitations

Almost everything works as it does for a container beside Traefik, with the exceptions below.

## Losing a host takes a moment to notice

If a machine loses power or its network, its apps return errors for up to about 35 seconds before their routes disappear. A Traefik [health check](Label-Your-Apps.md#health-check) with a short interval shortens this for apps that run on several hosts.

## TCP health checks and retries

The hub accepts Traefik's connection before the agent has reached the container. This has two effects:

- Traefik's TCP health check succeeds even if the container's port is closed. HTTP health checks are accurate.
- The `retry` middleware may not retry after a failed connection, because Traefik sees that connection as successful.

## UDP

UDP travels inside a TCP connection. On a LAN this is rarely noticeable. A lost packet is sent again and arrives late, which is fine for DNS but worse for games or calls.

## macvlan and rootless Docker

The example agent uses the host's network, and it can't reach containers on macvlan networks or in rootless Docker from there. Instead of `network_mode: host`, attach the agent to a Docker network that it shares with the apps:

```yaml
services:
  agent:
    networks: [apps]

networks:
  apps:
    external: true
```

If a container is on several networks, the agent then uses the shared one.

## `server.url` labels

Traefik connects to `loadbalancer.server.url` from the Traefik host, not from the app's host. Use `loadbalancer.server.port` for containers.

## `useBindPortIP`

This Traefik option has no effect on remote containers. Traefik always reaches them through the hub.

## Swarm

LabelHop covers containers but not Swarm services. Traefik's separate Swarm provider keeps working beside the hub.

## Tested versions

All features were tested with Traefik v3.8.3, and basic web routing with v3.0. Traefik v2 is untested.
