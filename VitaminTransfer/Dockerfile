# Build the static site, build the Go server, ship both in a tiny non-root image.
FROM alpine:3.20 AS web
ARG HUGO_VERSION=0.171.0
ARG TARGETARCH=amd64
RUN apk add --no-cache curl tar \
 && curl -fsSL "https://github.com/gohugoio/hugo/releases/download/v${HUGO_VERSION}/hugo_${HUGO_VERSION}_linux-${TARGETARCH}.tar.gz" | tar -xz -C /usr/local/bin hugo
WORKDIR /src/web
COPY web/ .
RUN hugo --minify

FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && mkdir /data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
COPY --from=web /src/web/public /web/public
COPY --from=build --chown=65532:65532 /data /data
ENV STATIC_DIR=/web/public DATA_DIR=/data PORT=8080
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/server"]
