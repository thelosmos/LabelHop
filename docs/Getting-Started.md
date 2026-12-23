# Getting started

In this guide you set up a Traefik host and one remote host, then open an app that runs on the remote one.

## Before you begin

You need:

- Docker with the Compose plugin on both machines (`docker compose version` prints a version)
- Git on the Traefik host
- A GitHub account that can open the LabelHop repository
- Both machines on the same LAN, and the LAN address of the Traefik host

The examples use `192.168.1.10` for the Traefik host and `media-server` for the remote one. Replace them with your own.

> If you already run Traefik, do step 1, then [Add to an existing Traefik](Add-to-an-Existing-Traefik.md), and come back for step 3.

## 1. Get the files and sign in

On the Traefik host, get the example files:

```sh
git clone https://github.com/thelosmos/LabelHop.git
cd LabelHop
```

Docker downloads the LabelHop image from GitHub. The image is private, so each machine has to sign in once:

1. On GitHub, [create a personal access token (classic)](https://github.com/settings/tokens/new?scopes=read:packages&description=LabelHop+image). Select only the `read:packages` scope.
2. On the Traefik host, sign in with your GitHub username. When Docker asks for a password, paste the token:

   ```sh
   docker login ghcr.io -u YOUR_GITHUB_USERNAME
   ```

It answers `Login Succeeded`. Sign in as the same user that runs `docker compose`, so if you use `sudo` for one, use it for both.

This token only downloads images. It has nothing to do with the LabelHop token that you create in step 3. See [Security](Security.md#the-github-token) for where Docker keeps it.

## 2. Start Traefik and the hub

Still on the Traefik host:

```sh
cd examples/gateway
echo "LAN_IP=192.168.1.10" > .env
docker compose up -d
```

Check that both containers are running:

```sh
docker compose ps
```

After about 15 seconds, `hub` shows `healthy`. If it doesn't, see [Troubleshooting](Troubleshooting.md).

## 3. Create a token for the remote host

On the Traefik host, in the directory of your Compose file:

```sh
docker compose exec hub /labelhop token create media-server
```

It prints one line that starts with `lh1.media-server.` Copy the whole line now, because it is shown only once, and treat it like a password.

## 4. Prepare the remote host

On the Traefik host, in the `LabelHop` directory, copy the agent's files over:

```sh
scp -r examples/remote you@media-server:labelhop-agent
```

Then sign in on the remote host, as you did in step 1:

```sh
docker login ghcr.io -u YOUR_GITHUB_USERNAME
```

The image works on both Intel/AMD and ARM machines, such as a Raspberry Pi with a 64-bit system.

## 5. Start the agent

On the remote host:

```sh
cd labelhop-agent
nano .env
```

Put these two lines in the file, with your address and token:

```
LH_HUB=192.168.1.10:7443
LH_TOKEN=lh1.media-server.…
```

Then:

```sh
chmod 600 .env
docker compose up -d
docker compose logs agent
```

The log should contain `Connected to the hub`.

## 6. Try an app

On the remote host, start the example app, which publishes no ports:

```sh
docker compose -f whoami.yml up -d
```

From any machine on the LAN, ask Traefik for it:

```sh
curl -H "Host: whoami.example.com" http://192.168.1.10
```

The reply comes from the remote host, through Traefik, and has lines such as `Hostname: …`.

To see what is connected, run this on the Traefik host:

```sh
docker compose exec hub /labelhop status
```

```
HOST           STATE    FROM                 VERSION
media-server   online   192.168.1.20:46024   0.1.0

HOST           CONTAINER                 STATE     PORTS (CONTAINER -> HUB)
media-server   labelhop-agent-whoami-1   running   80/tcp -> 21015
```

Remove the example with `docker compose -f whoami.yml down`.

## Next

- [Label your apps](Label-Your-Apps.md)
- To add more hosts, repeat steps 3 to 5 with a new name and token for each
