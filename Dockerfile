FROM golang:1.24-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/aniseyra ./cmd/server

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 10001 app && useradd -u 10001 -g app -d /data -s /usr/sbin/nologin app \
 && mkdir -p /data/builds && chown -R app:app /data
COPY --from=build /out/aniseyra /usr/local/bin/aniseyra
USER app
ENV HTTP_ADDR=0.0.0.0:8080 STORAGE_DIR=/data/builds
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/aniseyra"]
