# The brain ships as a single static binary with the admin console embedded in it — a deployment
# that also needs a directory of assets alongside it is a deployment that will eventually be missing
# them.

FROM golang:1.26-alpine AS build
WORKDIR /src

# Dependencies first, so edits to the source do not re-download the module cache.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO stays off: the SQLite driver is pure Go, which is why the result runs on a scratch image.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/brain ./cmd/brain

FROM alpine:3.22
# Certificates are needed only by the HTTP fallback transport; the sidecar path touches neither the
# network nor TLS. Timezone data matters more than it looks: capture times are rendered per slot.
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 chromatrope

COPY --from=build /out/brain /usr/local/bin/brain

# Its own state — playback history and the settings the console edits — lives on a volume, never in
# Immich's database.
RUN mkdir -p /var/lib/chromatrope && chown chromatrope /var/lib/chromatrope
VOLUME /var/lib/chromatrope

USER chromatrope
EXPOSE 8477
ENTRYPOINT ["brain"]
CMD ["-config", "/etc/chromatrope/config.yaml", "serve", "-addr", ":8477"]
