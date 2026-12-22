# Security

## In short

- Everything between hosts is encrypted with TLS 1.3. There is no unencrypted mode.
- Each host has its own token, which you can revoke at any time.
- One port opens, on the Traefik host. Remote hosts open none.
- A host that you let join is trusted to define routes. [Read what that means](#if-a-remote-host-is-hijacked).

## How the two sides know each other

A token has three parts: the host's name, a random 256-bit secret, and a hash of the hub's public key.

- **The agent verifies the hub.** It compares the hub's key with the hash, and disconnects if they differ. An impostor on your LAN learns nothing, since the secret hasn't been sent yet.
- **The hub verifies the agent** by its secret. The hub stores only a SHA-256 hash, so its files can't be used to join.

The hub creates its key on first start, and it never leaves the `hub-data` volume.

## What is exposed

| What | To whom |
|---|---|
| Port 7443 on the Traefik host | Your LAN. It answers only to valid tokens |
| Hub ports 20000 to 32767 | Containers on the `hub` network, which should be Traefik alone |
| The hub's Docker API | Traefik, through a socket in a shared volume |

**Bind port 7443 to the LAN address**, as the examples do. Docker's published ports bypass host firewalls such as ufw, so a plain `7443:7443` is reachable from every network that the host is on.

The hub's Docker API can't change anything. It leaves out environment variables, mounts and commands, which often contain passwords. Those never leave their own host either. Labels are sent, so don't put secrets in labels beyond what Traefik needs.

## The Docker socket

The hub and every agent mount their host's Docker socket. Control of that socket is as powerful as root. LabelHop only sends read requests, but `:ro` on the mount doesn't enforce this.

To enforce it, put a filtering proxy in between. For an agent:

```yaml
services:
  docker-proxy:
    image: ghcr.io/tecnativa/docker-socket-proxy
    restart: unless-stopped
    environment:
      CONTAINERS: 1
      EVENTS: 1
    ports:
      - "127.0.0.1:2375:2375"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro

  agent:
    environment:
      DOCKER_HOST: tcp://127.0.0.1:2375
```

Then remove the agent's own socket mount. Any program on that host can now read container details through port 2375, including environment variables.

## If a remote host is hijacked

Its attacker can do what a container's labels can do on the Traefik host:

- claim any hostname, including one of another host's apps, and receive that traffic
- make Traefik connect to other addresses that it can reach, with `loadbalancer.server.url`
- publish Traefik's dashboard, by routing to `api@internal`

They can't run anything on the Traefik host through the hub, read other hosts' containers, or connect to other agents.

Cut the host off with `token revoke`. See [Manage hosts](Manage-Hosts.md#remove-a-host).

## If the Traefik host is hijacked

Its attacker sees all traffic, since Traefik decrypts it. Through the agents, they can reach the ports that reported containers offer to Traefik. An agent refuses every other port and container, and has no way to run commands.

## If a token leaks

Whoever has it and can reach port 7443 can pose as that host. [Replace the token](Manage-Hosts.md#replace-a-token).

## Checklist

- [ ] Port 7443 is bound to the LAN address
- [ ] Only Traefik and the hub are on the `hub` network
- [ ] Every host has its own token
- [ ] `.env` files with tokens have mode 600 and aren't in Git
- [ ] `LH_EXPOSED_BY_DEFAULT` is `false`, so that apps are reported only when you say so
- [ ] The `hub-data` volume is [backed up](Upgrade-and-Back-Up.md), and the backup is kept private
