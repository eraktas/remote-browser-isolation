/* ─── Constants ─────────────────────────────────────────── */
const REMOTE_W = 1920;
const REMOTE_H = 1080;
const MOVE_INTERVAL = 16; // ~60fps throttle for mousemove

/* ─── DOM refs ──────────────────────────────────────────── */
const video = document.getElementById("webrtcVideo");
const canvas = document.getElementById("fallback");
const ctx = canvas.getContext("2d");
const statusChip = document.getElementById("status-chip");
const statusText = document.getElementById("status-text");
const fpsChip = document.getElementById("fps-chip");
const btnBack = document.getElementById("btn-back");
const btnForward = document.getElementById("btn-forward");
const btnReload = document.getElementById("btn-reload");
const urlInput = document.getElementById("url-input");
const urlForm = document.getElementById("url-form");
const btnFullscreen = document.getElementById("btn-fullscreen");

/* ─── State ─────────────────────────────────────────────── */
let frameCount = 0;
let lastMoveTime = 0;
let pc = null;
let usingWebRTC = false;
let reconnectTimer = null;
let remoteStream = null;   // created fresh on every startWebRTC()
const iceQueue = [];
let sessionId = null;
let isKicked = false;

/* ─── WebSocket ─────────────────────────────────────────── */
const protocol = location.protocol === "https:" ? "wss://" : "ws://";
const ws = new WebSocket(`${protocol}${location.host}/ws`);
ws.binaryType = "blob";

ws.onopen = async () => {
  setStatus("Bağlandı ✓", "ok");
  await startWebRTC();
};

ws.onclose = () => setStatus("Bağlantı Kesildi", "err");
ws.onerror = () => setStatus("WebSocket Hatası", "err");

ws.onmessage = async (event) => {
  /* Binary frames → fallback canvas */
  if (event.data instanceof Blob) {
    if (!isKicked) renderFallback(event.data);
    return;
  }

  let msg;
  try { msg = JSON.parse(event.data); } catch { return; }
  if (!msg?.type) return;

  switch (msg.type) {
    case "webrtc_answer":
      if (!pc) break;
      await pc.setRemoteDescription({ type: "answer", sdp: msg.sdp });
      while (iceQueue.length) await pc.addIceCandidate(iceQueue.shift());
      break;

    case "webrtc_ice_candidate":
      if (!pc || !msg.candidate) break;
      pc.remoteDescription
        ? await pc.addIceCandidate(msg.candidate)
        : iceQueue.push(msg.candidate);
      break;

    case "webrtc_error":
      console.error("WebRTC error:", msg.error);
      setStatus(`WebRTC Hatası: ${msg.error}`, "err");
      break;

    case "clipboard_data":
      await writeTextToLocalClipboard(msg.text || "");
      break;

    case "session_assigned":
      sessionId = msg.sessionId || null;
      if (sessionId) console.info("Session assigned:", sessionId);
      break;

    case "kicked":
      isKicked = true;
      usingWebRTC = false;
      clearReconnect();
      if (pc) { try { pc.close(); } catch { } }
      
      // Siyah ekran efekti için canvas'ı tamamen siyaha boya
      ctx.fillStyle = "black";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      
      if (msg.notify) {
         showKickedOverlay(msg.reason);
      } else {
         // Sessiz kick: Sadece canvası karartır ve hiçbir yazı göstermez
         video.style.opacity = "0";
         video.style.pointerEvents = "none";
         video.srcObject = null;
         canvas.style.opacity = "1";
         canvas.style.pointerEvents = "none";
         hideAudioHint();
      }
      break;
  }
};

/* ─── WebRTC ─────────────────────────────────────────────── */
async function startWebRTC() {
  if (pc) { try { pc.close(); } catch { } }

  // Fresh stream — discard stale tracks from previous sessions.
  remoteStream = new MediaStream();
  // Clear any queued candidates from the previous attempt.
  iceQueue.length = 0;

  pc = new RTCPeerConnection({ iceServers: [{ urls: "stun:stun.l.google.com:19302" }] });

  pc.onicecandidate = ({ candidate }) => {
    if (candidate && ws.readyState === WebSocket.OPEN) {
      send({ type: "webrtc_ice_candidate", candidate: candidate.toJSON() });
    }
  };

  pc.onconnectionstatechange = () => {
    const s = pc.connectionState;
    if (s === "connected") {
      setStatus("WebRTC ✓", "ok");
      usingWebRTC = true;
      video.style.opacity = "1";
      video.style.pointerEvents = "auto";
      canvas.style.opacity = "0";
      canvas.style.pointerEvents = "none";
      clearReconnect();
    }
    if (s === "failed" || s === "closed" || s === "disconnected") {
      usingWebRTC = false;
      video.style.opacity = "0";
      video.style.pointerEvents = "none";
      if (!isKicked) {
        canvas.style.opacity = "1";
        canvas.style.pointerEvents = "auto";
        setStatus("MJPEG modunda…", "warn");
        scheduleReconnect();
      } else {
        canvas.style.opacity = "1";
        canvas.style.pointerEvents = "none";
      }
    }
  };

  pc.ontrack = ({ track }) => {
    remoteStream.addTrack(track);
    video.srcObject = remoteStream;
    // Start muted — browser autoplay policy blocks unmuted autoplay without a prior gesture.
    video.muted = true;
    video.play().catch(() => { });
    showAudioHint();

    // FPS counter
    if ("requestVideoFrameCallback" in HTMLVideoElement.prototype) {
      const cb = () => { frameCount++; video.requestVideoFrameCallback(cb); };
      video.requestVideoFrameCallback(cb);
    } else {
      (function tick() {
        if (!video.paused && !video.ended && video.readyState >= 2) frameCount++;
        requestAnimationFrame(tick);
      })();
    }
  };

  pc.addTransceiver("video", { direction: "recvonly" });
  pc.addTransceiver("audio", { direction: "recvonly" });

  const offer = await pc.createOffer();
  await pc.setLocalDescription(offer);
  send({ type: "webrtc_offer", sdp: offer.sdp });
}

/* ─── FPS Counter ───────────────────────────────────────── */
setInterval(() => {
  fpsChip.textContent = `${frameCount} FPS`;
  frameCount = 0;
}, 1000);

/* ─── Fallback canvas renderer ──────────────────────────── */
function renderFallback(blob) {
  if (usingWebRTC || isKicked) return;
  const img = new Image();
  const url = URL.createObjectURL(blob);
  img.onload = () => {
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
    URL.revokeObjectURL(url);
    frameCount++;
  };
  img.src = url;
}

/* ─── Reconnect ─────────────────────────────────────────── */
function scheduleReconnect() {
  if (reconnectTimer) return;
  reconnectTimer = setTimeout(async () => {
    reconnectTimer = null;
    if (ws.readyState === WebSocket.OPEN) await startWebRTC();
  }, 2000);
}
function clearReconnect() {
  clearTimeout(reconnectTimer);
  reconnectTimer = null;
}

/* ─── Kicked Overlay ──────────────────────────────────────── */
function showKickedOverlay(reason) {
  // Hide video and show the black canvas
  video.style.opacity = "0";
  video.style.pointerEvents = "none";
  video.srcObject = null;
  canvas.style.opacity = "1";
  canvas.style.pointerEvents = "none";
  hideAudioHint();

  let overlay = document.getElementById("kicked-overlay");
  if (!overlay) {
    overlay = document.createElement("div");
    overlay.id = "kicked-overlay";
    
    // Default styling (can be enhanced in CSS)
    Object.assign(overlay.style, {
      position: "fixed", top: "0", left: "0", width: "100vw", height: "100vh",
      display: "flex", alignItems: "center", justifyContent: "center",
      background: "#0f172a", color: "#f8fafc",
      zIndex: "9999", transition: "opacity 0.4s",
      fontFamily: "'Outfit', sans-serif"
    });
    
    const wrap = video.parentElement || document.body;
    if (getComputedStyle(wrap).position === "static") wrap.style.position = "relative";
    wrap.appendChild(overlay);
  }

  overlay.innerHTML = `
    <div class="kicked-content">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="M18.36 6.64a9 9 0 1 1-12.73 0"></path><line x1="12" y1="2" x2="12" y2="12"></line>
      </svg>
      <h2>Session Terminated</h2>
      <p>Your connection has been forcibly closed by an administrator.</p>
      ${reason ? `<div style="margin-top: 15px; padding: 10px; background: rgba(255,50,50,0.1); border-left: 3px solid #f87171; border-radius: 4px;"><p style="margin:0; font-weight: bold; color: #f87171;">Reason:</p><p style="margin: 5px 0 0 0; color: #e2e8f0; font-size: 0.95rem;">${reason}</p></div>` : ''}
    </div>
  `;
  
  overlay.style.opacity = "1";
  overlay.style.pointerEvents = "auto";
  setStatus("Kicked by Admin", "err");
}

/* ─── Status ────────────────────────────────────────────── */
function setStatus(text, state) { // state: "ok" | "err" | "warn"
  statusText.textContent = text;
  statusChip.className = state === "ok" ? "ok" : state === "err" ? "err" : "";
}

/* ─── Coordinate mapping ────────────────────────────────── */
function getCoords(e) {
  const el = usingWebRTC ? video : canvas;
  const r = el.getBoundingClientRect();
  const remoteAspect = REMOTE_W / REMOTE_H;
  const viewAspect = r.width / r.height;

  let contentW = r.width;
  let contentH = r.height;
  let offsetX = 0;
  let offsetY = 0;

  // object-fit: contain letterbox/pillarbox düzeltmesi
  if (viewAspect > remoteAspect) {
    contentW = r.height * remoteAspect;
    offsetX = (r.width - contentW) / 2;
  } else if (viewAspect < remoteAspect) {
    contentH = r.width / remoteAspect;
    offsetY = (r.height - contentH) / 2;
  }

  const scaleX = REMOTE_W / contentW;
  const scaleY = REMOTE_H / contentH;
  return {
    x: clamp((e.clientX - r.left - offsetX) * scaleX, 0, REMOTE_W - 1),
    y: clamp((e.clientY - r.top - offsetY) * scaleY, 0, REMOTE_H - 1),
  };
}

/* ─── Input dispatch ────────────────────────────────────── */
function send(data) {
  if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(data));
}

function bindInput(el) {
  el.addEventListener("mousemove", (e) => {
    const now = Date.now();
    if (now - lastMoveTime < MOVE_INTERVAL) return;
    lastMoveTime = now;
    const { x, y } = getCoords(e);
    send({ type: "mousemove", x, y, buttons: Number(e.buttons || 0) });
  });

  el.addEventListener("mousedown", (e) => {
    e.preventDefault();
    el.focus();
    const { x, y } = getCoords(e);
    const button = mouseButtonName(e.button);
    send({ type: "mousedown", x, y, button, buttons: Number(e.buttons || mouseButtonMask(e.button)) });
  });

  el.addEventListener("mouseup", (e) => {
    e.preventDefault();
    const { x, y } = getCoords(e);
    const button = mouseButtonName(e.button);
    send({ type: "mouseup", x, y, button, buttons: Number(e.buttons || 0) });
  });

  el.addEventListener("wheel", (e) => {
    e.preventDefault();
    const { x, y } = getCoords(e);
    send({ type: "scroll", x, y, deltaX: e.deltaX, deltaY: e.deltaY });
  }, { passive: false });

  el.addEventListener("keydown", (e) => {
    if (isCopyShortcut(e)) {
      e.preventDefault();
      send({ type: "clipboard_copy_request" });
      return;
    }

    if (isPasteShortcut(e)) {
      // Paste event'i clipboardData ile daha güvenilir çalışır.
      // Burada key event'i remote'a forward etmiyoruz, sadece paste event'i bekliyoruz.
      return;
    }

    // F11 → local fullscreen, don't forward
    if (e.key === "F11") { e.preventDefault(); toggleFullscreen(); return; }
    // F5 → reload remote page
    if (e.key === "F5") { e.preventDefault(); send({ type: "navigate_reload" }); return; }
    // Alt+← / Alt+→ → back / forward
    if (e.altKey && e.key === "ArrowLeft") { e.preventDefault(); send({ type: "navigate_back" }); return; }
    if (e.altKey && e.key === "ArrowRight") { e.preventDefault(); send({ type: "navigate_forward" }); return; }
    e.preventDefault();
    send({ type: "keydown", key: e.key, code: e.code });
  });

  el.addEventListener("keyup", (e) => {
    if ((e.ctrlKey || e.metaKey) && isClipboardKey(e.key)) {
      e.preventDefault();
      return;
    }
    e.preventDefault();
    send({ type: "keyup", key: e.key, code: e.code });
  });

  el.addEventListener("paste", (e) => {
    e.preventDefault();
    const text = e.clipboardData?.getData("text/plain") || "";
    if (!text) return;
    send({ type: "clipboard_paste", text });
  });

  el.addEventListener("contextmenu", (e) => e.preventDefault());
}

bindInput(video);
bindInput(canvas);

video.addEventListener("click", () => {
  video.focus();
  video.muted = false;
  video.volume = 1.0;
  video.play().catch(() => { });
  hideAudioHint();
});
canvas.addEventListener("click", () => canvas.focus());

// Initial visibility
video.style.opacity = "0";
video.style.pointerEvents = "none";
canvas.style.opacity = "1";
canvas.style.pointerEvents = "auto";
canvas.focus();

/* ─── Navigation Bar ─────────────────────────────────────── */
btnBack.addEventListener("click", () => send({ type: "navigate_back" }));
btnForward.addEventListener("click", () => send({ type: "navigate_forward" }));
btnReload.addEventListener("click", () => send({ type: "navigate_reload" }));

urlForm.addEventListener("submit", (e) => {
  e.preventDefault();
  navigateTo(urlInput.value.trim());
});

function navigateTo(raw) {
  if (!raw) return;
  // Add protocol if missing
  let url = raw;
  if (!/^[a-zA-Z][a-zA-Z\d+\-.]*:\/\//.test(url)) {
    // Looks like a search query or bare domain
    if (/^[\w-]+(\.\w+)+(\/.*)?$/.test(url)) {
      url = "https://" + url;
    } else {
      url = "https://www.google.com/search?q=" + encodeURIComponent(url);
    }
  }
  urlInput.value = url;
  send({ type: "navigate", url });
}

/* ─── Fullscreen ────────────────────────────────────────── */
btnFullscreen.addEventListener("click", toggleFullscreen);

function toggleFullscreen() {
  if (!document.fullscreenElement) {
    document.documentElement.requestFullscreen().catch(console.error);
  } else {
    document.exitFullscreen().catch(console.error);
  }
}

document.addEventListener("fullscreenchange", () => {
  const fsIcon = btnFullscreen.querySelector("svg");
  if (document.fullscreenElement) {
    // Minimize icon when in fullscreen
    fsIcon.innerHTML = `<polyline points="4 14 10 14 10 20"/><polyline points="20 10 14 10 14 4"/><line x1="10" y1="14" x2="3" y2="21"/><line x1="21" y1="3" x2="14" y2="10"/>`;
  } else {
    // Expand icon
    fsIcon.innerHTML = `<polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/>`;
  }
});

/* ─── Reload button spin animation ─────────────────────── */
btnReload.addEventListener("click", () => {
  btnReload.style.transform = "rotate(360deg)";
  btnReload.style.transition = "transform 0.4s ease";
  setTimeout(() => {
    btnReload.style.transform = "";
    btnReload.style.transition = "";
  }, 450);
});

/* ─── Audio hint overlay ────────────────────────────────── */
function showAudioHint() {
  let hint = document.getElementById("audio-hint");
  if (!hint) {
    hint = document.createElement("div");
    hint.id = "audio-hint";
    hint.textContent = "🔊 Click to enable audio";
    Object.assign(hint.style, {
      position: "absolute", inset: "0", display: "flex",
      alignItems: "center", justifyContent: "center",
      background: "rgba(0,0,0,0.55)", color: "#fff",
      fontSize: "1.2rem", fontWeight: "600", letterSpacing: ".03em",
      cursor: "pointer", zIndex: "20", transition: "opacity .3s",
      pointerEvents: "auto",
    });
    hint.addEventListener("click", () => {
      video.muted = false;
      video.volume = 1.0;
      video.play().catch(() => { });
      hideAudioHint();
    });
    const wrap = video.parentElement || document.body;
    if (getComputedStyle(wrap).position === "static") wrap.style.position = "relative";
    wrap.appendChild(hint);
  }
  hint.style.opacity = "1";
  hint.style.pointerEvents = "auto";
}
function hideAudioHint() {
  const hint = document.getElementById("audio-hint");
  if (!hint) return;
  hint.style.opacity = "0";
  hint.style.pointerEvents = "none";
}

/* ─── Utility ───────────────────────────────────────────── */
function clamp(v, min, max) { return Math.max(min, Math.min(max, v)); }

function mouseButtonName(buttonIndex) {
  if (buttonIndex === 0) return "left";
  if (buttonIndex === 2) return "right";
  if (buttonIndex === 1) return "middle";
  return "middle";
}

function mouseButtonMask(buttonIndex) {
  if (buttonIndex === 0) return 1; // left
  if (buttonIndex === 2) return 2; // right
  if (buttonIndex === 1) return 4; // middle
  return 0;
}

function isClipboardKey(key) {
  const lower = String(key || "").toLowerCase();
  return lower === "c" || lower === "v";
}

function isCopyShortcut(e) {
  return (e.ctrlKey || e.metaKey) && !e.altKey && isClipboardKey(e.key) && String(e.key).toLowerCase() === "c";
}

function isPasteShortcut(e) {
  return (e.ctrlKey || e.metaKey) && !e.altKey && isClipboardKey(e.key) && String(e.key).toLowerCase() === "v";
}

async function writeTextToLocalClipboard(text) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return;
    }
    fallbackCopyText(text);
  } catch (err) {
    console.warn("Local clipboard write failed, trying fallback:", err);
    fallbackCopyText(text);
  }
}

function fallbackCopyText(text) {
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.position = "fixed";
  ta.style.top = "-9999px";
  ta.style.left = "-9999px";
  document.body.appendChild(ta);
  ta.focus();
  ta.select();
  try {
    document.execCommand("copy");
  } catch (err) {
    console.warn("Fallback copy failed:", err);
  } finally {
    document.body.removeChild(ta);
  }
}
