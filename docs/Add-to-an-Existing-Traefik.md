# Add to an existing Traefik

Traefik keeps its version, entrypoints, certificates and other providers. You add one container and change where Traefik looks for Docker.

First [build the image](Getting-Started.md#1-get-the-code-and-build-the-image) on the Traefik host. Keep a copy of your current Compose file, so that you can go back.

## 1. Add the hub

Add this service to the Compose file that runs Traefik:

```yaml
services:
  hub:
    image: labelhop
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

Add its network and volumes at the end of the file, merging them with any that you have:

```yaml
networks:
  hub:

volumes:
  labelhop:
  hub-data:
```

Give the hub no other network. Only Traefik should share one with it.

## 2. Change Traefik

In the same file, on the Traefik service:

1. **Join the hub's network.** Add `hub` to `networks`, and keep those already there. If the service has no `networks` entry, it uses `default`, so write `networks: [default, hub]`.
2. **Mount the hub's socket.** Replace the `/var/run/docker.sock` volume with `labelhop:/run/labelhop:ro`.
3. **Point the Docker provider at it.** Use the form that matches your setup:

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

If Traefik uses `network_mode: host`, skip the first change. It reaches the hub without it.

Traefik now has at least two networks. If you haven't told it which one your local apps use, do so with `providers.docker.network=<name>`, or with a `traefik.docker.network` label on each app that is attached to several.

## 3. Apply and check

```sh
docker compose up -d
docker compose exec hub /labelhop status
```

Your local apps should work as before, now listed to Traefik by the hub. Open one or two to confirm, then [create a token](Getting-Started.md#3-create-a-token-for-the-remote-host) for your first remote host.

## Go back

Restore your old Compose file and run `docker compose up -d --remove-orphans`. Local apps return to the way they were, and remote ones lose their routes.
