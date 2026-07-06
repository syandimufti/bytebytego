"use strict";

// UI for the Chapter 1 API, served from the same origin; see internal/httpapi
// for the wire format.

const DEFAULT_CENTER = [37.788, -122.4075]; // Union Square, middle of the seed data

// --- Map -------------------------------------------------------------------

const map = L.map("map").setView(DEFAULT_CENTER, 13);
L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
  maxZoom: 19,
  attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
}).addTo(map);

const center = L.marker(DEFAULT_CENTER, { draggable: true, zIndexOffset: 1000 })
  .bindTooltip("Search center — drag me")
  .addTo(map);
const circle = L.circle(DEFAULT_CENTER, {
  radius: 2000,
  color: "#2563eb",
  weight: 1.5,
  fillOpacity: 0.08,
}).addTo(map);
const resultsLayer = L.layerGroup().addTo(map);

// --- DOM handles -----------------------------------------------------------

const $ = (id) => document.getElementById(id);
const radiusInput = $("radius");
const radiusLabel = $("radius-label");
const limitInput = $("limit");
const addToggle = $("add-toggle");
const formPanel = $("form-panel");
const formTitle = $("form-title");
const bizForm = $("biz-form");
const resultsTitle = $("results-title");
const resultsList = $("results-list");
const statusBar = $("status");
const statusText = $("status-text");

const fields = {
  id: $("f-id"),
  name: $("f-name"),
  address: $("f-address"),
  city: $("f-city"),
  state: $("f-state"),
  country: $("f-country"),
  latitude: $("f-lat"),
  longitude: $("f-lng"),
};

let addMode = false;
let searchTimer;

// --- Helpers ---------------------------------------------------------------

async function api(path, opts) {
  const res = await fetch(path, opts);
  if (res.status === 204) return null;
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || res.status + " " + res.statusText);
  return body;
}

function fmtDistance(m) {
  return m < 1000 ? Math.round(m) + " m" : (m / 1000).toFixed(1) + " km";
}

function setStatus(msg) {
  statusBar.hidden = !msg;
  statusText.textContent = msg || "";
}

// --- Search ----------------------------------------------------------------

async function search() {
  const { lat, lng } = center.getLatLng();
  const params = new URLSearchParams({
    latitude: lat,
    longitude: lng,
    radius: radiusInput.value,
  });
  const limit = parseInt(limitInput.value, 10);
  if (limit > 0) params.set("limit", limit);

  try {
    const data = await api("/v1/search/nearby?" + params);
    renderResults(data.businesses || []);
    setStatus(null);
  } catch (err) {
    setStatus("Search failed: " + err.message);
  }
}

function renderResults(businesses) {
  resultsLayer.clearLayers();
  resultsList.replaceChildren();
  resultsTitle.textContent = "Results (" + businesses.length + ")";

  for (const b of businesses) {
    const marker = L.marker([b.latitude, b.longitude])
      .bindPopup(() => popupContent(b))
      .addTo(resultsLayer);

    const li = document.createElement("li");
    const name = document.createElement("div");
    name.className = "r-name";
    name.textContent = b.name;
    const meta = document.createElement("div");
    meta.className = "r-meta";
    meta.textContent = [b.city, fmtDistance(b.distance_meters)].filter(Boolean).join(" · ");
    li.append(name, meta);
    li.addEventListener("click", () => {
      map.panTo([b.latitude, b.longitude]);
      marker.openPopup();
    });
    resultsList.appendChild(li);
  }
}

// popupContent builds the marker popup as DOM nodes (textContent everywhere)
// so business names can never inject HTML.
function popupContent(b) {
  const div = document.createElement("div");
  div.className = "popup";

  const title = document.createElement("strong");
  title.textContent = b.name;
  div.appendChild(title);

  const addr = [b.address, b.city, b.state, b.country].filter(Boolean).join(", ");
  if (addr) {
    const line = document.createElement("div");
    line.textContent = addr;
    div.appendChild(line);
  }

  const meta = document.createElement("div");
  meta.className = "r-meta";
  meta.textContent = fmtDistance(b.distance_meters) + " away · id " + b.id;
  div.appendChild(meta);

  const actions = document.createElement("div");
  actions.className = "popup-actions";
  const edit = document.createElement("button");
  edit.type = "button";
  edit.textContent = "Edit";
  edit.addEventListener("click", () => openForm(b));
  const del = document.createElement("button");
  del.type = "button";
  del.textContent = "Delete";
  del.addEventListener("click", () => deleteBusiness(b));
  actions.append(edit, del);
  div.appendChild(actions);

  return div;
}

// --- Create / edit / delete -------------------------------------------------

function openForm(b, latlng) {
  formPanel.hidden = false;
  formTitle.textContent = b ? "Edit " + b.name : "New business";
  fields.id.value = b ? b.id : "";
  fields.name.value = b ? b.name : "";
  fields.address.value = (b && b.address) || "";
  fields.city.value = (b && b.city) || "";
  fields.state.value = (b && b.state) || "";
  fields.country.value = (b && b.country) || "";
  fields.latitude.value = b ? b.latitude : latlng.lat.toFixed(6);
  fields.longitude.value = b ? b.longitude : latlng.lng.toFixed(6);
  map.closePopup();
  fields.name.focus();
}

function closeForm() {
  formPanel.hidden = true;
  bizForm.reset();
}

bizForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  const id = fields.id.value;
  // The API rejects unknown fields, so send exactly the businessRequest shape.
  const body = JSON.stringify({
    name: fields.name.value.trim(),
    address: fields.address.value.trim(),
    city: fields.city.value.trim(),
    state: fields.state.value.trim(),
    country: fields.country.value.trim(),
    latitude: parseFloat(fields.latitude.value),
    longitude: parseFloat(fields.longitude.value),
  });
  try {
    await api(id ? "/v1/businesses/" + id : "/v1/businesses", {
      method: id ? "PUT" : "POST",
      headers: { "Content-Type": "application/json" },
      body,
    });
    closeForm();
    setStatus(null);
    search();
  } catch (err) {
    setStatus("Save failed: " + err.message);
  }
});

$("f-cancel").addEventListener("click", closeForm);

async function deleteBusiness(b) {
  if (!confirm('Delete "' + b.name + '"?')) return;
  try {
    await api("/v1/businesses/" + b.id, { method: "DELETE" });
    map.closePopup();
    setStatus(null);
    search();
  } catch (err) {
    setStatus("Delete failed: " + err.message);
  }
}

// --- Interactions ------------------------------------------------------------

map.on("click", (e) => {
  if (addMode) {
    setAddMode(false);
    openForm(null, e.latlng);
    return;
  }
  moveCenter(e.latlng);
});

center.on("dragend", () => moveCenter(center.getLatLng()));

function moveCenter(latlng) {
  center.setLatLng(latlng);
  circle.setLatLng(latlng);
  search();
}

radiusInput.addEventListener("input", () => {
  const r = Number(radiusInput.value);
  circle.setRadius(r);
  radiusLabel.textContent = fmtDistance(r);
  clearTimeout(searchTimer);
  searchTimer = setTimeout(search, 200);
});

limitInput.addEventListener("change", search);

function setAddMode(on) {
  addMode = on;
  addToggle.textContent = on ? "Click the map to place it (cancel)" : "＋ Add business";
  addToggle.classList.toggle("active", on);
  map.getContainer().classList.toggle("crosshair", on);
}

addToggle.addEventListener("click", () => setAddMode(!addMode));

$("status-close").addEventListener("click", () => setStatus(null));

// Initial load.
radiusLabel.textContent = fmtDistance(Number(radiusInput.value));
search();
