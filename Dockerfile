# The compiler runs natively and cross-compiles for the target platform.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/labelhop .

FROM scratch
COPY --from=build /out/labelhop /labelhop
# Traefik must not route to the hub or the agent themselves.
LABEL traefik.enable="false"
ENTRYPOINT ["/labelhop"]
HEALTHCHECK --interval=15s --timeout=6s --start-period=15s CMD ["/labelhop", "healthcheck"]
