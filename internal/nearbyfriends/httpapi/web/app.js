"use strict";

// UI for the Chapter 2 API, served from the same origin; see
// internal/nearbyfriends/httpapi for the wire format. Friend positions arrive
// over the SSE stream; distance and the radius cut-off are computed here,
// client-side — the stream itself is deliberately unfiltered.

const DEFAULT_CENTER = [-6.1754, 106.8272]; // Monas, middle of the seed data
const SIM_INTERVAL_MS = 2000;
const SIM_STEP_DEG = 0.002; // ~200 m per tick

// --- Map -------------------------------------------------------------------

const map = L.map("map").setView(DEFAULT_CENTER, 12);
L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
  maxZoom: 19,
  attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
}).addTo(map);

const myMarker = L.marker(DEFAULT_CENTER, { draggable: true, zIndexOffset: 1000 })
  .bindTooltip("You — drag me")
  .addTo(map);
const circle = L.circle(DEFAULT_CENTER, {
  radius: 8000,
  color: "#2563eb",
  weight: 1.5,
  fillOpacity: 0.08,
}).addTo(map);
const friendsLayer = L.layerGroup().addTo(map);

// --- DOM handles -----------------------------------------------------------

const $ = (id) => document.getElementById(id);
const userPicker = $("user-picker");
const radiusInput = $("radius");
const radiusLabel = $("radius-label");
const simToggle = $("sim-toggle");
const connState = $("conn-state");
const friendsTitle = $("friends-title");
const friendsList = $("friends-list");
const statusBar = $("status");
const statusText = $("status-text");

// --- State -----------------------------------------------------------------

let roster = new Map(); // id -> {name, friendIds}
let me = null;
let es = null; // current EventSource
const lastSeen = new Map(); // friend id -> {lat, lng, at: Date}
const friendMarkers = new Map(); // friend id -> L.circleMarker
let simTimer = null;
const simPos = new Map(); // simulated user id -> {lat, lng}
let snapshotTimer;

// --- Helpers ---------------------------------------------------------------

async function api(path, opts) {
  const res = await fetch(path, opts);
  if (res.status === 204) return null;
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || res.status + " " + res.statusText);
  return body;
}

// distMeters mirrors geo.DistanceMeters (haversine) for display only.
function distMeters(aLat, aLng, bLat, bLng) {
  const R = 6371000;
  const rad = (d) => (d * Math.PI) / 180;
  const dLat = rad(bLat - aLat);
  const dLng = rad(bLng - aLng);
  const h =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(rad(aLat)) * Math.cos(rad(bLat)) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

function fmtDistance(m) {
  return m < 1000 ? Math.round(m) + " m" : (m / 1000).toFixed(1) + " km";
}

function fmtAgo(at) {
  const s = Math.max(0, Math.round((Date.now() - at.getTime()) / 1000));
  if (s < 60) return s + "s ago";
  return Math.round(s / 60) + "m ago";
}

function setStatus(msg) {
  statusBar.hidden = !msg;
  statusText.textContent = msg || "";
}

function setConn(state) {
  // state: "live" | "reconnecting" | "off"
  connState.className = state;
  connState.textContent = state === "reconnecting" ? "reconnecting…" : state;
}

function putLocation(id, lat, lng) {
  // The API rejects unknown fields, so send exactly the locationRequest shape.
  return api("/v1/users/" + id + "/location", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ latitude: lat, longitude: lng }),
  });
}

// --- Snapshot + stream -----------------------------------------------------

async function refreshSnapshot() {
  if (!me) return;
  const data = await api(
    "/v1/users/" + me + "/nearby-friends?radius=" + radiusInput.value
  );
  // Merge, don't clear: the stream may know about friends beyond the radius
  // that the snapshot (by design) leaves out.
  for (const f of data.friends || []) {
    lastSeen.set(f.id, { lat: f.latitude, lng: f.longitude, at: new Date(f.updated_at) });
  }
  return data;
}

function openStream(id) {
  es = new EventSource("/v1/users/" + id + "/stream");

  es.addEventListener("location", (e) => {
    let u;
    try {
      u = JSON.parse(e.data);
    } catch {
      return;
    }
    lastSeen.set(u.user_id, {
      lat: u.latitude,
      lng: u.longitude,
      at: new Date(u.updated_at),
    });
    renderFriends();
  });

  // Fires on first connect and every auto-reconnect (e.g. after the hub
  // dropped us for falling behind): re-sync from a fresh snapshot.
  es.onopen = async () => {
    if (id !== me) return;
    setConn("live");
    try {
      await refreshSnapshot();
      renderFriends();
      setStatus(null);
    } catch (err) {
      setStatus("Snapshot failed: " + err.message);
    }
  };

  es.onerror = () => {
    if (id === me) setConn("reconnecting"); // EventSource retries on its own
  };
}

async function selectUser(id) {
  if (es) es.close();
  me = id;
  lastSeen.clear();
  friendsLayer.clearLayers();
  friendMarkers.clear();
  setConn("off");

  try {
    const data = await refreshSnapshot();
    if (data.self) {
      myMarker.setLatLng([data.self.latitude, data.self.longitude]);
    } else {
      // Never reported (or expired): take the default spot and go online.
      myMarker.setLatLng(DEFAULT_CENTER);
      await putLocation(me, DEFAULT_CENTER[0], DEFAULT_CENTER[1]);
    }
    circle.setLatLng(myMarker.getLatLng());
    map.panTo(myMarker.getLatLng());
    renderFriends();
    setStatus(null);
  } catch (err) {
    setStatus("Load failed: " + err.message);
  }
  openStream(id);
}

// --- Rendering -------------------------------------------------------------

function renderFriends() {
  const my = myMarker.getLatLng();
  const radius = Number(radiusInput.value);
  const mine = roster.get(me);
  const friendIds = mine ? mine.friendIds : [];
  friendsTitle.textContent = "Friends (" + friendIds.length + ")";
  friendsList.replaceChildren();

  for (const fid of friendIds) {
    const seen = lastSeen.get(fid);
    const name = roster.has(fid) ? roster.get(fid).name : fid;

    const li = document.createElement("li");
    const nameDiv = document.createElement("div");
    nameDiv.className = "r-name";
    nameDiv.textContent = name;
    const meta = document.createElement("div");
    meta.className = "r-meta";
    li.append(nameDiv, meta);

    if (!seen) {
      li.classList.add("offline");
      meta.textContent = "offline — no location yet";
      friendsList.appendChild(li);
      continue;
    }

    const d = distMeters(my.lat, my.lng, seen.lat, seen.lng);
    const inRange = d <= radius;
    meta.textContent = fmtDistance(d) + " · " + fmtAgo(seen.at);
    if (!inRange) li.classList.add("out-of-range");

    let marker = friendMarkers.get(fid);
    if (!marker) {
      marker = L.circleMarker([seen.lat, seen.lng], { radius: 8, weight: 2 })
        .bindTooltip(name, { permanent: true, direction: "top", offset: [0, -8] })
        .addTo(friendsLayer);
      friendMarkers.set(fid, marker);
    }
    marker.setLatLng([seen.lat, seen.lng]);
    marker.setStyle(
      inRange
        ? { color: "#2563eb", fillColor: "#2563eb", fillOpacity: 0.85 }
        : { color: "#9ca3af", fillColor: "#9ca3af", fillOpacity: 0.5 }
    );

    li.addEventListener("click", () => map.panTo([seen.lat, seen.lng]));
    friendsList.appendChild(li);
  }
}

// --- Moving myself ---------------------------------------------------------

async function moveMe(latlng) {
  myMarker.setLatLng(latlng);
  circle.setLatLng(latlng);
  renderFriends(); // distances change even before the server hears about it
  try {
    await putLocation(me, latlng.lat, latlng.lng);
    setStatus(null);
  } catch (err) {
    setStatus("Update failed: " + err.message);
  }
}

map.on("click", (e) => moveMe(e.latlng));
myMarker.on("dragend", () => moveMe(myMarker.getLatLng()));

// --- Radius ----------------------------------------------------------------

radiusInput.addEventListener("input", () => {
  const r = Number(radiusInput.value);
  circle.setRadius(r);
  radiusLabel.textContent = fmtDistance(r);
  renderFriends();
  clearTimeout(snapshotTimer);
  snapshotTimer = setTimeout(async () => {
    try {
      await refreshSnapshot();
      renderFriends();
    } catch {
      /* transient; the stream keeps the map fresh */
    }
  }, 200);
});

// --- Simulator -------------------------------------------------------------

// The simulator is just another API client: it PUTs locations for every user
// except "you" through the public endpoint. Non-friends' updates succeed but
// never reach your stream — which is the product behaving correctly.
function simTick() {
  for (const [id] of roster) {
    if (id === me) continue;
    let pos = simPos.get(id);
    if (!pos) {
      const seen = lastSeen.get(id);
      pos = seen
        ? { lat: seen.lat, lng: seen.lng }
        : {
            lat: DEFAULT_CENTER[0] + (Math.random() - 0.5) * 0.05,
            lng: DEFAULT_CENTER[1] + (Math.random() - 0.5) * 0.05,
          };
    }
    pos = {
      lat: pos.lat + (Math.random() - 0.5) * 2 * SIM_STEP_DEG,
      lng: pos.lng + (Math.random() - 0.5) * 2 * SIM_STEP_DEG,
    };
    simPos.set(id, pos);
    putLocation(id, pos.lat, pos.lng).catch(() => {
      /* keep walking; transient errors surface via the status bar elsewhere */
    });
  }
}

simToggle.addEventListener("click", () => {
  if (simTimer) {
    clearInterval(simTimer);
    simTimer = null;
    simToggle.textContent = "▶ Simulate friends";
    simToggle.classList.remove("active");
    return;
  }
  simTick();
  simTimer = setInterval(simTick, SIM_INTERVAL_MS);
  simToggle.textContent = "■ Stop simulating";
  simToggle.classList.add("active");
});

// --- Wiring ----------------------------------------------------------------

userPicker.addEventListener("change", () => selectUser(userPicker.value));
$("status-close").addEventListener("click", () => setStatus(null));

// Refresh "Xs ago" labels (and offline dimming) even when nothing moves.
setInterval(() => {
  if (me) renderFriends();
}, 5000);

// Initial load: roster, then act as the first user.
(async function init() {
  radiusLabel.textContent = fmtDistance(Number(radiusInput.value));
  try {
    const data = await api("/v1/users");
    for (const u of data.users || []) {
      roster.set(u.id, { name: u.name, friendIds: u.friend_ids || [] });
      const opt = document.createElement("option");
      opt.value = u.id;
      opt.textContent = u.name;
      userPicker.appendChild(opt);
    }
    if (roster.size > 0) {
      userPicker.value = data.users[0].id;
      await selectUser(data.users[0].id);
    } else {
      setStatus("No users seeded.");
    }
  } catch (err) {
    setStatus("Load failed: " + err.message);
  }
})();
