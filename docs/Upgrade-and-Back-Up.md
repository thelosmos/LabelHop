# Upgrade and back up

## Upgrade

Read the [release notes](https://github.com/thelosmos/LabelHop/releases) first. Changes that need something from you are listed under "Breaking changes".

Then run this in the hub's directory, and in the agent's directory on each remote host:

```sh
docker compose pull
docker compose up -d
```

In a Compose file that also runs other services, add the service name, `hub` or `agent`, to both commands. Remote apps are interrupted for a few seconds while the containers are replaced. Tokens stay valid.

Always upgrade the hub and all agents together. This also applies when you add a host later, because a new host downloads the newest version.

## Stay on one version

The example files use the `latest` tag. To decide yourself when the version changes, write the version in the `image` line on every host:

```yaml
image: ghcr.io/thelosmos/labelhop:0.1.0
```

To upgrade, or to go back, change the number everywhere and run `docker compose up -d`.

## Upgrade Traefik

Change its image tag as usual.

## Back up

You only need to back up the `hub-data` volume, which holds the hub's private key and the list of hosts. The agents don't store anything.

Find the volume's full name with `docker volume ls`. With the example setup it is `labelhop_hub-data`:

```sh
docker run --rm -v labelhop_hub-data:/data:ro -v "$PWD":/backup alpine \
  tar czf /backup/hub-data.tgz -C /data .
```

Keep the file private, because anyone who has the key can pose as your hub.

## Restore

With the hub stopped (`docker compose stop hub`):

```sh
docker run --rm -v labelhop_hub-data:/data -v "$PWD":/backup alpine \
  tar xzf /backup/hub-data.tgz -C /data
docker compose start hub
```

If you have no backup, start with an empty volume and create a new token for every host.

## Move Traefik to another machine

Restore the volume on the new machine and start the hub there. If its address changes, update `LH_HUB` on each host. The tokens stay the same.
