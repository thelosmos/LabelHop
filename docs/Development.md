# Development

LabelHop is written in Go and has one direct dependency, [go-yamux](https://github.com/libp2p/go-yamux), which runs many streams over one connection.

## Layout

| Path | Contents |
|---|---|
| `main.go` | Commands and settings |
| `internal/hub` | Docker API for Traefik, merging of hosts, listeners, tokens |
| `internal/agent` | Reporting containers and connecting streams to them |
| `internal/docker` | Small Docker client, and the rules for which ports Traefik uses |
| `internal/wire` | Messages between agent and hub, and the token format |
| `internal/tunnel` | Copying between connections and streams |
| `examples` | Compose files |
| `docs` | This documentation |
| `scripts/publish-wiki.sh` | Copies `docs` to the GitHub wiki |

Read the code's own documentation with `go doc -all ./internal/hub`.

## Build and test

```sh
go test -race ./...
docker build -t ghcr.io/thelosmos/labelhop:latest .
```

The image has the name that the example files use, so `docker compose up -d` runs your build. `docker compose pull` replaces it with the published one.

You don't need Docker to run the tests. `internal/hub/tunnel_test.go` runs a real hub and agent against an imitation of Docker.

## Conventions

- Format with `gofmt`, and check with `go vet`.
- Write [Go doc comments](https://go.dev/doc/comment) for every exported name, and for others where the purpose isn't obvious.
- When messages between agent and hub change incompatibly, raise the number in `wire.ALPN`. Old and new versions then refuse to connect to each other, which avoids misread messages.
- Update `docs` in the same change as the code.

## The wiki

Edit the pages in `docs`. Don't edit them in the wiki, because the next change to `docs` overwrites them.

The Wiki workflow copies `docs` to the wiki when a change reaches `main`. To run it by hand, open **Actions → Wiki → Run workflow**.

A fork needs its own wiki with at least one page. Turn it on under **Settings → General → Features → Wikis**, then create the first page on the **Wiki** tab.
