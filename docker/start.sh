#!/usr/bin/env bash
set -euo pipefail

# Prepare PulseAudio runtime directory (needed for pactl/pulseaudio inside the Go server)
PULSE_RUNTIME_DIR="${PULSE_RUNTIME_DIR:-/tmp/pulse-runtime}"
mkdir -p "${PULSE_RUNTIME_DIR}"
chmod 700 "${PULSE_RUNTIME_DIR}"
export XDG_RUNTIME_DIR="${PULSE_RUNTIME_DIR}"

PULSE_SOCKET="${PULSE_SOCKET:-/tmp/pulse-socket}"
export PULSE_SERVER="unix:${PULSE_SOCKET}"

echo "[start] Launching PulseAudio daemon"
pulseaudio --daemonize=no --exit-idle-time=-1 --realtime=false \
  --load="module-native-protocol-unix socket=${PULSE_SOCKET}" \
  >/tmp/pulseaudio.log 2>&1 &
PULSE_PID=$!

for _ in $(seq 1 40); do
  if pactl info >/dev/null 2>&1; then
    break
  fi
  sleep 0.25
done

if ! pactl info >/dev/null 2>&1; then
  echo "[error] PulseAudio did not come up. Log:"
  cat /tmp/pulseaudio.log || true
  exit 1
fi

echo "[start] Starting Go server (Browser Isolation isolated-session mode)"
exec /app/server
