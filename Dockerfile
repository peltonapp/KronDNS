# syntax=docker/dockerfile:1
ARG GO_VERSION=1.26

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
ARG VERSION=0.0.0-indev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/krondns ./cmd/krondns \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/updater ./cmd/updater \
 && mkdir /out/data

# Updater needs the docker CLI + compose plugin.
FROM docker:cli AS updater
COPY --from=build /out/updater /usr/local/bin/updater
ENTRYPOINT ["/usr/local/bin/updater"]

FROM gcr.io/distroless/static-debian12:nonroot AS krondns
# The port inside the container. Build with --build-arg PORT=7439 (a build variable in Coolify) to use another
# one; the listen address, EXPOSE and the health check all follow it.
ARG PORT=8080
COPY --from=build /out/krondns /krondns
COPY --from=build --chown=65532:65532 /out/data /data
ENV KRONDNS_DB=/data/krondns.db KRONDNS_ADDR=:${PORT}
VOLUME /data
EXPOSE ${PORT}
HEALTHCHECK --interval=15s --timeout=3s --start-period=10s --retries=3 CMD ["/krondns", "healthcheck"]
ENTRYPOINT ["/krondns"]
