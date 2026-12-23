# LabelHop documentation

LabelHop lets the Traefik you already run route to containers on your other Docker hosts. You label those containers exactly as you would on the Traefik host, and you don't have to publish any ports for them.

It is one program with two roles. The hub runs in a container beside Traefik, and an agent runs in a container on every other Docker host. Each agent connects to the hub over your LAN, and everything between the two travels over that encrypted connection.

## Start here

1. [Getting started](Getting-Started.md): set up Traefik, the hub and a first remote app. If you already run Traefik, follow [Add to an existing Traefik](Add-to-an-Existing-Traefik.md) instead of steps 1 and 2.
2. [Label your apps](Label-Your-Apps.md): examples to copy for web, HTTPS, middlewares, TCP, UDP and load balancing.
3. [Manage hosts](Manage-Hosts.md): add, list and remove hosts, and replace tokens.

## Look something up

- [Configuration](Configuration.md): every setting and command
- [Troubleshooting](Troubleshooting.md): symptoms, log messages and fixes
- [Upgrade and back up](Upgrade-and-Back-Up.md)
- [Limitations](Limitations.md): what works differently from a local container

## Understand it

- [How it works](How-It-Works.md)
- [Security](Security.md): what is protected, what is exposed, and what a hijacked host could do
- [Development](Development.md): code layout, tests and conventions

## Words used here

| Word | Meaning |
|---|---|
| Traefik host | The machine that runs Traefik and the hub |
| Remote host | Any other Docker machine; it runs an agent |
| Token | The credential that lets one remote host join |
| Hub port | The port on the hub that leads to one port of one remote container |
