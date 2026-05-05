FROM golang:1.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags pion -o /out/server ./cmd/server

FROM debian:bookworm-slim

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
  chromium \
  xvfb \
  x11-utils \
  ca-certificates \
  gstreamer1.0-tools \
  gstreamer1.0-plugins-base \
  gstreamer1.0-plugins-good \
  gstreamer1.0-plugins-ugly \
  gstreamer1.0-x \
  gstreamer1.0-pulseaudio \
  pulseaudio \
  pulseaudio-utils \
  && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=builder /out/server /app/server
COPY frontend /app/frontend
COPY docker/start.sh /app/start.sh

RUN chmod +x /app/start.sh

EXPOSE 8080
EXPOSE 50000-50100/udp

ENTRYPOINT ["/app/start.sh"]
