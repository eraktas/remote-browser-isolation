# Remote Browser Isolation (Go)

A Go-based Remote Browser Isolation system built as a systems engineering project.

## Goal
Provide a remote, isolated Chromium browser instance streamed to users with
real-time input forwarding.

## High-Level Architecture
- Chromium controlled via Chrome DevTools Protocol (CDP)
- Video streamed via WebSocket (MVP) → WebRTC (production)
- Input forwarded from browser to server
- Containerized runtime with Xvfb and GStreamer

## Team Roles
- **Person A:** Browser control, CDP, media pipeline, container runtime
- **Person B:** WebSocket/WebRTC, frontend client, session management

> Roles are strictly separated by package boundaries and interfaces.

## Docker + Xvfb (DISPLAY=:99)
`docker/start.sh` starts `Xvfb` on `:99`, exports `DISPLAY=:99`, then verifies Chromium can launch before starting the Go server.

```bash
docker build -t rbi:local -f docker/Dockerfile .
docker run --rm -p 8080:8080 -p 50000:50000/udp \
  -e WEBRTC_ICE_PORT_MIN=50000 -e WEBRTC_ICE_PORT_MAX=50000 \
  -e ENABLE_GSTREAMER_RTP=1 \
  rbi:local
```

Expected startup logs include:
- `DISPLAY=:99`
- `Chromium launch verification passed`

## GStreamer Pipeline (ximagesrc -> VP8/H264 -> appsink/RTP)
`internal/stream/gstreamer.go` now provides a configurable pipeline builder for:
- `ximagesrc` capture from `DISPLAY=:99`
- `vp8enc` or `x264enc`
- output to `appsink` or RTP (`udpsink`)

Example RTP (VP8):
```bash
gst-launch-1.0 -e \
  ximagesrc display-name=:99 use-damage=0 show-pointer=true ! \
  video/x-raw,width=1280,height=720,framerate=30/1 ! videoconvert ! queue ! \
  vp8enc deadline=1 cpu-used=4 target-bitrate=2500000 ! \
  rtpvp8pay pt=96 ! udpsink host=127.0.0.1 port=5004 sync=false async=false
```

Example AppSink (H264):
```bash
gst-launch-1.0 -e \
  ximagesrc display-name=:99 use-damage=0 show-pointer=true ! \
  video/x-raw,width=1280,height=720,framerate=30/1 ! videoconvert ! queue ! \
  x264enc tune=zerolatency speed-preset=ultrafast bitrate=2500 key-int-max=30 ! \
  appsink name=encoded_sink emit-signals=true sync=false drop=true max-buffers=2
```

## WebRTC Signaling (WebSocket)
WebRTC signaling now runs on `/ws` with JSON messages:
- Client -> Server: `webrtc_offer` (`sdp`), `webrtc_ice_candidate` (`candidate`)
- Server -> Client: `webrtc_answer` (`sdp`), `webrtc_ice_candidate` (`candidate`)

To stream RTP into Pion, build with the `pion` tag:
```bash
ENABLE_GSTREAMER_RTP=1 WEBRTC_RTP_PORT=5004 go run -tags pion ./cmd/server
```

For audio (e.g. YouTube), container startup configures PulseAudio null sink and captures from `browser_output.monitor` by default.
