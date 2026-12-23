# Add to an existing Traefik

You add one container and change where Traefik looks for Docker. Traefik keeps its version, entrypoints, certificates and other providers.

First [get the files and sign in](Getting-Started.md#1-get-the-files-and-sign-in) on the Traefik host. Keep a copy of your current Compose file in case you want to go back.

## 1. Add the hub

Add this service to the Compose file that runs Traefik:

```yaml
services:
  hub:
    image: ghcr.io/thelosmos/labelhop:latest
    command: hub
    restart: unless-stopped
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    ports:
      - "192.168.1.10:7443:7443" # this host's LAN address
    networks: [hub]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
      - labelhop:/run/labelhop
      - hub-data:/data
```

Add its network and volumes at the end of the file, merging them with any you already have:

```yaml
networks:
  hub:

volumes:
  labelhop:
  hub-data:
```

Don't attach the hub to any other network. Only Traefik should share one with it.

## 2. Change Traefik

In the same file, on the Traefik service:

1. Add `hub` to `networks`, and keep the networks already there. If the service has no `networks` entry, it uses `default`, so write `networks: [default, hub]`.
2. Replace the `/var/run/docker.sock` volume with `labelhop:/run/labelhop:ro`.
3. Point the Docker provider at the hub's socket, in the form that matches your setup:

   Command line:

   ```yaml
   - --providers.docker.endpoint=unix:///run/labelhop/docker.sock
   ```

   `traefik.yml`:

   ```yaml
   providers:
     docker:
       endpoint: unix:///run/labelhop/docker.sock
   ```

If Traefik uses `network_mode: host`, skip the first change, because Traefik can already reach the hub.

Traefik now has at least two networks. If you haven't told it which one your local apps use, do so with `providers.docker.network=<name>`, or with a `traefik.docker.network` label on each app that is attached to several.

## 3. Apply and check

```sh
docker compose up -d
docker compose exec hub /labelhop status
```

Traefik now gets its list of local apps from the hub, and they should work as before. Open one or two to confirm, then [create a token](Getting-Started.md#3-create-a-token-for-the-remote-host) for your first remote host.

## Go back

Restore your old Compose file and run `docker compose up -d --remove-orphans`. Local apps go back to the way they were, and remote apps lose their routes.
