// orch desktop: the window's own page. The Projects view is the portfolio
// dashboard (same origin, served by the app); Conversation talks to the Go
// ChatService through Wails' runtime. Agent output is shown with
// textContent only: it is untrusted text, never HTML.
import { Call, Events } from "/wails/runtime.js";

const svc = (name) => (...args) => Call.ByName(`main.${name}`, ...args);
const chat = {
  agents: svc("ChatService.Agents"),
  open: svc("ChatService.Open"),
  send: svc("ChatService.Send"),
  answer: svc("ChatService.Answer"),
  setOption: svc("ChatService.SetOption"),
  cancel: svc("ChatService.Cancel"),
  close: svc("ChatService.Close"),
};
const projects = { status: svc("Projects.Status"), set: svc("Projects.SetPattern") };

const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
};

// ---- views
function show(view) {
  document.querySelectorAll(".view").forEach((v) => v.classList.toggle("active", v.id === view));
  document.querySelectorAll("nav button").forEach((b) => b.classList.toggle("active", b.dataset.view === view));
  if (view === "chat") loadProjects();
  if (view === "setup") loadSetup();
}
document.querySelectorAll("nav button").forEach((b) => b.addEventListener("click", () => show(b.dataset.view)));
if (location.hash === "#setup") show("setup");

// ---- setup
async function loadSetup() {
  const st = await projects.status();
  $("pattern").value = st.pattern || "";
  $("setup-msg").textContent = st.error ? `Not loaded: ${st.error}` : st.pattern ? "Loaded." : "";
}
$("setup-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  try {
    await projects.set($("pattern").value);
    $("setup-msg").textContent = "Saved.";
    $("dashboard").src = "/";
    show("projects");
  } catch (err) {
    $("setup-msg").textContent = String(err.message || err);
  }
});

// ---- conversation
let session = null; // {id, agent, options}
let busy = false;
let current = null; // the agent's message being streamed
const tools = new Map(); // toolCallId -> element
const cards = new Map(); // permission id -> element

async function loadProjects() {
  const sel = $("project");
  if (sel.options.length) return;
  try {
    const res = await fetch("/api/portfolio");
    const body = await res.json();
    for (const p of body.projects || []) {
      const o = el("option", "", p.project_name || p.project_id);
      o.value = p.root;
      sel.append(o);
    }
    if (sel.value) loadAgents();
  } catch {
    sel.append(el("option", "", "No projects: open Setup"));
  }
}
$("project").addEventListener("change", loadAgents);

async function loadAgents() {
  const list = $("agents");
  list.replaceChildren();
  try {
    for (const id of await chat.agents($("project").value)) list.append(Object.assign(el("option"), { value: id }));
  } catch (err) {
    note(String(err.message || err), "error");
  }
}

function setBusy(b) {
  busy = b;
  $("send").disabled = b || !session;
  $("cancel").disabled = !b;
  $("prompt").disabled = !session;
}

function scroll() {
  const log = $("log");
  log.scrollTop = log.scrollHeight;
}

function note(text, cls = "note") {
  $("log").append(el("div", cls, text));
  scroll();
}

$("open").addEventListener("click", async () => {
  if (session) await endSession();
  const spec = $("agent").value.trim();
  $("open").disabled = true;
  note(`Starting ${spec}…`);
  try {
    session = await chat.open($("project").value, spec);
    $("who").textContent = `${session.agent} ${session.version}`;
    showModels(session.options || []);
    $("end").hidden = false;
    setBusy(false);
    $("prompt").focus();
  } catch (err) {
    note(String(err.message || err), "error");
  } finally {
    $("open").disabled = false;
  }
});

function showModels(options) {
  const opt = options.find((o) => o.category === "model");
  const sel = $("model");
  sel.replaceChildren();
  sel.hidden = !opt;
  if (!opt) return;
  for (const v of opt.options || []) {
    const o = el("option", "", v.name || v.value);
    o.value = v.value;
    sel.append(o);
  }
  sel.value = opt.currentValue;
}
$("model").addEventListener("change", async () => {
  try {
    await chat.setOption(session.id, "model", $("model").value);
  } catch (err) {
    note(String(err.message || err), "error");
  }
});

async function endSession() {
  const s = session;
  session = null;
  setBusy(false);
  $("end").hidden = true;
  $("model").hidden = true;
  $("who").textContent = "";
  if (s) await chat.close(s.id);
  note("Conversation ended.");
}
$("end").addEventListener("click", endSession);

$("compose").addEventListener("submit", async (e) => {
  e.preventDefault();
  const text = $("prompt").value.trim();
  if (!text || !session || busy) return;
  $("log").append(el("div", "msg user", text));
  $("prompt").value = "";
  current = null;
  setBusy(true);
  try {
    await chat.send(session.id, text);
  } catch (err) {
    setBusy(false);
    note(String(err.message || err), "error");
  }
  scroll();
});
$("prompt").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) $("compose").requestSubmit();
});
$("cancel").addEventListener("click", () => session && chat.cancel(session.id));

// ---- events from Go
Events.On("chat", (ev) => {
  const { session: id, event } = ev.data;
  if (!session || id !== session.id) return;
  switch (event.kind) {
    case "update":
      update(event.update?.update || {});
      break;
    case "permission":
      permission(event.permission);
      break;
    case "permission_done":
      cards.get(event.permission.id)?.classList.add("done");
      cards.delete(event.permission.id);
      break;
    case "turn_end":
      setBusy(false);
      current = null;
      if (event.error) note(event.error, "error");
      else if (event.stopReason !== "end_turn") note(`Turn ended: ${event.stopReason}`);
      break;
  }
  scroll();
});

function textOf(content) {
  return content?.type === "text" ? content.text : "";
}

function update(u) {
  switch (u.sessionUpdate) {
    case "agent_message_chunk":
      if (!current) {
        current = el("div", "msg agent", "");
        $("log").append(current);
      }
      current.textContent += textOf(u.content);
      break;
    case "agent_thought_chunk": {
      const t = el("details", "thought");
      t.append(el("summary", "", "Thinking"), el("div", "", textOf(u.content)));
      $("log").append(t);
      break;
    }
    case "tool_call":
    case "tool_call_update":
      tool(u);
      break;
    case "plan":
      plan(u.entries || []);
      break;
    case "usage_update":
      if (u.cost) $("cost").textContent = `${u.cost.amount.toFixed(4)} ${u.cost.currency}`;
      break;
  }
}

function tool(u) {
  let row = tools.get(u.toolCallId);
  if (!row) {
    row = el("div", "tool");
    row.append(el("span", "status"), el("span", "title"), el("div", "body"));
    tools.set(u.toolCallId, row);
    $("log").append(row);
    current = null;
  }
  if (u.title) row.querySelector(".title").textContent = u.title;
  if (u.status) {
    row.querySelector(".status").textContent = u.status;
    row.dataset.status = u.status;
  }
  for (const c of u.content || []) {
    const body = row.querySelector(".body");
    if (c.type === "diff") body.append(diff(c));
    else if (c.type === "content" && textOf(c.content)) body.append(el("pre", "", textOf(c.content)));
  }
}

function diff(c) {
  const box = el("div", "diff");
  box.append(el("div", "path", c.path));
  const pre = el("pre");
  const old = (c.oldText || "").split("\n");
  const neu = (c.newText || "").split("\n");
  for (const line of old) if (!neu.includes(line)) pre.append(el("span", "del", `- ${line}\n`));
  for (const line of neu) if (!old.includes(line)) pre.append(el("span", "add", `+ ${line}\n`));
  box.append(pre);
  return box;
}

function plan(entries) {
  let box = $("log").querySelector(".plan:last-of-type");
  if (!box || box !== $("log").lastElementChild) {
    box = el("ol", "plan");
    $("log").append(box);
  }
  box.replaceChildren(...entries.map((e) => el("li", e.status, e.content)));
}

function permission(p) {
  const card = el("div", "card");
  card.append(el("div", "card-title", p.toolCall?.title || "The agent asks for permission"));
  const row = el("div", "card-actions");
  for (const o of p.options) {
    const b = el("button", o.kind, o.name);
    if (o.kind === "allow_always") b.title = "The agent remembers this; orch does not keep it";
    b.addEventListener("click", async () => {
      card.querySelectorAll("button").forEach((x) => (x.disabled = true));
      b.classList.add("chosen");
      try {
        await chat.answer(session.id, p.id, o.optionId);
      } catch (err) {
        note(String(err.message || err), "error");
      }
    });
    row.append(b);
  }
  card.append(row);
  cards.set(p.id, card);
  $("log").append(card);
  current = null;
}
