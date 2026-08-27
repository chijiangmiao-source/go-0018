const health = document.querySelector("#health");
const eventsNode = document.querySelector("#events");
const detail = document.querySelector("#detail");
const result = document.querySelector("#action-result");

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options
  });
  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.code + ": " + payload.message);
  }
  return payload;
}

async function checkHealth() {
  try {
    const value = await api("/health/ready");
    health.textContent = value.status.toUpperCase() + " · " + value.algorithm_version;
    health.classList.add("ready");
  } catch (error) {
    health.textContent = String(error);
    health.classList.remove("ready");
  }
}

async function loadEvents() {
  try {
    const payload = await api("/api/v1/events?limit=50");
    eventsNode.replaceChildren();
    if (payload.events.length === 0) {
      eventsNode.textContent = "尚无持久化事件。";
      return;
    }
    for (const event of payload.events) {
      const button = document.createElement("button");
      button.className = "event";
      button.innerHTML = "<span>" + event.event_id + "<small>" +
        event.primary_satellite_id + " ↔ " + event.secondary_satellite_id +
        "</small></span><span class='state'>" + event.state + "<small>v" +
        event.version + " / R" + event.round_no + "</small></span>";
      button.addEventListener("click", () => loadDetail(event));
      eventsNode.append(button);
    }
  } catch (error) {
    eventsNode.textContent = String(error);
  }
}

async function optional(path) {
  try {
    return await api(path);
  } catch (error) {
    return { unavailable: String(error) };
  }
}

async function loadDetail(event) {
  const base = "/api/v1/events/" + encodeURIComponent(event.event_id);
  const values = await Promise.all([
    api(base),
    optional(base + "/freeze-rounds/" + event.round_no),
    optional(base + "/decision"),
    optional(base + "/authorization"),
    optional(base + "/audit")
  ]);
  detail.textContent = JSON.stringify({
    event: values[0],
    frozen_round: values[1],
    decision: values[2],
    authorization: values[3],
    audit: values[4]
  }, null, 2);
}

document.querySelector("#refresh").addEventListener("click", loadEvents);
document.querySelector("#create-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = new FormData(event.currentTarget);
  const now = BigInt(Date.now()) * 1000000n;
  const seconds = (name) => BigInt(String(form.get(name))) * 1000000000n;
  const payload = {
    event_id: form.get("event_id"),
    primary_satellite_id: form.get("primary_satellite_id"),
    secondary_satellite_id: form.get("secondary_satellite_id"),
    collect_from_ns: Number(now + seconds("collect_delay")),
    decision_deadline_ns: Number(now + seconds("deadline_delay")),
    uplink_end_ns: Number(now + seconds("uplink_delay")),
    forecast_max_age_ns: Number(seconds("forecast_age")),
    authorization_threshold_ppb: Number(form.get("threshold")),
    max_reevaluations: 3
  };
  try {
    const created = await api("/api/v1/events", { method: "POST", body: JSON.stringify(payload) });
    result.textContent = JSON.stringify(created, null, 2);
    await loadEvents();
  } catch (error) {
    result.textContent = String(error);
  }
});

await Promise.all([checkHealth(), loadEvents()]);
setInterval(checkHealth, 10000);

