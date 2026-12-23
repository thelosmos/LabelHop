# Upgrade and back up

## Upgrade

On the Traefik host, in the `LabelHop` directory:

```sh
git pull
docker build -t labelhop .
docker save labelhop | ssh you@media-server docker load   # for each remote host
```

Then run `docker compose up -d --no-build` in the hub's directory, and in the agent's directory on each host. Remote apps are interrupted for a few seconds while the containers are replaced. Tokens stay valid.

Always upgrade the hub and all agents together.

To upgrade Traefik, change its image tag as usual.

## Back up

You only need to back up the `hub-data` volume, which holds the hub's private key and the list of hosts. The agents don't store anything.

Find the volume's full name with `docker volume ls`. With the example setup it is `gateway_hub-data`:

```sh
docker run --rm -v gateway_hub-data:/data:ro -v "$PWD":/backup alpine \
  tar czf /backup/hub-data.tgz -C /data .
```

Keep the file private, because anyone who has the key can pose as your hub.

## Restore

With the hub stopped (`docker compose stop hub`):

```sh
docker run --rm -v gateway_hub-data:/data -v "$PWD":/backup alpine \
  tar xzf /backup/hub-data.tgz -C /data
docker compose start hub
```

If you have no backup, start with an empty volume and create a new token for every host.

## Move Traefik to another machine

Restore the volume on the new machine and start the hub there. If its address changes, update `LH_HUB` on each host. The tokens stay the same.
