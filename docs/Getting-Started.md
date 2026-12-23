# Getting started

In this guide you set up a Traefik host and one remote host, then open an app that runs on the remote one.

## Before you begin

You need:

- Docker with the Compose plugin on both machines (`docker compose version` prints a version)
- Both machines on the same LAN, and the LAN address of the Traefik host

The examples use `192.168.1.10` for the Traefik host and `media-server` for the remote one. Replace them with your own.

> If you already run Traefik, follow [Add to an existing Traefik](Add-to-an-Existing-Traefik.md) instead of steps 1 and 2, and come back for step 3.

## 1. Get the Compose file

On the Traefik host, make a folder and download the example Compose file:

```sh
mkdir labelhop
cd labelhop
curl -fLO https://raw.githubusercontent.com/thelosmos/LabelHop/main/examples/gateway/compose.yml
```

It runs Traefik and the hub. Docker downloads the LabelHop image when you start them, so there is nothing to build.

## 2. Start Traefik and the hub

Still in that folder, with the LAN address of this host:

```sh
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

On the remote host, make a folder and download the agent's Compose file and an example app:

```sh
mkdir labelhop-agent
cd labelhop-agent
curl -fLO https://raw.githubusercontent.com/thelosmos/LabelHop/main/examples/remote/compose.yml
curl -fLO https://raw.githubusercontent.com/thelosmos/LabelHop/main/examples/remote/whoami.yml
```

The image works on both Intel/AMD and ARM machines, such as a Raspberry Pi with a 64-bit system.

## 5. Start the agent

In the same folder on the remote host:

```sh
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
