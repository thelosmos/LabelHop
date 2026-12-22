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
docker build -t labelhop .
```

The tests need no Docker. `internal/hub/tunnel_test.go` runs a real hub and agent against an imitation of Docker.

## Conventions

- Format with `gofmt`, and check with `go vet`.
- Write [Go doc comments](https://go.dev/doc/comment) for every exported name, and for others where the purpose isn't obvious.
- When messages between agent and hub change incompatibly, raise the number in `wire.ALPN`. Old and new versions then refuse each other instead of misbehaving.
- Update `docs` in the same change.

## Publish the wiki

Edit the pages in `docs`, never in the wiki, where the next publish overwrites them. Then run:

```sh
scripts/publish-wiki.sh
```

This needs a wiki that has at least one page. GitHub offers wikis for private repositories on paid plans only. Turn it on under **Settings → General → Features → Wikis**, then create the first page on the **Wiki** tab.
