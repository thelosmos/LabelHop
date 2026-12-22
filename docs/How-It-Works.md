# How it works

```
 Traefik host                                   Remote host
┌──────────────────────────────────┐           ┌──────────────────────────┐
│ browser ─▶ Traefik ──▶ hub       │◀══ TLS ═══│ agent ──▶ app containers │
│              │          │        │           │   │                      │
│              └─ socket ─┘        │           │   └──▶ Docker            │
│                         └▶ Docker│           │                          │
└──────────────────────────────────┘           └──────────────────────────┘
```

## Discovery

1. The agent asks its own Docker for the list of containers, and watches for changes.
2. It sends the hub the parts of that list that Traefik uses: ID, name, image, state, health, labels, ports and networks.
3. The hub adds the Traefik host's own containers and gives Traefik the result as a Docker API on a Unix socket.
4. Traefik's Docker provider reads the labels, as it would from Docker itself.

Because Traefik reads the labels itself, LabelHop doesn't need its own version of that logic, which could behave differently.

## Traffic

Traefik would normally connect to a container's own address, but that address means nothing on another host. For a remote container, the hub therefore shows Traefik its own address, and replaces each port that Traefik would use with a hub port between 20000 and 32767.

When Traefik connects to a hub port, the hub opens a stream over the agent's connection, and the agent connects that stream to the container. Many streams share one TCP connection, and a slow one doesn't block the others.

A container gets its hub port from a hash of its host and ID, so it normally keeps the port when the hub restarts.

## When something stops

| Event | What happens |
|---|---|
| A container starts or stops | Traefik's routes follow as fast as for a local container |
| The agent is stopped | Its routes are removed at once |
| The connection breaks | Routes stay for 15 seconds in case it returns. Requests to that host get a 502 meanwhile |
| A host vanishes without closing its connection | The hub needs up to about 20 seconds to notice, then the 15 seconds begin |
| The hub restarts | Traefik keeps its routes. Remote apps are interrupted for about a second, local ones not at all |
| Traefik restarts | Everything returns with it. The agents stay connected |

After it starts, the hub makes Traefik wait up to 5 seconds for the known hosts to reconnect. Otherwise Traefik would briefly drop their routes.

## Joining

A [token](Security.md#how-the-two-sides-know-each-other) contains the host's name, a secret, and a fingerprint of the hub's key. The agent dials the hub, checks the fingerprint, and only then sends the secret.
