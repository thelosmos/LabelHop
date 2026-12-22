# Manage hosts

Run these on the Traefik host, in the directory of the Compose file that has the hub.

## Add a host

```sh
docker compose exec hub /labelhop token create media-server
```

A name can have 1 to 63 lowercase letters, digits or hyphens. Create a separate token for each host, because two hosts that share one keep disconnecting each other.

Then follow [Getting started, step 4](Getting-Started.md#4-copy-the-image-and-the-agents-files-to-the-remote-host).

## See what is connected

```sh
docker compose exec hub /labelhop status
docker compose exec hub /labelhop token list
```

`status` shows live connections and remote containers. `token list` shows every host that may join, and since when.

## Remove a host

```sh
docker compose exec hub /labelhop token revoke media-server
```

The host's connection and routes are gone within a few seconds, and the token stops working for good. To remove the agent as well, run `docker compose down` in its directory on that host.

## Replace a token

Do this if a token may have leaked, or if you lost it:

```sh
docker compose exec hub /labelhop token revoke media-server
docker compose exec hub /labelhop token create media-server
```

Put the new token in the agent's `.env` and run `docker compose up -d --no-build` there. The host's apps are unavailable until the agent reconnects.

## Take a host down for maintenance

Run `docker compose stop` in the agent's directory. Traefik drops the host's routes at once, so it doesn't send requests to a machine that is about to go down. `docker compose start` brings them back.

## Keep the token out of `.env`

You can put the token in a file and pass that instead:

```yaml
services:
  agent:
    environment:
      LH_HUB: 192.168.1.10:7443
      LH_TOKEN_FILE: /run/secrets/labelhop
    secrets: [labelhop]

secrets:
  labelhop:
    file: ./token.txt
```

If you do this, remove the `LH_TOKEN` line from the service.
