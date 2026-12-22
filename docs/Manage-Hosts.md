# Manage hosts

Run these on the Traefik host, in the directory of the Compose file that has the hub.

## Add a host

```sh
docker compose exec hub /labelhop token create media-server
```

Names have 1 to 63 lowercase letters, digits or hyphens. Use one token per host. If two hosts share one, they keep disconnecting each other.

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

Its connection and its routes are gone within a few seconds, and the token stops working for good. On the host itself, `docker compose down` in the agent's directory removes the agent.

## Replace a token

Do this if a token may have leaked, or if you lost it:

```sh
docker compose exec hub /labelhop token revoke media-server
docker compose exec hub /labelhop token create media-server
```

Put the new token in the agent's `.env` and run `docker compose up -d --no-build` there. The host's apps are unavailable in between.

## Take a host down for maintenance

Run `docker compose stop` in the agent's directory. Traefik drops the host's routes at once, instead of sending requests to a machine that is about to disappear. `docker compose start` brings them back.

## Keep the token out of `.env`

Put the token in a file, and pass that instead:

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

Remove the `LH_TOKEN` line from the service when you do.
