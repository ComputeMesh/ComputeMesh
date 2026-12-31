"use strict";
const $ = id => document.getElementById(id);
const params = new URLSearchParams(location.hash.slice(1));
if (params.get("key")) {
  sessionStorage.setItem("key", params.get("key"));
  history.replaceState(null, "", location.pathname + (params.get("job") ? "#/jobs/" + params.get("job") : params.get("page") ? "#/" + params.get("page") : ""));
}
let key = sessionStorage.getItem("key");
let nodes = [], allJobs = [], offers = [], me = {};
let inbox = { notices: [], prices: [] };
let bill = null;
let market = { mine: {}, companies: [], incoming: [] }, sharing = 0;
const selected = new Set();
let statusTab = "all", detailTab = "summary";
// The Jobs page holds one page from the server; the rest are paged here.
let pageJobs = [], jobCounts = {}, matchCounts = {};
const at = { jobs: 1, bills: 1, nodes: 1, machines: 1, companies: 1, companyMachines: 1, offered: 1, files: 1, accounts: 1, profiles: 1 };

async function api(path, options = {}) {
  await renew().catch(e => { signOut(e.message); throw e; });
  const res = await fetch(path, { ...options, headers: { Authorization: "Bearer " + key } });
  if (res.status === 401) { signOut("That key was not accepted."); throw new Error("unauthorized"); }
  if (!res.ok) throw new Error((await res.text()).trim() || res.statusText);
  // Countdowns follow the server's clock. Its date has whole seconds, so small differences mean nothing.
  const ahead = Date.parse(res.headers.get("Date")) + 500 - Date.now();
  if (Math.abs(ahead - clockAhead) > 1500) clockAhead = ahead;
  return res;
}
let clockAhead = 0;

const report = e => $("banner").textContent = e.message;
const run = action => action().catch(report);

// ---- single sign-on (authorization code with PKCE) ----
let sso = {};
const oidc = path => `${sso.issuer}/protocol/openid-connect/${path}`;
const appURL = () => location.origin + "/";
const encode = bytes => btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const random = () => encode(crypto.getRandomValues(new Uint8Array(32)));

async function signIn(extra = {}) {
  const verifier = random(), state = random();
  sessionStorage.setItem("pkce", JSON.stringify({ verifier, state, page: location.hash }));
  const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  location.assign(oidc("auth") + "?" + new URLSearchParams({ client_id: sso.client, redirect_uri: appURL(),
    response_type: "code", scope: "openid", state, code_challenge: encode(new Uint8Array(hash)), code_challenge_method: "S256", ...extra }));
}

async function tokens(form) {
  const res = await fetch(oidc("token"), { method: "POST", body: new URLSearchParams({ client_id: sso.client, ...form }) });
  if (!res.ok) throw new Error("Sign-in expired. Please sign in again.");
  const t = await res.json();
  key = t.access_token;
  sessionStorage.setItem("key", key);
  // Roles travel in the token, so renew well before it runs out: a role an admin
  // grants then shows within half a minute instead of after several.
  sessionStorage.setItem("sso", JSON.stringify({ refresh: t.refresh_token, id: t.id_token, expires: Date.now() + Math.min(t.expires_in, 60) * 1000 }));
}

const session = () => JSON.parse(sessionStorage.getItem("sso") || "null");

async function renew() {
  const s = session();
  if (s && Date.now() > s.expires - 30000) await tokens({ grant_type: "refresh_token", refresh_token: s.refresh });
}

async function finishSignIn() {
  const q = new URLSearchParams(location.search), saved = JSON.parse(sessionStorage.getItem("pkce") || "null");
  if (!q.get("code")) return;
  history.replaceState(null, "", "/");
  sessionStorage.removeItem("pkce");
  // The state check stops another site from completing a sign-in here.
  if (!saved || q.get("state") !== saved.state) throw new Error("Sign-in could not be verified.");
  await tokens({ grant_type: "authorization_code", code: q.get("code"), redirect_uri: appURL(), code_verifier: saved.verifier });
  // Back to the page they came for, for example from a link in an email.
  if (/^#\/[a-z0-9/%-]+$/i.test(saved.page)) history.replaceState(null, "", "/" + saved.page);
}

function signOut(message = "") {
  // Pages and variables still hold this person's data. Start over, so the next
  // person to sign in on this tab cannot see any of it.
  const shown = !$("app").hidden;
  if (shown) {
    sessionStorage.setItem("signedOut", message);
    setTimeout(() => location.reload(), 0);
  }
  key = null;
  sessionStorage.removeItem("key");
  sessionStorage.removeItem("sso");
  forgetKey();
  selected.clear();
  $("app").hidden = $("menu").hidden = true;
  document.querySelectorAll("dialog").forEach(d => d.close());
  $("login").hidden = false;
  $("loginError").textContent = message;
}

// ask shows our own confirmation dialog and resolves to true if accepted, or to
// the value of the choice that was made. choices: [value, name, explanation].
function ask({ title, text = "", points = [], choices = [], consent = "", ok = "Confirm", danger = false }) {
  $("askTitle").textContent = title;
  $("askText").textContent = text;
  $("askIcon").textContent = danger ? "!" : "✓";
  $("askIcon").classList.toggle("danger", danger);
  $("askPoints").replaceChildren(...points.map(p => el("li", p)));
  $("askPoints").hidden = !points.length;
  $("askChoice").hidden = !choices.length;
  $("askChoice").replaceChildren(...choices.map(([value, name, sub], i) => {
    const label = el("label", "", "choice"), input = el("input");
    Object.assign(input, { type: "radio", name: "choice", value, checked: !i });
    label.append(input, el("strong", name), el("span", sub));
    return label;
  }));
  $("askConsent").hidden = !consent;
  $("askConsentText").textContent = consent;
  $("askAccept").checked = false;
  $("askAccept").required = !!consent;
  $("askOk").textContent = ok;
  $("askOk").className = danger ? "danger-fill" : "";
  const d = $("ask");
  d.returnValue = "";
  d.showModal();
  return new Promise(done => d.addEventListener("close", () => done(d.returnValue === "ok" && ($("askChoice").querySelector(":checked")?.value ?? true)), { once: true }));
}
$("askCancel").onclick = () => $("ask").close();

// All job data goes in as text, never as HTML.
function el(tag, text, className) {
  const e = document.createElement(tag);
  e.textContent = text ?? "";
  if (className) e.className = className;
  return e;
}

function button(text, action, className = "ghost") {
  const b = el("button", text, className);
  b.type = "button";
  b.onclick = () => run(async () => action());
  return b;
}

function rows(body, list, cells, empty) {
  body.replaceChildren(...list.map(item => {
    const tr = document.createElement("tr");
    tr.append(...cells(item));
    return tr;
  }));
  if (!list.length) {
    const tr = document.createElement("tr"), td = el("td", "", "muted");
    td.append(empty);
    td.colSpan = body.parentElement.tHead?.rows[0].cells.length ?? 1;
    tr.append(td);
    body.append(tr);
  }
}

// What an empty page says: what belongs here, and the button that starts it.
function blank(heading, text, action) {
  const box = el("div", "", "blank");
  box.append(el("strong", heading), el("p", text), ...(action ? [action] : []));
  return box;
}

const amount = mb => mb >= 1024 ? `${(+(mb / 1024).toFixed(mb < 102400 ? 1 : 0)).toLocaleString("en")} GB` : `${mb} MB`;
const cell = (child, className = "") => { const td = el("td", "", className); td.append(child); return td; };
const duration = s => s < 60 ? +s.toFixed(1) + " s" : s < 3600 ? +(s / 60).toFixed(1) + " min" : +(s / 3600).toFixed(1) + " h";
const onDay = t => new Date(t).toLocaleDateString([], { month: "short", day: "numeric" });
const when = t => t ? new Date(t).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "–";
// "5 min ago"; the exact time shows on hover.
function since(t) {
  const s = (Date.now() - new Date(t)) / 1000;
  const span = el("span", s < 60 ? "just now" : s < 3600 ? `${Math.floor(s / 60)} min ago` : s < 86400 ? `${Math.floor(s / 3600)} h ago`
    : s < 7 * 86400 ? `${plural(Math.floor(s / 86400), "day")} ago` : when(t), "since");
  span.title = new Date(t).toLocaleString();
  return span;
}
const title = j => j.name || (j.command ?? []).at(-1) || "(image default)";
// A company's short name the way people read it: "example-labs-gmbh" becomes
// "Example Labs GmbH". The server does the same in emails (label.go).
const legalForms = { gmbh: "GmbH", mbh: "mbH", ag: "AG", se: "SE", kg: "KG", kgaa: "KGaA", ug: "UG", ohg: "OHG", gbr: "GbR",
  ltd: "Ltd", llc: "LLC", plc: "PLC", bv: "BV", nv: "NV", sa: "SA", sas: "SAS", srl: "SRL", spa: "SpA", ab: "AB", oy: "Oy" };
const shortWords = { ai: "AI", it: "IT", gpu: "GPU", hpc: "HPC", eu: "EU", and: "and", of: "of" };
// Another name is shown once the company and the operator agreed on it.
const chosenNames = new Map();
const org = (name = "") => chosenNames.get(name) || (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(name) || name.length < 2 ? name : name.split("-").map((w, i, all) =>
  i > 0 && i >= all.length - 2 && Object.hasOwn(legalForms, w) ? legalForms[w]
    : Object.hasOwn(shortWords, w) && (i > 0 || shortWords[w] !== w) ? shortWords[w] : w[0].toUpperCase() + w.slice(1)).join(" "));
// A company's logo, or its initials where there is none. Pictures are fetched
// with the session and drawn, so nobody outside sees them.
const pictures = new Map(); // hash: a picture, or a promise of one
function logoOf(name) {
  if (name === me.account) return market.logo || market.logo_new;
  return [...(market.companies ?? []), ...(market.incoming ?? []).map(r => ({ name: r.company, logo: r.logo }))].find(c => c.name === name && c.logo)?.logo;
}
function avatar(name, className = "avatar", hash = logoOf(name)) {
  const box = el("span", initialsOf(name), className);
  if (!hash) return box;
  const draw = picture => {
    if (!picture) return;
    const canvas = document.createElement("canvas");
    [canvas.width, canvas.height] = [picture.width, picture.height];
    canvas.getContext("2d").drawImage(picture, 0, 0);
    box.replaceChildren(canvas);
    box.classList.add("pictured");
  };
  if (!pictures.has(hash)) pictures.set(hash, api("/v1/logos/" + hash).then(r => r.blob()).then(createImageBitmap)
    .then(p => { pictures.set(hash, p); return p; }).catch(() => null));
  const known = pictures.get(hash);
  if (known.then) known.then(draw); else draw(known);
  return box;
}
const initialsOf = name => org(name).split(/\s+/).filter(Boolean).slice(0, 2).map(w => w[0].toUpperCase()).join("");
const short = name => name.replace(/\.[^ ]+/, ""); // drop long host domains
const active = j => ["pending", "assigned", "running"].includes(j.state);
const group = j => j.state === "assigned" ? "running" : j.state;
const offersSSH = n => n.pods && !!n.ssh_host;
const offersWeb = n => n.web && !!n.ssh_host;
const offered = (ssh, web) => !ssh ? "SSH not offered" : web && me.web_apps ? "SSH and web apps offered" : "SSH offered";
// Seconds until a time the server gave, and "1:45" that counts down on its own.
const left = at => Math.max(0, Math.ceil((new Date(at) - Date.now() - clockAhead) / 1000));
const clock = s => s < 3600 ? `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}` : duration(s);
function countdown(at) {
  const e = el("time", clock(left(at)), "countdown");
  e.dataset.at = at;
  return e;
}
setInterval(() => {
  for (const e of document.querySelectorAll(".countdown")) e.textContent = clock(left(e.dataset.at));
  for (const e of document.querySelectorAll(".ending i")) e.style.width = Math.min(100, left(e.dataset.at) / 1.2) + "%";
}, 1000);
function words(className, ...parts) {
  const e = el("span", "", className);
  e.append(...parts);
  return e;
}
// When a machine is taken away: by removing it, or by taking it back.
const leaving = n => n.remove_at ? { at: n.remove_at, removing: true } : n.reclaim_at ? { at: n.reclaim_at, removing: false } : null;

// Work on the machine that its owner announced; going on now or still to come.
const working = m => !!m.maintenance && left(m.maintenance.from) <= 0 && left(m.maintenance.to) > 0;
const planText = m => !m.maintenance || left(m.maintenance.to) <= 0 ? "" : `${working(m) ? "In maintenance until " + when(m.maintenance.to) : "Maintenance " + span(m.maintenance.from, m.maintenance.to)}${m.maintenance.note ? ` (${m.maintenance.note})` : ""}`;
// What the machine's agent found when it last checked the machine.
const checkFacts = c => !c.ok ? ["the test job did not work"] : [c.gpu ? "test job on the GPU worked" : "test job worked", c.disk_mb_s && `disk ${Math.round(c.disk_mb_s).toLocaleString("en")} MB/s`, c.download_mbit && `download ${Math.round(c.download_mbit).toLocaleString("en")} Mbit/s`].filter(Boolean);
const nodeState = n => n.join_code ? "waiting" : n.blocked ? "blocked" : working(n) ? "maintenance" : n.paused ? "paused" : !n.online ? "offline" : n.run ? "busy" : "online";
// Who uses a machine now, as far as its owner may know.
const runBy = r => r.own ? "your company" : r.company ? org(r.company) : "another company";
// On demand jobs are off on most servers. Then every job gives way, and nobody has to tell the two apart.
const twoKinds = r => me.on_demand || (r && !r.own && !r.spot);
// Such a server has one price for each machine: the one Spot jobs pay.
const onePrice = m => me.on_demand ? m : { ...m, full_price: m.price, price: m.spot_price || m.price, spot_price: 0, last_price: m.last_spot_price || m.last_price, last_spot_price: 0 };
const runKind = r => r.own ? "" : r.trial ? "Free test" : r.spot ? "Spot" : "On demand";
const runNow = r => `In use by ${runBy(r)}${runKind(r) && (r.trial || twoKinds(r)) ? ` · ${runKind(r)}` : ""}`;
const runTime = r => `Since ${when(r.started_at)}, until ${when(r.ends_by)} at the latest`;
const badge = s => el("span", s, "badge " + s);

// ---- actions menu ----
function closeMenu() { $("menu").hidden = true; }
function openMenu(anchor, items) {
  const menu = $("menu");
  menu.replaceChildren(...items.map(item => {
    if (!item) return document.createElement("hr");
    const [label, action, opts = {}] = item;
    const b = button(label, () => { closeMenu(); return action(); }, opts.danger ? "danger" : "");
    b.role = "menuitem";
    b.disabled = !!opts.disabled;
    if (opts.why && opts.disabled) b.title = opts.why;
    return b;
  }));
  menu.hidden = false;
  const r = anchor.getBoundingClientRect();
  menu.style.left = Math.max(8, r.right - menu.offsetWidth) + "px";
  menu.style.top = (r.bottom + menu.offsetHeight + 8 > innerHeight ? Math.max(8, r.top - menu.offsetHeight - 4) : r.bottom + 4) + "px";
  menu.querySelector("button:not(:disabled)")?.focus();
}
document.addEventListener("click", e => { if (!e.target.closest("#menu, .dots, #profile")) closeMenu(); });
document.addEventListener("keydown", e => { if (e.key === "Escape") closeMenu(); });
addEventListener("scroll", closeMenu, true);

function dots(label, items) {
  const b = el("button", "⋮", "ghost dots");
  b.type = "button";
  b.ariaLabel = "Actions for " + label;
  b.onclick = () => openMenu(b, items());
  return cell(b, "right");
}

// ---- job actions ----
async function download(id) {
  const job = await (await api("/v1/jobs/" + id)).json();
  if (job.external) throw new Error("The result was written to your storage, at the link you gave.");
  const a = document.createElement("a");
  a.href = job.output_url;
  const command = (job.command ?? []).join(" ");
  a.download = `job-${id}-result` + (command.includes("-f mp4") ? ".mp4" : command.includes("-f mp3") ? ".mp3"
    : /more\.py (ocr-zip|pdf-pages|resize-zip)$/.test(command) ? ".zip" : "");
  a.click();
}
const post = path => api(path, { method: "POST" });

async function downloadBatch(first) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(await (await api(`/v1/batches/${first}/result`)).blob());
  a.download = `batch-${first}-result`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 10000);
}

// What a job's page says about its parts, its check and its files.
function jobNotes(job) {
  const notes = [];
  if (job.external) notes.push("The result goes to your own storage.");
  if (job.nodes) notes.push(`This is node-${job.team_node} of a job on ${job.nodes} machines together: ${(job.parts ?? []).map((p, i) => `node-${i + 1} is job #${p.id}${p.machine ? ` on ${p.machine}` : ""}, ${p.state}`).join("; ")}.`);
  else if (job.parts && !job.input_object) notes.push(`Part of a split job: ${job.parts.filter(p => p.state === "succeeded").length} of ${job.parts.length} parts succeeded (jobs ${job.parts.map(p => "#" + p.id).join(", ")}).`);
  if (job.check_of) notes.push(`This is the second run that checks job #${job.check_of}.`);
  const c = job.check;
  if (c) notes.push(c.verdict === "match" ? `Checked: job #${c.id} ran on another machine and got the same result.`
    : c.verdict === "different" ? `Results differ from job #${c.id}, run on another machine. One may be wrong, or the job does not give the same answer each time.`
    : `Check: job #${c.id} is ${c.state}.`);
  if (job.type === "notebook") notes.push(job.state === "running"
    ? "The notebook is running. It has no internet access. Download your files before you stop it: they are deleted when it ends."
    : "A notebook can be opened only while it is running.");
  else if (job.endpoint) notes.push(job.state === "running"
    ? `Endpoint is running. Send requests to ${location.origin}/v1/endpoints/${job.id}/ with an access key, for example: curl -H "Authorization: Bearer YOUR_KEY" ${location.origin}/v1/endpoints/${job.id}/v1/chat/completions -d '{"messages":[{"role":"user","content":"Hello"}]}'`
    : "An endpoint answers requests only while it is running.");
  if (job.model_object) notes.push(`Model: ${job.model_object}.`);
  return notes.join(" ");
}


async function kubeconfig(id) {
  const text = await (await api(`/v1/jobs/${id}/kubeconfig`)).text();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([text], { type: "application/yaml" }));
  a.download = `cluster-${id}.kubeconfig`;
  a.click();
  URL.revokeObjectURL(a.href);
}
async function release(id) {
  if (!await ask({ title: `Release cluster #${id}?`, text: "Everything in it is deleted. Time used is charged.", points: staysPartner, ok: "Release cluster", danger: true })) return;
  await post(`/v1/jobs/${id}/cancel`);
  await refresh();
}

let renting; // the machine a cluster is being rented on
function openRent(m) {
  renting = m;
  const f = $("rentForm");
  f.reset();
  f.elements.cpu.value = f.elements.cpu.max = m.cpu;
  f.elements.mem.value = f.elements.mem.max = m.mem;
  $("rentSub").textContent = `${m.name} from ${org(m.from)} · up to ${m.cpu} CPUs and ${m.mem} MB`;
  $("rentError").textContent = m.mem < 2048 ? "A cluster needs 2048 MB, and this machine offers less." : "";
  drawRentCost();
  $("rent").showModal();
}
function drawRentCost() {
  const f = $("rentForm").elements;
  const rate = !me.pricing || renting.own ? 0 : renting.amount;
  $("rentCost").textContent = !rate ? "Free on your own machine." : `At most ${money(rate * f.hours.value)}. ${cap(billedBy())} until you release it, including the minutes it takes to start.`;
}
$("rentForm").oninput = drawRentCost;
$("rentForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    const made = await (await api("/v1/clusters", { method: "POST", body: JSON.stringify({ node_id: renting.id, name: f.name.value, cpu: +f.cpu.value, mem_mb: +f.mem.value, hours: +f.hours.value }) })).json();
    $("rent").close();
    location.hash = "#/jobs/" + made.id;
    await refresh();
  } catch (error) { $("rentError").textContent = error.message; }
};
// Giving a machine back is not leaving its company.
const staysPartner = ["If a machine belongs to a partner, it is free again and you stay partners."];
async function cancelJobs(ids) {
  if (!await ask({ title: ids.length > 1 ? `Cancel ${ids.length} jobs?` : `Cancel job #${ids[0]}?`, text: "Work already done is charged.", points: staysPartner, ok: "Cancel jobs", danger: true })) return;
  for (const id of ids) await post(`/v1/jobs/${id}/cancel`);
  await refresh();
}
async function rerun(id) {
  const made = await (await post(`/v1/jobs/${id}/rerun`)).json();
  location.hash = "#/jobs/" + made.id;
  await refresh();
}
function show(id, tab) { detailTab = tab; location.hash = "#/jobs/" + id; draw(); }

const NOTEBOOK = "mesh.local/notebook:v1";
const openWeb = id => openNotebook(id, "web");
async function openNotebook(id, what = "open") {
  // Opened at once, before the wait, or the browser blocks it as a pop-up.
  const tab = window.open("", "_blank");
  if (tab) tab.opener = null;
  try {
    const { url } = await (await post(`/v1/jobs/${id}/${what}`)).json();
    if (tab) tab.location.replace(url); else location.assign(url);
  } catch (err) { tab?.close(); throw err; }
}

const jobMenu = j => () => [
  ...(j.image === NOTEBOOK ? [["Open notebook", () => openNotebook(j.id), { disabled: j.state !== "running", why: "The notebook is not running" }]] : []),
  ...(j.web_port ? [["Open app", () => openWeb(j.id), { disabled: j.state !== "running" || !j.web_ready, why: "The app cannot be opened now" }]] : []),
  ["View details", () => show(j.id, "summary")],
  ["View logs", () => show(j.id, "logs")],
  null,
  ...(j.image === "kubernetes" ? [
    ["Download kubeconfig", () => kubeconfig(j.id), { disabled: j.state !== "running", why: "The cluster is not running" }],
    ["Release cluster", () => release(j.id), { danger: true, disabled: !active(j), why: "Already released" }],
  ] : [
    ["View YAML", () => show(j.id, "yaml")],
    ["Run again", () => rerun(j.id), { disabled: active(j), why: "The job is still active" }],
    ["Clone and edit", () => clone(j.id)],
    ["Download result", () => download(j.id), { disabled: j.state !== "succeeded", why: "No result yet" }],
    null,
    ["Cancel job", () => cancelJobs([j.id]), { danger: true, disabled: !active(j), why: "The job has finished" }],
  ]),
];

let cloneFrom = 0; // job whose input a clone reuses

async function clone(id) {
  const job = await (await api("/v1/jobs/" + id)).json();
  await openDeploy(id);
  const f = $("submitForm").elements, cmd = job.command ?? [];
  f.name.value = job.nodes ? job.name.replace(/ \(node-\d+\)$/, "") : job.name;
  if (job.country && ![...f.country.options].some(o => o.value === job.country)) f.country.add(new Option(countryName(job.country), job.country));
  f.country.value = job.country ?? "";
  f.green.checked = !!job.green;
  pick("plan", job.interruptible || !me.on_demand ? "spot" : "ondemand");
  if (job.max_latency) {
    if (job.latency_target) setSource(job.latency_target);
    const limit = job.latency_target ? job.max_latency : job.max_latency + myPing;
    if (![...f.maxlat.options].some(o => +o.value === limit)) f.maxlat.add(new Option(limit + " ms", limit));
    f.maxlat.value = limit;
  }
  f.public.checked = job.public;
  f.network.checked = !!job.network;
  f.always.checked = !!job.always;
  f.isolation.value = job.allow_standard ? "standard" : "isolated";
  pick("type", job.type ?? "");
  pick("goal", Object.keys(GOALS).find(g => job.type && tasksOf(g).includes(job.type)) ?? (job.network && canManage() ? "agent" : "code"));
  showGoal();
  f.image.value = job.type ? "" : job.image;
  const shell = cmd.length === 3 && cmd[0] === "sh" && cmd[1] === "-c";
  f.command.value = shell ? cmd[2] : "";
  const mine = name => job.type === "sql" ? job.env?.find(e => e.startsWith(name + "="))?.slice(name.length + 1) : undefined;
  f.sql.value = mine("SQL") ?? "";
  f.sqlformat.value = mine("FORMAT") || "csv";
  f.env.value = (job.env ?? []).filter(e => job.type !== "sql" || !/^(SQL|FORMAT)=/.test(e)).join("\n");
  f.cpu.value = job.cpu; f.mem.value = job.mem_mb; f.disk.value = job.disk_mb;
  f.gpu.value = job.gpus; f.timeout.value = job.timeout_s; pick("size", "");
  pick("node", String(job.node_id || 0));
  if (!f.node.value) pick("node", "0"); // that machine is no longer available
  f.team.checked = !!job.nodes;
  if (job.nodes) f.nodes.value = job.nodes;
  pickType();
  checkFit();
  // The form only builds shell commands; anything else is edited as YAML.
  if (!job.type && !shell) { f.yaml.value = toYaml(job); setYaml(true); }
}

// ---- pages ----
function nameCell(j) {
  const link = el("a", title(j));
  link.href = "#/jobs/" + j.id;
  link.onclick = () => detailTab = "summary";
  const td = cell(link, "name");
  td.append(el("span", "#" + j.id, "sub"));
  return td;
}
const machineCell = j => el("td", short(j.machine) || "Any", "machine");

const total = counts => Object.values(counts).reduce((t, n) => t + n, 0);

// pager shows "1–25 of 80" with Previous and Next, when there is more than a page.
function pager(box, name, count, size, redraw) {
  const pages = Math.max(1, Math.ceil(count / size));
  at[name] = Math.min(Math.max(at[name], 1), pages);
  box.hidden = count <= size;
  const move = step => { at[name] += step; redraw(); };
  const previous = button("Previous", () => move(-1)), next = button("Next", () => move(1));
  previous.disabled = at[name] === 1;
  next.disabled = at[name] === pages;
  box.replaceChildren(el("span", `${(at[name] - 1) * size + 1}–${Math.min(at[name] * size, count)} of ${count}`, "muted"), previous, next);
}

// paged returns the items of the current page of a list held in the browser.
function paged(box, name, list, size, redraw) {
  pager($(box), name, list.length, size, redraw);
  return list.slice((at[name] - 1) * size, at[name] * size);
}

let jobRequest = 0;
async function loadJobs() {
  const mine = ++jobRequest;
  const r = await api("/v1/jobs?" + new URLSearchParams({ page: at.jobs, state: statusTab === "all" ? "" : statusTab, q: $("search").value.trim() }));
  const list = await r.json();
  if (mine !== jobRequest) return; // a newer search is on its way
  pageJobs = list ?? [];
  matchCounts = JSON.parse(r.headers.get("X-Counts") || "{}");
  const count = statusTab === "all" ? total(matchCounts) : matchCounts[statusTab] ?? 0;
  // Jobs moved out of this page since it was asked for.
  if (!pageJobs.length && count && at.jobs > 1) { at.jobs = Math.ceil(count / 25); return loadJobs(); }
  drawJobs();
}
// Another tab, page or search: start from a clean selection.
const reloadJobs = () => { selected.clear(); return run(loadJobs); };

function tabs(container, items, current, choose) {
  container.replaceChildren(...items.map(([id, label, count]) => {
    const b = button(label, () => choose(id), "");
    if (count != null) b.append(el("span", count, "n"));
    b.ariaSelected = String(id === current);
    return b;
  }));
}

// A pending job says why under its state.
function stateCell(j) {
  const td = cell(badge(j.state));
  if (j.waiting) td.append(el("div", j.waiting, "waiting"));
  return td;
}

const noJobs = () => blank("No jobs yet", "A job runs your container or a ready-made task on a machine you choose.", button("Deploy your first job", () => openDeploy(), ""));

function drawJobs() {
  const count = s => s === "all" ? total(matchCounts) : matchCounts[s] ?? 0;
  tabs($("tabs"), ["all", "pending", "running", "succeeded", "failed", "cancelled"].map(s =>
    [s, s[0].toUpperCase() + s.slice(1), count(s)]), statusTab, s => { statusTab = s; at.jobs = 1; reloadJobs(); });
  pager($("jobPager"), "jobs", count(statusTab), 25, reloadJobs);
  const list = pageJobs;
  // Never act on rows the user cannot see.
  for (const id of selected) if (!list.some(j => j.id === id)) selected.delete(id);
  rows($("jobs"), list, j => {
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = selected.has(j.id);
    box.ariaLabel = "Select job " + j.id;
    box.onchange = () => { box.checked ? selected.add(j.id) : selected.delete(j.id); drawSelection(list); };
    return [cell(box, "check"), nameCell(j), stateCell(j), machineCell(j),
      el("td", j.seconds ? duration(j.seconds) : "–"), cell(since(j.created_at)), dots("job " + j.id, jobMenu(j))];
  }, total(jobCounts) ? "No jobs match." : noJobs());
  $("all").onchange = () => { list.forEach(j => $("all").checked ? selected.add(j.id) : selected.delete(j.id)); drawJobs(); };
  drawSelection(list);
}

function drawSelection(list) {
  const chosen = list.filter(j => selected.has(j.id));
  $("bulk").hidden = !chosen.length;
  $("selected").textContent = chosen.length ? `${chosen.length} selected` : "";
  $("all").checked = !!list.length && chosen.length === list.length;
  $("bulkRun").disabled = !chosen.some(j => !active(j));
  $("bulkCancel").disabled = !chosen.some(active);
}
$("bulkRun").onclick = () => run(async () => {
  const ids = pageJobs.filter(j => selected.has(j.id) && !active(j)).map(j => j.id);
  if (!await ask({ title: `Run ${ids.length} job(s) again?`, ok: "Run again" })) return;
  for (const id of ids) await post(`/v1/jobs/${id}/rerun`);
  selected.clear();
  await refresh();
});
$("bulkCancel").onclick = () => run(async () => {
  await cancelJobs(pageJobs.filter(j => selected.has(j.id) && active(j)).map(j => j.id));
});

// Every machine this company can deploy to: its own, then its partners'.
// The delay this person would feel: all traffic passes through the server, so it
// is their own round trip to it plus the machine's.
let myPing = 0, pinged = 0;
async function measurePing() {
  if (Date.now() - pinged < 60000) return;
  pinged = Date.now();
  const times = [];
  for (let i = 0; i < 3; i++) {
    const start = performance.now();
    await fetch("/healthz", { cache: "no-store" });
    times.push(performance.now() - start);
  }
  myPing = Math.max(1, Math.round(times.sort((a, b) => a - b)[1]));
}
// Latency is from this browser (0) or from a place the consumer named; machines
// measure the named places themselves.
let places = [], measured = [], latencyLoaded = 0;
const source = () => {
  const id = +localStorage.getItem("latencyFrom") || 0;
  return places.some(p => p.id === id) ? id : 0;
};
async function loadLatency(force) {
  if (!me.consumer || (!force && Date.now() - latencyLoaded < 15000)) return;
  latencyLoaded = Date.now();
  await measurePing();
  const got = await (await api("/v1/latency")).json();
  places = got.targets ?? [];
  measured = got.results ?? [];
  for (const select of document.querySelectorAll("select.latFrom")) {
    select.replaceChildren(new Option("My browser", "0"), ...places.map(p => new Option(p.name, p.id)));
    select.value = source();
  }
}
// {ms, at}; ms is -1 when there was no answer, and null means not measured.
function latencyOf(m) {
  const from = source();
  if (!from) return m.ping_ms ? { ms: myPing + m.ping_ms } : null;
  return measured.find(x => x.node === m.id && x.target === from) ?? null;
}
const msOf = m => Math.max(0, latencyOf(m)?.ms ?? 0);
const byDelay = (a, b) => (msOf(a) || Infinity) - (msOf(b) || Infinity);
const delayText = m => {
  const l = latencyOf(m);
  return !l ? "" : l.ms < 0 ? "no answer" : `≈ ${l.ms} ms`;
};
// The id of the quickest machine, when there is something to compare it with.
const fastest = list => {
  const known = list.filter(msOf).sort(byDelay);
  return known.length > 1 ? known[0].id : 0;
};
const speed = ms => ms < 30 ? [3, "Fast"] : ms < 100 ? [2, "Good"] : [1, "Slow"];
const ago = at => {
  const minutes = Math.round((Date.now() - new Date(at)) / 60000);
  return minutes < 1 ? "just now" : minutes < 60 ? `${minutes} min ago` : `${Math.round(minutes / 60)} h ago`;
};
function meter(m, best) {
  const td = el("div"), l = latencyOf(m);
  if (!l || l.ms < 0) {
    // A machine that never reported a round trip runs an agent too old to measure.
    const [what, why] = l ? ["No answer", "The place did not answer on port 443"]
      : !m.ping_ms ? ["Not available", "This machine's agent needs an update"]
        : ["Measuring…", "Appears within a few minutes"];
    td.append(el("span", what, "muted"), el("span", why, "sub"));
    return td;
  }
  const [bars, word] = speed(l.ms), icon = el("span", "", `bars b${bars}`);
  icon.append(el("i"), el("i"), el("i"));
  td.append(icon, el("strong", `${l.ms} ms`), el("span", [word, best && "best", l.at ? "measured " + ago(l.at) : "live estimate"].filter(Boolean).join(" · "), "sub"));
  return td;
}

function setSource(id) {
  localStorage.setItem("latencyFrom", id);
  for (const select of document.querySelectorAll("select.latFrom")) select.value = source();
  if ($("submit").open) { drawCardsAgain(); checkFit(); }
  drawAvailable($("mAvailable"));
  if (!$("companyBox").hidden) drawCompany();
}
function drawCardsAgain() {
  const node = $("submitForm").elements.node.value;
  drawMachineCards();
  pick("node", node || "0");
}
for (const select of document.querySelectorAll("select.latFrom")) select.onchange = () => setSource(select.value);

function drawPlaces() {
  const canEdit = !me.company || me.company_admin;
  $("placesList").replaceChildren(...places.map(p => {
    const li = el("li", `${p.name} · ${p.host} `);
    if (canEdit && p.kind === "service") li.append(button("Remove", async () => {
      await api("/v1/latency/" + p.id, { method: "DELETE" });
      await loadLatency(true);
      drawPlaces();
      setSource(source());
    }));
    return li;
  }));
  $("placeAdd").hidden = $("placesSave").hidden = !canEdit;
}
for (const b of document.querySelectorAll(".placesButton")) b.onclick = () => run(async () => {
  await loadLatency(true);
  $("placesForm").reset();
  $("placesError").textContent = "";
  drawPlaces();
  $("placesDialog").showModal();
});
$("placesForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    await api("/v1/latency", { method: "POST", body: JSON.stringify({ name: f.name.value, host: f.host.value }) });
    e.target.reset();
    $("placesError").textContent = "";
    await loadLatency(true);
    drawPlaces();
    setSource(source());
  } catch (err) { $("placesError").textContent = err.message; }
};

// Which machine took the job, as it was at that moment.
function drawRanOn(job) {
  const last = (job.history ?? []).at(-1), n = last?.node;
  $("dRanOn").hidden = !last;
  if (!last) return;
  const facts = [["Machine", last.machine],
    ...(n ? [["Company", org(n.company) || "Your company"],
      ["Location", n.country ? `${whereText(n)} (${whereFrom(n).toLowerCase()})${n.green ? ", renewable power" : ""}` : "Not stated"],
      ["Protection", `${n.level} · ${n.arch}`],
      ["Latency to server", n.ping_ms ? `${n.ping_ms} ms` : "Not measured"],
      ...(n.place ? [[`Latency from ${n.place}`, `${n.place_ms} ms`]] : [])]
      : [["Details", "Not recorded for this run"]]),
    ["Started", when(last.started_at)], ...(last.ended_at ? [["Ended", when(last.ended_at)]] : [])];
  $("dNodeFacts").replaceChildren(...facts.flatMap(([k, v]) => [el("dt", k), el("dd", v)]));
}

// The running job's machine, measured over time.
async function drawJobLatency(job) {
  const box = $("dLatency");
  box.hidden = job.state !== "running";
  if (box.hidden) return;
  await loadLatency();
  const place = places.find(p => p.id === (job.latency_target || source())) ?? places[0];
  if (!place) {
    box.replaceChildren(el("h3", "Latency"), el("p", "Connect storage, or add a place under Marketplace, Places, to follow this machine's latency to it.", "muted"));
    return;
  }
  const list = (await (await api(`/v1/jobs/${job.id}/latency?target=${place.id}`)).json() ?? []).filter(x => x.ms >= 0).reverse();
  const title = el("h3", `Latency from ${place.name}`);
  if (!list.length) {
    box.replaceChildren(title, el("p", "Not measured yet. The machine measures about once a minute while the job runs.", "muted"));
    return;
  }
  const top = Math.max(...list.map(x => x.ms), 10), ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg"), line = document.createElementNS(ns, "polyline");
  svg.setAttribute("viewBox", "0 0 600 90");
  svg.setAttribute("class", "spark");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", title.textContent);
  const points = list.map((x, i) => `${list.length > 1 ? i * 600 / (list.length - 1) : 0},${85 - x.ms * 75 / top}`);
  line.setAttribute("points", list.length > 1 ? points.join(" ") : `${points[0]} 600,${85 - list[0].ms * 75 / top}`);
  svg.append(line);
  const last = list[list.length - 1], average = Math.round(list.reduce((t, x) => t + x.ms, 0) / list.length);
  box.replaceChildren(title, el("p", `Now ${last.ms} ms · average ${average} ms · highest ${Math.max(...list.map(x => x.ms))} ms`, "muted"), svg);
}

// "2 × Tesla T4 16 GB"; empty where the machine has not said what it has.
const cardText = n => n.gpus && n.gpu_model ? `${n.gpus > 1 ? n.gpus + " × " : ""}${n.gpu_model} ${Math.round(n.gpu_mem_mb / 1024)} GB` : "";

// A partner's or listed company's machine, as the rows show it.
const offerRow = o => ({ id: o.id, name: `Machine #${o.id}`, from: o.company, card: cardText(o), cpu: o.cpu, mem: o.mem_mb, level: offerLevel(o), check: o.check, checked_at: o.checked_at, maintenance: o.maintenance, state: working(o) ? "maintenance" : o.busy ? "busy" : "online", price: hourly(o.price) + (o.spot_price ? ` · Spot ${hourly(o.spot_price)}` : ""), ends_at: o.ends_at, spot: o.spot_only ? o.price : o.spot_price, spotOnly: o.spot_only, amount: o.booking_id ? 0 : o.price, offer: o, booking: o.booking_id, bookable: o.bookable && canBook(), next: (o.booked ?? [])[0], rentable: !!o.clusters && !o.standard, vm: !o.standard, arch: o.arch, gpus: o.gpus, standard: !!o.standard, finished: o.finished, lost: o.lost, green: o.green, confidential: o.confidential, confidential_hw: o.confidential_hw, country: o.country, cloud: o.cloud, verified: o.verified, ping_ms: o.ping_ms, ssh: o.ssh, node_type: o.node_type, up: o.up });
function drawAvailable(body) {
  // Only someone who can deploy has latencies to fetch: without that check this would call itself for ever.
  if (me.consumer && !latencyLoaded) loadLatency().then(() => drawAvailable(body), () => {});
  const list = [
    ...deployable().map(n => ({ id: n.id, name: `${short(n.owner)} #${n.id}`, from: "Your company", card: cardText(n), cpu: n.cpu, mem: n.mem_mb, level: level(n), state: nodeState(n), price: "Free", amount: 0, own: true, rentable: n.isolated && !n.batch_only, vm: n.isolated, arch: n.arch, gpus: n.gpus, standard: !n.isolated && n.sandboxed, finished: n.finished, lost: n.lost, green: n.green, confidential: n.confidential, confidential_hw: n.confidential_hw, country: n.country, cloud: n.cloud, verified: n.verified, ping_ms: n.ping_ms, ssh: offersSSH(n), check: n.check, checked_at: n.checked_at, maintenance: n.maintenance, node_type: n.node_type, up: n.up })),
    ...offers.filter(o => o.partner).map(offerRow)].sort(byDelay);
  const quickest = fastest(list);
  fillSelect($("fCompany"), [...new Set(list.map(m => m.from))], "Any company", org);
  const f = $("machineFilters").elements, q = f.q.value.trim().toLowerCase();
  // Say how many of the hidden filters are narrowing the list.
  whereOptions(f.where, list);
  const on = [f.arch.value, +f.cpu.value, +f.mem.value, +f.price.value, f.free.checked, f.gpu.checked].filter(Boolean).length;
  $("moreFilters").textContent = on ? `More filters (${on})` : "More filters";
  $("moreFilters").classList.toggle("active", on > 0);
  const shown = list.filter(m => `${m.name} ${m.from} ${org(m.from)}`.toLowerCase().includes(q)
    && (!f.company.value || m.from === f.company.value)
    && inPlace(m, f.where.value)
    && (!+f.within.value || (msOf(m) > 0 && msOf(m) <= +f.within.value))
    && (!f.level.value || (f.level.value === "standard" ? m.standard : m.vm))
    && (!f.arch.value || m.arch === f.arch.value)
    && m.cpu >= +f.cpu.value && m.mem >= f.mem.value * 1024
    // A standard-rate price depends on the job's size, so those always show.
    && (!f.price.value || !m.amount || m.amount <= f.price.value * 1e6)
    && (!f.free.checked || m.state === "online")
    && (!f.gpu.checked || m.gpus > 0));
  const order = { latency: byDelay, price: (a, b) => a.amount - b.amount, size: (a, b) => b.mem - a.mem }[f.sort.value];
  shown.sort(order);
  body.replaceChildren(...paged("machinePager", "machines", besideGroup(shown, m => m.offer), 10, () => drawAvailable(body)).map(m => machineRow(m, m.id === quickest)));
  if (!shown.length) body.append(el("p", list.length ? "No machine matches these filters." : "No machine is available. Request access to a company, or add your own hardware.", "card muted"));
}

// A leaf marks a machine whose owner says it runs on renewable power.
function leaf() {
  const ns = "http://www.w3.org/2000/svg", tag = el("span", "", "eco");
  const svg = document.createElementNS(ns, "svg"), path = document.createElementNS(ns, "path");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  path.setAttribute("d", "M5 19c0-9 5-14 15-14 0 10-5 15-12 15-2 0-3-.4-3-1zM5 20c2-5 5-8 10-10");
  svg.append(path);
  tag.title = "The owner says this machine runs on renewable power. ComputeMesh does not check it.";
  tag.append(svg, "Renewable power");
  return tag;
}

// Names the confidential computing hardware an agent found. It is not a promise
// about jobs: only machines at the Confidential level use it.
function hardwareLabel(m) {
  const tag = el("span", `${m.confidential_hw === "tdx" ? "Intel TDX" : "AMD SEV-SNP"} hardware`, "chip blue hw");
  tag.title = m.confidential ? "Runs confidential jobs only. Your mesh tool checks the machine before it hands over a job's key." : "Found by the machine's agent and not independently checked. Jobs' memory is not encrypted here, so the machine's owner can still read job data.";
  return tag;
}

// One machine: who it is, what it has, how far it is, what it costs.
// How much of the time a machine was online: a bar for each of 30 days (UTC).
const upText = u => u?.percent != null ? `${u.percent}%` : "Too new to say";
const upNote = u => !u ? "Counting has not started" : u.percent == null ? `counted since ${onDate(u.since)}, shown after 7 days` : u.days.length < 30 ? `since ${onDate(u.since)}` : "announced maintenance left out";
function upBars(u) {
  const box = el("div", "", "upBars"), none = Array(Math.max(0, 30 - u.days.length)).fill(null), days = [...none, ...u.days];
  box.role = "img";
  box.ariaLabel = `Online by day, last 30 days: ${upText(u)}`;
  box.append(...days.map((p, i) => {
    const bar = el("i", "", p == null ? "none" : p >= 99 ? "" : p >= 90 ? "some" : "down"), day = new Date(Date.now() - (29 - i) * 864e5).toLocaleDateString("en", { day: "numeric", month: "short", timeZone: "UTC" });
    bar.title = `${day}: ${p == null ? "not counted" : `online ${p}%`}`;
    return bar;
  }));
  return box;
}

// The same in one line, for choosing a machine in Deploy job.
const shortHealth = m => [m.up?.percent != null ? `Online ${m.up.percent}% of ${m.up.days.length} days` : "Too new for an online figure",
  !m.check ? "not checked yet" : m.check.ok ? `check passed ${onDate(m.checked_at)}` : `check failed ${onDate(m.checked_at)}`,
  m.check?.ok && m.check.download_mbit && `download ${speedText(m.check.download_mbit)}`].filter(Boolean).join(" · ");

// How busy one's own machine was in the last 24 hours. One small chart for each
// figure, all with the same hours below.
let loadFor = 0, loadAt = 0;
async function drawLoad(n) {
  $("upBox").replaceChildren(el("strong", upText(n.up)), el("p", upNote(n.up), "muted"), ...n.up ? [upBars(n.up)] : []);
  if (loadFor === n.id && Date.now() - loadAt < 60000) return;
  if (loadFor !== n.id) $("loadCharts").replaceChildren(el("p", "Loading…", "muted"));
  loadFor = n.id; loadAt = Date.now();
  const points = await (await api(`/v1/nodes/${n.id}/load`)).json() ?? [];
  if (loadFor !== n.id) return; // another machine was opened meanwhile
  const percent = v => `${Math.round(v)}%`, speed = v => `${v < 10 ? v.toFixed(1) : Math.round(v).toLocaleString("en")} MB/s`;
  const charts = [["cpu", "CPU", percent], ["mem", "Memory", percent], ["gpu", "GPU", percent], ["gpu_mem", "GPU memory", percent], ["disk", "Disk space used", percent], ["io", "Disk activity", speed]]
    .filter(([k]) => points.some(p => p[k] != null)).map(([k, title, format]) => loadChart(points.filter(p => p[k] != null).map(p => ({ at: +new Date(p.at), v: p[k] })), title, format, format === percent ? 100 : 0));
  $("loadCharts").replaceChildren(...charts.length ? charts : [el("p", "Nothing measured yet. The agent sends its first figures within a few minutes.", "muted")]);
}
function loadChart(list, title, format, most) {
  const ns = "http://www.w3.org/2000/svg", W = 600, H = 120, end = Date.now(), begin = end - 864e5, top = most || Math.max(1, ...list.map(p => p.v)) * 1.1;
  const x = t => Math.max(0, (t - begin) / 864e5 * W), y = v => H - v / top * (H - 4), svg = document.createElementNS(ns, "svg");
  const draw = (kind, set) => { const e = document.createElementNS(ns, kind); for (const [k, v] of Object.entries(set)) e.setAttribute(k, v); svg.append(e); return e; };
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("aria-hidden", "true");
  for (const part of [0.5, 1]) draw("line", { x1: 0, x2: W, y1: y(top * part), y2: y(top * part), class: "grid" });
  // A gap longer than half an hour stays a gap: the machine was off.
  const runs = [];
  for (const p of list) { const run = runs.at(-1); if (run && p.at - run.at(-1).at <= 18e5) run.push(p); else runs.push([p]); }
  for (const run of runs) {
    const to = run.length > 1 ? run : [run[0], { at: run[0].at + 6e5, v: run[0].v }], line = to.map(p => `${x(p.at).toFixed(1)},${y(p.v).toFixed(1)}`).join(" ");
    draw("polygon", { points: `${x(to[0].at).toFixed(1)},${H} ${line} ${x(to.at(-1).at).toFixed(1)},${H}`, class: "area" });
    draw("polyline", { points: line });
  }
  const card = el("figure", "", "loadChart"), plot = el("div", "", "loadPlot"), tip = el("div", "", "tip"), mark = el("i", "", "mark"), hour = t => new Date(t).toLocaleTimeString("en", { hour: "2-digit", minute: "2-digit", hour12: false });
  const last = list.at(-1), mean = list.reduce((t, p) => t + p.v, 0) / list.length, high = Math.max(...list.map(p => p.v)), fresh = end - last.at < 18e5;
  const head = el("figcaption"), axis = el("div", "", "axis muted");
  head.append(el("span", title), el("strong", fresh ? format(last.v) : "–"));
  tip.hidden = mark.hidden = true;
  const show = p => {
    tip.replaceChildren(el("strong", format(p.v)), el("span", hour(p.at)));
    tip.hidden = mark.hidden = false;
    const at = x(p.at) / W * plot.clientWidth;
    mark.style.left = at + "px";
    tip.style.left = Math.max(0, Math.min(at + 8, plot.clientWidth - tip.offsetWidth)) + "px";
  };
  let chosen = list.length - 1;
  plot.tabIndex = 0;
  plot.role = "img";
  plot.ariaLabel = `${title}, last 24 hours: average ${format(mean)}, highest ${format(high)}. Arrow keys show single values.`;
  plot.onpointermove = e => { const t = begin + (e.clientX - plot.getBoundingClientRect().left) / plot.clientWidth * 864e5; chosen = list.reduce((b, p, i) => Math.abs(p.at - t) < Math.abs(list[b].at - t) ? i : b, 0); show(list[chosen]); };
  plot.onfocus = () => show(list[chosen]);
  plot.onkeydown = e => { const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key]; if (!step) return; e.preventDefault(); chosen = Math.max(0, Math.min(list.length - 1, chosen + step)); show(list[chosen]); };
  plot.onpointerleave = plot.onblur = () => { tip.hidden = mark.hidden = true; };
  plot.append(svg, mark, tip);
  axis.append(el("span", hour(begin)), el("span", hour(begin + 432e5)), el("span", "now"));
  card.append(head, plot, axis, el("p", `Average ${format(mean)} · highest ${format(high)}`, "muted"));
  return card;
}

// What is known about a machine's health: its last check, and how often it stayed
// connected during jobs. Nothing is measured for this.
function healthLine(m) {
  const line = el("dl", "", "health"), c = m.check, ran = m.finished + m.lost, speeds = c?.ok ? c : {};
  const fact = (label, value, note, tone = "") => { const d = el("div"); d.append(el("dt", label), el("dd", value, tone), el("dd", note, "sub")); line.append(d); };
  const up = el("div", "", "upFact");
  up.append(el("dt", "Online, last 30 days"), el("dd", upText(m.up)), el("dd", upNote(m.up), "sub"));
  if (m.up) { const d = el("dd"); d.append(upBars(m.up)); up.append(d); }
  line.append(up);
  fact("Health check", !c ? "Not checked yet" : c.ok ? "Passed" : "Failed", !c ? "Runs by itself when the machine is free" : `${c.ok ? c.gpu ? "GPU test job worked" : "Test job worked" : "The test job did not work"} · ${onDate(m.checked_at)}`, !c ? "muted" : c.ok ? "passed" : "failed");
  fact("Download", speeds.download_mbit ? speedText(speeds.download_mbit) : "–", "at the last check");
  fact("Disk", speeds.disk_mb_s ? `${Math.round(speeds.disk_mb_s).toLocaleString("en")} MB/s` : "–", "writing, at the last check");
  fact("Stayed connected", ran >= 5 ? `${Math.floor(100 * m.finished / ran)}%` : "–", ran >= 5 ? `of ${ran} jobs` : "too few jobs to say");
  line.title = "Measured on the provider's machine by the ComputeMesh agent. Not a promise of speed.";
  return line;
}
function machineRow(m, best) {
  const row = el("article", "", "card machineRow"), who = el("div", "", "who"), name = el("div"), chips = el("div", "", "levels");
  chips.append(badge(m.state), el("span", m.level, "badge"), ...(best ? [el("span", "Fastest for you", "badge succeeded")] : []), ...(m.green ? [leaf()] : []), ...(m.confidential_hw ? [hardwareLabel(m)] : []));
  name.append(el("strong", m.name), el("span", [org(m.from), whereText(m), whereFrom(m)].filter(Boolean).join(" · "), "sub"), chips);
  if (m.node_type) { const line = tagList(m); line.prepend(el("span", "Provider tags", "sub")); name.append(line); }
  name.append(...groupLine(m.offer));
  if (planText(m)) name.append(el("span", planText(m), "sub ending-text"));
  const twins = m.bookable && !m.booking ? alike(m.offer).filter(o => !(o.booked ?? []).length).length : 0;
  if (twins > 1) name.append(el("span", `${twins} of this type are free to book${m.offer.group_from ? `, ${m.offer.group_off}% less from ${m.offer.group_from}` : ""}`, "sub"));
  if (m.next && !m.booking) name.append(el("span", `Booked by another company ${span(m.next.from, m.next.to)}`, "sub"));
  who.append(avatar(m.own ? me.account : m.from, "avatar square"), name);
  const stat = (label, value) => { const d = el("div"); d.append(el("span", label, "label"), el("strong", value)); return d; };
  const specs = el("div", "", "stats");
  specs.append(stat("CPU", m.cpu), stat("Memory", amount(m.mem)), stat("GPU", m.gpus ? (m.card || m.gpus) : "–"), stat("Chip", m.arch));
  const distance = el("div", "", "distance");
  distance.append(el("span", "Latency", "label"), meter(m, best));
  const buy = el("div", "", "buy"), price = el("div", "", "price");
  price.append(el("strong", m.booking ? "Booked" : m.own ? "Free" : m.amount ? price2(m.amount) : "No price"), el("span", m.booking ? `by you until ${when(m.next?.to)}` : m.own ? "your machine" : m.spotOnly ? "per hour, Spot only" : "per hour", "sub"));
  if (m.spot && !m.spotOnly && !m.booking) price.append(el("span", `Spot ${price2(m.spot)}`, "sub"));
  const act = el("div", "", "row-actions");
  if (m.ends_at) act.append(leavesIn(m));
  if (m.rentable && !m.ends_at && !me.signal_only) act.append(button("Rent cluster", () => openRent(m)));
  if (m.booking) act.append(button("Open booking", () => openBooking(m.booking)));
  else if (m.bookable) act.append(button("Book", () => askToBook(m.offer)), ...bookGroup(m.offer));
  if (m.offer?.trials && !m.look && !m.ends_at && m.state === "online" && !m.booking && !lastTrial(m.id)) act.append(button("Test for free", () => tryMachine(m.offer)));
  if (!m.ends_at && !m.look) act.append(m.confidential ? el("span", "Deploy with mesh confidential", "sub") : button("Deploy", () => openDeploy(0, m.id), ""));
  buy.append(price, act);
  row.append(who, specs, distance, buy, healthLine(m));
  return row;
}

// fillSelect replaces a select's choices and keeps the current one.
function fillSelect(select, values, any, label = v => v) {
  const chosen = select.value;
  select.replaceChildren(...["", ...values].map(v => { const o = el("option", v ? label(v) : any); o.value = v; return o; }));
  select.value = values.includes(chosen) ? chosen : "";
}

function kpi(label, value, note, href) {
  const card = el(href ? "a" : "div", "", "card kpi");
  if (href) card.href = href;
  card.append(el("span", label, "label"), el("strong", value), el("span", note, "note"));
  return card;
}

const sum = (list, key) => list.reduce((t, x) => t + x[key], 0);
const cap = s => s[0].toUpperCase() + s.slice(1);
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

// At most four figures: the ones that matter for what this person does here.
function headline() {
  const count = s => jobCounts[s] ?? 0;
  const own = nodes.filter(n => n.online && !n.paused && !n.blocked);
  const jobs = kpi("Active jobs", count("running") + count("pending"), `${count("running")} running · ${count("pending")} waiting`, "#/jobs");
  const done = count("succeeded"), failed = count("failed");
  const rate = kpi("Success rate", done + failed ? Math.round(100 * done / (done + failed)) + "%" : "–", `${done} succeeded · ${failed} failed`, "#/jobs");
  const lent = nodes.filter(n => sharingState(n).tone === "shared").length;
  const machines = kpi("Machines online", `${own.length} of ${nodes.length}`, `${plural(sum(own, "cpu"), "CPU")} · ${amount(sum(own, "mem_mb"))} · ${lent} shared`, "#/hardware");
  const tiles = [...me.consumer ? [jobs] : [], ...me.consumer && !(me.provider && me.pricing) ? [rate] : [], ...me.provider ? [machines] : []];
  if (me.pricing && bill) {
    if (me.consumer) tiles.push(kpi(me.admin ? "Platform fees" : "Balance", euro(bill.balance), `${euro(bill.month_spent)} ${me.admin ? "paid by consumers" : "spent"} this month`, "#/billing"));
    if (me.provider && !me.admin) tiles.push(kpi("Earned", euro(bill.earned), "From partners' jobs, in total", "#/billing"));
  }
  return tiles;
}

// What waits for this person: [what, why, button, where it is dealt with].
function toDo() {
  const list = [], prices = me.consumer ? inbox.prices ?? [] : [];
  if (!me.consumer && !me.provider && !me.admin) list.push(me.company_admin ? ["Choose what you want to do here", "You can run jobs, share machines, or both.", "Choose", "#/settings"]
    : ["You have no role yet", "Ask your company admin to let you run jobs or share machines.", "Your settings", "#/settings"]);
  const asked = me.company_admin ? (market.incoming ?? []).filter(r => !r.accepted) : [];
  const reviews = me.admin ? (market.reviews ?? []).filter(r => !r.approved) : [];
  if (asked.length) list.push([asked.length === 1 ? `${org(asked[0].company)} asks to use your machines` : `${asked.map(r => org(r.company)).join(", ")} ask to use your machines`, "It can start jobs only after you accept.", "Answer", "#/partners"]);
  const invited = me.company_admin ? invitations() : [];
  if (invited.length) list.push([`${invited.map(c => org(c.name)).join(", ")} ${invited.length === 1 ? "invites" : "invite"} you to use their machines`, "Read the conditions, then accept or decline.", "Answer", "#/partners"]);
  if (toAnswer()) { const b = together(bookings).find(b => b.my_turn && !lastOffer(b).refused), o = lastOffer(b); list.push([toAnswer() === 1 ? `${org(b.company)} offers ${eur(o.price)} for ${plural(o.days, "day")} of ${b.all ? `${b.all.length} machines` : `machine #${b.node_id}`}` : `${toAnswer()} booking offers to answer`, "Accept or decline.", "Answer", "#/market/bookings"]); }
  const joining = mayApprove() ? nodes.filter(n => n.join_code && ownMachine(n)) : [];
  if (joining.length) list.push([joining.length === 1 ? `Server ${short(joining[0].owner)} wants to join` : `${joining.length} servers want to join`, "It gets no jobs until you approve it.", "Look", "#/hardware"]);
  if (prices.length) list.push([`${plural(prices.length, "price change")} to answer`, "You pay the old price until you accept.", "Review", "#/notifications"]);
  if (me.admin && market.logos?.length) list.push([`${plural(market.logos.length, "new logo")} to approve`, "Others see it after you approve it.", "Review", "#/market"]);
  if (me.company_admin && market.profile_new?.operator) list.push(["The operator suggests a change to your company profile", "Others see it only after you accept.", "Review", "#/market/offer"]);
  const changed = (market.profiles ?? []).filter(c => c.change && !c.change.operator);
  if (me.admin && changed.length) list.push([`${plural(changed.length, "profile change")} to answer`, "Others see it only after you accept.", "Review", "#/market"]);
  if (me.admin && market.certificates?.length) list.push([`${plural(market.certificates.length, "data centre certificate")} to check`, "The badge appears after you confirm it with the issuer.", "Review", "#/market"]);
  if (reviews.length) list.push([`${plural(reviews.length, "company profile")} to approve`, "It appears in the marketplace after you approve it.", "Review", "#/market"]);
  const away = me.provider ? nodes.filter(n => ownMachine(n) && !n.online) : [];
  if (away.length) list.push([away.length === 1 ? `${short(away[0].owner)} is offline` : `${away.length} machines are offline`, "No new jobs start there until the machine is back.", "Open Hardware", "#/hardware"]);
  const stuck = allJobs.filter(j => j.state === "pending" && j.waiting);
  if (stuck.length) list.push([stuck.length === 1 ? `${title(stuck[0])} is waiting` : `${stuck.length} jobs are waiting`, stuck[0].waiting, "Open", stuck.length === 1 ? "#/jobs/" + stuck[0].id : "#/jobs"]);
  if (me.consumer && me.pricing && !me.admin && bill && bill.balance <= 0 && offers.some(o => o.partner)) list.push(["No credit left", "Jobs on partners' machines need credit. Ask the operator to add some.", "Open Billing", "#/billing"]);
  return list;
}

// A row that says something and has one button on the right.
function taskRow(heading, text, ...buttons) {
  const li = el("li"), words = el("div");
  words.append(el("strong", heading), el("span", text, "sub"));
  li.append(words, ...buttons);
  return li;
}

// The first steps of a new company, until it has run a job or added a machine.
function firstSteps() {
  const steps = [];
  if (me.consumer && !total(jobCounts)) steps.push(
    ["Get a machine to run on", offers.some(o => o.partner) || deployable().length > 0, "Request access to a company in the marketplace", "#/market"],
    ["Run your first job", false, "Choose Deploy job above and pick a ready-made task", ""]);
  if (me.provider && !nodes.length) steps.push(
    ["Add your first machine", false, "Choose Add servers above and run one command on it", ""],
    ["Share it and earn", false, "Set a price and show your company in the marketplace", "#/market/offer"]);
  return steps;
}

function checkRow([label, done, hint, href, found]) {
  const li = el("li", "", done ? "ok" : ""), words = el("div");
  words.append(el("strong", label));
  if (!done) { const h = el(href ? "a" : "small", hint); if (href) h.href = href; words.append(h); }
  if (done && found) words.append(el("small", found));
  li.append(el("span", done ? "✓" : "", "tick"), words);
  li.ariaLabel = `${label}: ${done ? "done" : "to do"}`;
  return li;
}

function capacityRow(name, detail, state, action) {
  const li = el("li", ""), text = el("div", "");
  text.append(el("strong", name), el("span", detail, "sub"));
  li.append(el("i", "", "dot " + state), text);
  if (action) li.append(action);
  return li;
}

function drawCapacity() {
  const list = me.consumer ? [
    ...deployable().filter(n => nodeState(n) !== "offline").map(n => capacityRow(`${short(n.owner)} #${n.id}`, `Your company · ${n.cpu} CPU · ${amount(n.mem_mb)}`, nodeState(n),
      button("Deploy", () => openDeploy(0, n.id)))),
    ...offers.filter(o => o.partner).map(o => capacityRow(`${org(o.company)} #${o.id}`, `${o.cpu} CPU · ${amount(o.mem_mb)}${cardText(o) ? " · " + cardText(o) : ""} · ${hourly(o.price)}`, o.busy ? "busy" : "online",
      o.ends_at ? leavesIn(o) : button("Deploy", () => openDeploy(0, o.id))))]
    : nodes.map(n => capacityRow(`${short(n.owner)} #${n.id}`, `${n.cpu} CPU · ${amount(n.mem_mb)} · ${sharingState(n).label} · ${hourly(n.price)}`, nodeState(n),
      button("Manage", () => openShare(n.id))));
  $("capTitle").textContent = me.consumer ? "Available machines" : "Your machines";
  $("capLink").textContent = me.consumer ? (me.company ? "Marketplace" : "") : "View all";
  $("capLink").hidden = !$("capLink").textContent;
  $("capLink").href = me.consumer ? "#/market" : "#/hardware";
  $("capacityList").replaceChildren(...list.length ? list.slice(0, 5) : [el("li", "No machine is online.", "muted")]);
}

function drawOverview() {
  $("ovOrg").textContent = me.company ? org(me.account) : me.admin ? "Operator" : "";
  $("ovAdd").hidden = !me.provider;
  const todo = toDo(), steps = me.company ? firstSteps() : [];
  $("attention").hidden = !todo.length;
  $("attentionList").replaceChildren(...todo.map(([heading, text, label, where]) => taskRow(heading, text, button(label, () => { location.hash = where; }))));
  $("startCard").hidden = !steps.length;
  $("startList").replaceChildren(...steps.map(checkRow));
  $("kpis").replaceChildren(...headline());
  run(drawCharts);
  drawCapacity();
  rows($("recent"), allJobs.slice(0, 5), j => [nameCell(j), stateCell(j), machineCell(j),
    cell(since(j.created_at)), dots("job " + j.id, jobMenu(j))], noJobs());
}

async function setPartner(node, company, add) {
  await api(`/v1/nodes/${node}/partners`, { method: "POST", body: JSON.stringify({ company, add }) });
  await refresh();
}

const canCI = () => me.consumer && (!me.company || me.company_admin);
const canManage = () => me.admin || !me.company || me.company_admin;

// What an owner should know before ending a job.
const endsRun = r => r.own ? "Your company's job is running on it." : `${!twoKinds(r) ? "A" : r.spot ? "A Spot" : "An On demand"} job of ${runBy(r)} is running on it, until ${when(r.ends_by)} at the latest.`;
async function removeNode(n) {
  if (!await ask({ title: `Remove ${short(n.owner)} #${n.id}?`, text: "It leaves ComputeMesh in 2 minutes.", ok: "Remove machine", danger: true,
    points: [...breaks(n, true), ...n.run ? [`${endsRun(n.run)} It stops in 2 minutes${n.run.own ? "" : ", and you are not paid for this run"}.`] : ["Nobody is using it now."], "Everyone using it sees the countdown.", "Jobs still running then stop. They go back in the queue, and you are not paid for those runs.", "You can change your mind until the countdown ends."] })) return;
  await api(`/v1/nodes/${n.id}/remove`, { method: "POST", body: JSON.stringify({ break_booking: breaks(n, true).length > 0 }) });
  await refresh();
}
const keepNode = n => run(async () => {
  await api(`/v1/nodes/${n.id}/remove`, { method: "POST", body: JSON.stringify({ cancel: true }) });
  await refresh();
});

// What is about to end, on every page: the owner's machines and the customer's jobs.
function drawEndings() {
  const bars = [];
  const bar = (at, heading, text, act) => {
    const b = el("div", "", "ending"), say = el("div"), line = el("i");
    line.dataset.at = at;
    line.style.width = Math.min(100, left(at) / 1.2) + "%";
    const title = el("strong", heading + " in ");
    title.append(countdown(at));
    say.append(title, el("p", text));
    b.append(say, act, line);
    bars.push(b);
  };
  for (const n of nodes.filter(ownMachine)) {
    const l = leaving(n);
    if (!l || !left(l.at)) continue;
    const name = `${short(n.owner)} #${n.id}`;
    if (l.removing) bar(l.at, `${name} is removed`, "Its jobs run on until then. New ones do not start.", canManage() ? button("Keep machine", () => keepNode(n)) : "");
    else bar(l.at, `${name} is yours again`, me.on_demand ? "Partners' Spot jobs stop then. On demand jobs finish first." : "Partners' jobs stop then and move to other machines.", canManage() ? button("Keep sharing", () => reclaim(n, { cancel: true })) : "");
  }
  for (const j of allJobs) {
    const booked = bookings.some(b => b.side === "consumer" && b.state === "booked" && b.ends_at && Math.abs(new Date(b.ends_at) - new Date(j.ends_at)) < 2000 && j.machine.endsWith("#" + b.node_id));
    if (active(j) && j.ends_at && left(j.ends_at)) bar(j.ends_at, `Job #${j.id} “${title(j)}” stops`, booked ? "Your booking of the machine ends. Files in /data are saved to the volume first."
      : bookings.some(b => b.side === "consumer" && b.state === "booked" && b.starts_at && Math.abs(new Date(b.starts_at) - new Date(j.ends_at)) < 2000 && j.machine.endsWith("#" + b.node_id)) ? "Your booking of the machine starts then. This job goes back in the queue and starts again. You do not pay for this run." :
      "The provider takes its machine back. The job then goes back in the queue and starts again on another machine. You do not pay for this run.",
      button("Open job", () => { location.hash = "#/jobs/" + j.id; }));
  }
  $("endings").replaceChildren(...bars.slice(0, 4), ...bars.length > 4 ? [el("p", `and ${bars.length - 4} more`, "muted")] : []);
  $("endings").hidden = !bars.length;
}

// ---- sharing ----
const COUNTRIES = "AE AT AU BE BG BR CA CH CN CY CZ DE DK EE EG ES FI FR GB GR HR HU IE IL IN IS IT JP KR LT LU LV MT NL NO NZ PL PT RO SA SE SG SI SK TR US ZA".split(" ");
const regions = new Intl.DisplayNames(["en"], { type: "region" });
const countryName = c => c === "EU" ? "EU only" : c ? regions.of(c) : "";
const EU = new Set("AT BE BG HR CY CZ DK EE FI FR DE GR HU IE IT LV LT LU MT NL PL PT RO SK SI ES SE".split(" "));
const inPlace = (m, wanted) => !wanted || m.country === wanted || (wanted === "EU" && EU.has(m.country));
// "EU · Ireland", and how we know.
const whereText = m => !m.country ? "" : (EU.has(m.country) ? "EU · " : "") + countryName(m.country);
const whereFrom = m => !m.country ? "" : m.verified ? "Verified" : m.cloud ? "From " + ({ aws: "AWS", gcp: "Google Cloud", azure: "Azure" })[m.cloud.split(":")[0]] : "Stated by owner";
// "Anywhere", "EU only", then the countries machines are in.
const whereOptions = (select, machines) => {
  const was = select.value;
  countryOptions(select, [...new Set(machines.map(m => m.country).filter(Boolean))], "Anywhere");
  select.add(new Option("EU only", "EU"), 1);
  if (was && ![...select.options].some(o => o.value === was)) select.add(new Option(countryName(was), was));
  select.value = was;
};
const countryOptions = (select, codes, none) => select.replaceChildren(new Option(none, ""),
  ...codes.map(c => new Option(countryName(c), c)).sort((a, b) => a.text.localeCompare(b.text)));
const place = n => [whereText(n), whereFrom(n), n.green && "renewable power", n.ping_ms && `${n.ping_ms} ms to server`].filter(Boolean).join(" · ");


// What a job probably used: a rough figure per CPU, per GB and per GPU.
function wattHours(job) {
  const seconds = (job.history ?? []).reduce((t, a) => t + (a.ended_at ? (new Date(a.ended_at) - new Date(a.started_at)) / 1000 : 0), 0);
  return (8 * job.cpu + 0.4 * job.mem_mb / 1024 + 200 * job.gpus) * seconds / 3600;
}
const rough = (n, unit) => n < 1 ? `under 1 ${unit} (estimate)` : `about ${Math.round(n)} ${unit} (estimate)`;
function footprint(job) {
  const wh = wattHours(job);
  if (!wh) return [];
  // 0.475 g per Wh is about the world's average electricity. It is the same for every machine.
  const green = (job.history ?? []).at(-1)?.node?.green;
  return [["Energy used", rough(wh, "Wh")],
    ["CO₂", `${rough(wh * 0.475, "g")}, at average grid power${green ? ". The machine's owner says it runs on renewable power." : ""}`]];
}

const level = n => n.confidential ? "Confidential (AMD SEV-SNP)" : n.batch_only && n.isolated ? "Isolated (Firecracker)" : n.isolated ? "Isolated (VM)" : n.sandboxed ? "Standard (gVisor)" : "No isolation";
// The operator looks after every machine, but changes and uses only its own.
const ownMachine = n => !me.admin || n.operator;
const deployable = () => nodes.filter(n => ownMachine(n) && !n.blocked);
// The form cannot seal a job, so it leaves confidential machines out.
const takesForms = m => !m.confidential;
const partnered = () => (market.incoming ?? []).filter(r => r.accepted).map(r => r.company);

// One answer to "who can use this machine, and what is missing?"
function sharingState(n) {
  const is = (label, tone, text) => ({ label, tone, text });
  if (!n.isolated && !n.sandboxed) return is("Private", "", "It has no VM or gVisor, so only your jobs run here.");
  if (n.private) return is("Private", "", "Only your company can use it.");
  if (me.pricing && !n.price) return is("Needs a price", "waiting", "Partners can use it once you set a price.");
  if (n.operator) return is("Shared", "shared", "Platform machine: it takes everyone's jobs.");
  if (me.community && n.shared) return is("Public", "shared", "Anyone with public data can use it.");
  if (!me.company && !me.admin) return is("Private", "", "Only companies can offer machines in the marketplace.");
  if (n.partners.length) return is(market.mine?.listed && market.mine.approved ? "Shared in marketplace" : "Shared with partners", "shared", "Used by " + n.partners.map(org).join(", ") + (n.online ? "." : ", when it is online."));
  if (me.admin) return is("No partners", "waiting", "The owner has no partner company yet.");
  if (!market.mine.listed) return is("Not published", "waiting", "Publish your company so others can find it.");
  if (!market.mine.approved) return is("In review", "waiting", "Waiting for the operator to approve your profile.");
  const asked = (market.incoming ?? []).filter(r => !r.accepted).length;
  if (asked) return is("Action needed", "waiting", `${asked} request${asked > 1 ? "s" : ""} to answer.`);
  return is("No partners yet", "requested", "In the marketplace. No company has asked to use it yet.");
}

function access(n) {
  const s = sharingState(n);
  const td = cell(el("span", s.label, "badge " + s.tone));
  td.append(button(n.private ? "Share" : "Manage", () => openShare(n.id)), el("span", s.text, "sub"), el("span", level(n), "sub"));
  return td;
}

let shareTab = "sharing", reachFor = 0; // the machine whose port is being checked
// On a phone the tabs are wider than the page.
const showTab = () => { const all = $("shareTabs"), t = all.querySelector("[aria-selected=true]"); all.scrollLeft += t.getBoundingClientRect().left - all.getBoundingClientRect().left - 40; };

function openShare(id, tab = "sharing") {
  sharing = id;
  shareTab = tab;
  reachFor = 0;
  $("shareError").textContent = $("shareSaved").textContent = "";
  delete $("shareForm").dataset.edited;
  $("shareForm").elements.about.value = market.mine.about ?? "";
  drawShare();
  $("share").showModal();
  document.querySelector("#share .body").scrollTop = 0;
  showTab();
  // Otherwise the first choice is outlined, and looks chosen.
  document.activeElement?.blur();
}

function step(id, done, text) {
  $(id).className = "step " + (done ? "done" : "todo");
  $(id).hidden = done;
  $(id).querySelector("p").textContent = text;
}

function drawShare() {
  const n = nodes.find(n => n.id === sharing);
  if (!n) return $("share").close();
  const s = sharingState(n), f = $("shareForm").elements, capable = n.isolated || n.sandboxed, mine = canManage();
  $("shareTitle").textContent = `${short(n.owner)} #${n.id}`;
  $("shareSub").textContent = [`${n.cpu} CPU`, amount(n.mem_mb), cardText(n), n.arch, level(n)].filter(Boolean).join(" · ");
  const l = leaving(n);
  $("shareState").replaceChildren(l && left(l.at) ? words("badge ending-badge", l.removing ? "Removed in " : "Yours in ", countdown(l.at)) : badge(nodeState(n)), ...n.green ? [leaf()] : []);
  $("shareRun").hidden = !n.run;
  if (n.run) $("shareRun").replaceChildren(el("strong", runNow(n.run)), el("span", `${runTime(n.run)} · ${n.run.cpu} CPU · ${amount(n.run.mem_mb)}${n.run.gpus ? ` · ${n.run.gpus} GPU` : ""}`));
  tabs($("shareTabs"), [["sharing", "Sharing and price"], ["network", "Network"], ["place", "Details and location"], ...mine ? [["load", "Uptime and load"], ["care", "Check and maintenance"], ["control", "Take back or remove"]] : []],
    shareTab, t => { shareTab = t; drawShare(); showTab(); });
  for (const p of $("shareForm").querySelectorAll(".panel")) p.hidden = p.dataset.panel !== shareTab;
  $("shareSummary").replaceChildren(el("span", s.label, "badge " + s.tone), el("span", " " + s.text));
  // Typed values are kept: the page redraws itself every few seconds.
  if (!$("shareForm").dataset.edited) {
    const price = n.price || n.last_price, spot = n.price ? n.spot_price : n.last_spot_price;
    f.who.value = n.private || !capable ? "own" : "market";
    f.plan.value = n.spot_only || !me.on_demand ? "spot" : "both";
    f.price.value = price ? (price / 1e6).toFixed(4) : "";
    f.spot.value = spot ? (spot / 1e6).toFixed(4) : "";
    f.sshhost.value = n.ssh_host;
    f.sshport.value = n.ssh_port || "";
    f.netmode.value = !n.ssh_host ? "private" : n.require_allow ? "restricted" : "open";
    f.partnerpods.checked = n.ssh_host ? n.partner_pods : true;
    f.clusters.checked = n.clusters;
    f.bookable.checked = n.bookable;
    f.trials.checked = n.trials;
    f.bookauto.checked = n.book_auto;
    f.sametype.checked = false;
    f.groupfrom.value = n.group_from || "";
    f.groupoff.value = n.group_off || "";
    fillSteps(n);
    countryOptions(f.country, COUNTRIES, "Not stated");
    f.country.value = n.country;
    f.green.checked = n.green;
    f.probes.checked = n.probes;
    f.nodetype.value = n.node_type;
  }
  $("priceNote").hidden = !(!n.price && n.last_price);
  $("priceNote").textContent = "Filled in from the last time this machine was shared. You can change it.";
  for (const i of [...f.plan, ...f.who, ...f.netmode, f.green, f.probes, f.country, f.nodetype]) i.disabled = !mine;
  f.who[1].disabled = !capable || !mine;
  f.country.disabled = !mine || !!n.cloud;
  $("placeCloud").hidden = !n.cloud;
  $("placeCloud").textContent = n.cloud ? `The country comes from the cloud provider (${n.cloud}).` : "";
  $("agentFacts").replaceChildren(...[["CPUs offered", `${n.cpu} (${n.arch})`], ["Memory offered", amount(n.mem_mb)], ["Disk offered", amount(n.disk_mb)],
    ["Graphics card", cardText(n) || (n.gpus ? `${n.gpus}, model not known` : "None")], ["Protection of jobs", level(n)], ...n.cloud ? [["Cloud region", n.cloud]] : []].flatMap(([k, v]) => [el("dt", k), el("dd", v)]));
  drawNetwork(n);
  drawControl(n, l);
  drawCare(n);
  if (shareTab === "load") drawLoad(n).catch(e => { $("loadCharts").replaceChildren(el("p", e.message, "error")); });
  drawShareFields(n);
  $("shareSteps").hidden = n.private || !capable || n.operator || !me.company;
  if ($("shareSteps").hidden) return;
  const { listed, approved } = market.mine;
  step("stepListing", listed, me.company_admin ? "One step is left: describe your offer and publish it, so companies can find you." : "Ask your company admin to publish it.");
  $("publishBox").hidden = listed || !me.company_admin;
  step("stepApproval", !listed || approved, "Waiting for the operator. Nothing for you to do.");
  const asked = (market.incoming ?? []).filter(r => !r.accepted);
  step("stepPartners", !asked.length, "These companies want to use your machines:");
  $("sharePartners").replaceChildren(...asked.map(r => {
    const row = el("div", "", "request");
    row.append(el("strong", org(r.company)), badge("requested"));
    return row;
  }), ...asked.length ? [button("Answer requests", () => { $("share").close(); location.hash = "#/partners"; })] : []);
}

// Services that are rarely meant for the internet.
const SERVICES = { 445: "Windows file sharing", 2375: "Docker without encryption", 2376: "Docker", 3306: "MySQL", 3389: "Remote desktop", 5432: "PostgreSQL", 5900: "Screen sharing (VNC)",
  6379: "Redis", 6443: "Kubernetes", 8888: "Notebooks", 9200: "Elasticsearch", 10250: "Kubernetes node", 11434: "Ollama", 27017: "MongoDB" };
const USUAL = { 25: "Mail", 53: "DNS", 80: "Web server", 111: "Network file sharing (rpcbind)", 443: "Web server", 2049: "Network file sharing (NFS)", 8080: "Web server", 9100: "Monitoring" };

// How to change a firewall. ComputeMesh never does it.
const openPort = (port, from = "") => ({
  text: `Cloud firewall or security group: add an inbound rule for TCP ${port} from ${from ? "your private network only" : "any address, 0.0.0.0/0"}. Then the server's own firewall, if it has one:`,
  code: from ? `# put in your own private network\nsudo ufw allow from ${from} to any port ${port} proto tcp` : `sudo ufw allow ${port}/tcp\n# or, with firewalld:\nsudo firewall-cmd --permanent --add-port=${port}/tcp && sudo firewall-cmd --reload` });
const closePort = port => ({ text: `Remove the inbound rule for TCP ${port} in the cloud firewall, or let the program listen on 127.0.0.1 only. On the server:`,
  code: `sudo ufw deny ${port}/tcp\n# ufw does not cover ports that Docker publishes:\n# start those containers with -p 127.0.0.1:${port}:…` });
const letOut = (port, what = "TCP") => ({ text: `Cloud firewall: allow outbound ${what} ${port} to any address, 0.0.0.0/0. On the server:`, code: `sudo ufw allow out ${port}` });

// Which of the group's machines this one reaches, and which reach it.
function groupReach(n) {
  const others = n.group ? nodes.filter(o => o.group === n.group && o.id !== n.id) : [];
  if (!others.length || !n.link_asked || Date.now() - new Date(n.link_asked) < CHECK_TIME && !n.connected && n.links.length < others.length) return { others };
  return { others, out: others.filter(o => n.links.some(l => l.id === o.id && l.ok)), in: others.filter(o => o.links.some(l => l.id === n.id && l.ok)) };
}

// Everything known about a machine's network, one line each. tone: ok, bad (it
// does not work), risk (it works but should not), or "" (nothing to do).
function netLines(n, port = n.ssh_port, wanted = offersSSH(n) || !!n.ssh_host) {
  const r = n.reach_report, tried = !!n.reach && n.reach !== "private", inn = [], out = [], g = groupReach(n), others = plural(g.others.length, "other server"), last = n.reach_port === port || !port;
  const line = (list, tone, port, what, text, fix, next) => list.push({ tone, port, what, text, fix, next });
  if (!wanted) line(inn, "", "None", "Normal jobs", "Need no incoming port. SSH and web apps in jobs are off.");
  else if (tried && last) {
    if (n.reach === "open") line(inn, "ok", port, "SSH and web apps in jobs", "Open from the internet, as it should be.");
    else if (n.reach === "busy") line(inn, "", port, "SSH and web apps in jobs", "In use on the server, perhaps by a running job, so it was not tried.");
    else line(inn, "bad", port, "SSH and web apps in jobs", n.public_direct ? "Closed. Consumers cannot connect to their jobs." : "Closed. The address is not the server's own: a cloud firewall must allow the port. Behind a home or office router it cannot work, but all other jobs do.", openPort(port), `Open port ${port}`);
  } else if (n.reach === "private") line(inn, "bad", port, "SSH and web apps in jobs", "This server has no public address, so nobody can connect. Choose Private below.", null, "Switch SSH off");
  else line(inn, "", port, "SSH and web apps in jobs", "Not checked yet.");
  if (r?.host === "other" && wanted) line(inn, "bad", "Address", n.ssh_host, `This address does not lead to the server${n.public_ip ? `, which is at ${n.public_ip}` : ""}. Correct it below.`, null, "Correct the address");
  if (r?.host === "unknown" && wanted) line(inn, "bad", "Address", n.ssh_host, "This name was not found. Correct it below, or in your DNS.", null, "Correct the address");
  if (tried) {
    if (n.reach_ssh) line(inn, "risk", 22, "The server's own SSH", "Open to the internet. Allow only your own address in the firewall.", { text: "In the cloud firewall, change the source of the rule for TCP 22 to your own address. On the server, put in your address first, or you lock yourself out:", code: "sudo ufw allow from YOUR.ADDRESS to any port 22 proto tcp\nsudo ufw delete allow OpenSSH" }, "Limit port 22");
    else line(inn, "ok", 22, "The server's own SSH", n.host_ssh ? "Not reachable from the internet." : "Not running on port 22.");
    const open = [...new Set([...n.reach_open ?? [], ...(r?.listens ?? []).filter(l => l.state === "open").map(l => l.port)])].filter(p => p !== 22 && p !== port).sort((a, b) => a - b);
    for (const p of open) line(inn, "risk", p, SERVICES[p] ?? USUAL[p] ?? "Another program", SERVICES[p] ? "Open to the internet. This should not be public." : "Open to the internet. Close it unless you mean it to be public.", closePort(p), SERVICES[p] ? `Close port ${p}` : "");
    if (r?.spare) {
      if (r.spare_open === r.spare) line(inn, "risk", "All others", "Firewall", `Probably no firewall: ${r.spare} unused ports picked at random could all be reached.`, { text: "Set the cloud firewall to block all incoming connections except those you allow. On the server, allow your own SSH port first, or you lock yourself out:", code: `sudo ufw allow 22/tcp${wanted && port ? `\nsudo ufw allow ${port}/tcp` : ""}\nsudo ufw default deny incoming\nsudo ufw enable` }, "Add a firewall");
      else if (r.spare_open) line(inn, "risk", "All others", "Firewall", `${r.spare_open} of ${r.spare} unused ports could be reached, so a wide range is open.`, { text: "Look for an inbound rule with a range of ports, and allow single ports instead.", code: "" }, "Check the firewall");
      else line(inn, "ok", "All others", "Firewall", `Closed: none of ${r.spare} unused ports picked at random could be reached.`);
    }
    const hidden = (r?.listens ?? []).filter(l => l.state === "closed" && l.port !== 22), untried = (r?.listens ?? []).filter(l => !l.state && l.port !== 22);
    if (hidden.length) line(inn, "ok", hidden.map(l => l.port).join(", "), "Other programs", "Run on the server, but cannot be reached from the internet.");
    if (untried.length) line(inn, "", untried.map(l => l.port).join(", "), "Other programs", "Run on the server. Not tried from outside, because no port of this check could be reached.");
  }
  // Between the owner's own machines.
  const gp = me.group_port, privateNet = "10.0.0.0/16";
  if (!g.others.length) line(inn, "", gp, "Between your own servers", "Not needed. Only servers in a group use this port, on your private network.");
  else if (!g.in) line(inn, "", gp, "Between your own servers", n.link_asked ? "Checking…" : `Not checked yet with ${others} in ${n.group}.`);
  else if (g.in.length === g.others.length) line(inn, "ok", gp, "Between your own servers", `Reached by all of ${others} in ${n.group}.`);
  else line(inn, "bad", gp, "Between your own servers", `Reached by ${g.in.length} of ${others} in ${n.group}. Allow it here for your private network only, never for the internet.`, openPort(gp, privateNet), `Open port ${gp} privately`);

  line(out, n.online ? "ok" : "", 443, "ComputeMesh", n.online ? `Connected${n.ping_ms ? `, ${n.ping_ms} ms` : ""}.` : "Offline: the server does not call in. Is it switched on, and may it connect out on TCP 443?", n.online ? null : letOut(443), "");
  const why = { dns: ["The name was not found.", letOut(53, "TCP and UDP"), "Fix DNS"], blocked: ["No answer. A firewall probably blocks it.", letOut(443), "Allow outgoing 443"], refused: ["Refused on the way, probably by a firewall.", letOut(443), "Allow outgoing 443"],
    tls: ["The certificate is not the real one. A company proxy probably opens the connection; add an exception for this address there.", null, "Look at the proxy"], failed: ["Could not connect.", letOut(443), "Allow outgoing 443"] };
  for (const o of r?.out ?? []) {
    const [text, fix, next] = why[o.error] ?? [];
    if (o.error) line(out, "bad", 443, o.name, `${o.host}: ${text}`, fix, next);
    else line(out, "ok", 443, o.name, `${o.host} answers, ${o.ms} ms.`);
  }
  if (!r?.out?.length) line(out, "", 443, "Images and models", "Not checked yet.");
  if (g.out) {
    if (g.out.length === g.others.length) line(out, "ok", gp, "Your own servers", `Reaches all of ${others} in ${n.group}.`);
    // A machine that nobody reaches has the fault itself, not the one that tries.
    else if (!g.others.some(o => !g.out.includes(o) && groupReach(o).in?.length)) line(out, "", gp, "Your own servers", `Reaches ${g.out.length} of ${others} in ${n.group}. The incoming rule on the other side comes first: see the servers it does not reach.`);
    else line(out, "bad", gp, "Your own servers", `Reaches ${g.out.length} of ${others} in ${n.group}. Not ${g.others.filter(o => !g.out.includes(o)).map(o => `${short(o.owner)} #${o.id}`).join(", ")}. Look at the incoming rule there, and at the outgoing one here.`, letOut(gp), `Allow outgoing ${gp}`);
  }
  return { in: inn, out, all: [...inn, ...out] };
}
const netTrouble = n => netLines(n).all.filter(l => l.next && l.tone);
const isChecking = n => n.reach_asked && n.online;

function netRow(l) {
  const li = el("li"), text = el("div"), state = { ok: "OK", bad: "Does not work", risk: "To check" }[l.tone];
  text.append(el("strong", l.what), el("span", l.text));
  if (l.fix) {
    const d = el("details");
    d.append(el("summary", "How to fix it"), el("p", l.fix.text));
    d.dataset.key = `${l.port} ${l.what}`;
    if (l.fix.code) d.append(el("pre", l.fix.code));
    text.append(d);
  }
  li.append(el("code", String(l.port)), text, state ? chip(state, { ok: "green", bad: "red", risk: "amber" }[l.tone]) : el("span"));
  return li;
}
// Redrawn only on a change, so an open explanation stays open.
function drawLines(list, lines) {
  const now = JSON.stringify(lines);
  if (list.dataset.shown === now) return;
  const open = [...list.querySelectorAll("details[open]")].map(d => d.dataset.key);
  list.dataset.shown = now;
  list.replaceChildren(...lines.map(netRow));
  for (const d of list.querySelectorAll("details")) d.open = open.includes(d.dataset.key);
}

function drawNetwork(n) {
  const f = $("shareForm").elements;
  $("netFacts").replaceChildren(...[
    ["Public address", n.public_ip ? `${n.public_ip}, ${n.public_direct ? "the server's own" : "of a router or cloud network in front of it"}` : n.online ? "None. That is fine for normal jobs; only SSH and web apps need one." : "Not known while offline"],
    ["Last check", n.reach_at ? when(n.reach_at) : "None yet"]].flatMap(([k, v]) => [el("dt", k), el("dd", v)]));
  const wanted = f.netmode.value !== "private", lines = netLines(n, +f.sshport.value || n.ssh_port || 22001, wanted), bad = lines.all.filter(l => l.tone === "bad").length, risk = lines.all.filter(l => l.tone === "risk").length;
  drawLines($("netIn"), lines.in);
  drawLines($("netOut"), lines.out);
  $("useAddress").hidden = !n.public_ip || f.sshhost.value.trim() === n.public_ip;
  $("useAddress").textContent = `Use ${n.public_ip}`;
  $("reachCheck").disabled = isChecking(n) || !n.online;
  $("reachCheck").textContent = isChecking(n) ? "Checking…" : n.reach ? "Check again" : "Check now";
  const said = !n.online ? ["", "The server is offline, so it cannot be checked now."] : isChecking(n) ? ["", "Checking incoming and outgoing connections. This takes up to 20 seconds."]
    : reachFor === n.id && !n.reach ? ["bad", "The server did not answer. Its agent may not have updated itself yet."] : !n.reach ? ["", "Not checked yet."]
    : bad ? ["bad", `${plural(bad, "thing")} ${bad === 1 ? "does" : "do"} not work${risk ? `, and ${risk} to check` : ""}. See below how to fix it.`] : risk ? ["ok", `Everything needed works. ${plural(risk, "setting")} to check, below.`] : ["ok", "Everything needed works, and nothing else to check was found open."];
  [$("reachNote").className, $("reachNote").textContent] = ["reach " + said[0], said[1]];
}
// The agent has found the address already, so nobody has to type it.
for (const r of $("shareForm").elements.netmode) r.addEventListener("change", () => {
  const n = nodes.find(n => n.id === sharing), f = $("shareForm").elements;
  if (!n?.public_ip || f.netmode.value === "private" || f.sshhost.value.trim()) return;
  f.sshhost.value = n.public_ip;
  f.sshport.value ||= n.reach === "open" ? n.reach_port : 22001;
});
$("useAddress").onclick = () => {
  const n = nodes.find(n => n.id === sharing), f = $("shareForm").elements;
  if (!n) return;
  f.sshhost.value = n.public_ip;
  f.sshport.value ||= n.reach === "open" ? n.reach_port : 22001;
  if (f.netmode.value === "private") f.netmode.value = "restricted";
  $("shareForm").dataset.edited = "1";
  drawShare();
};
$("reachCheck").onclick = async () => {
  const id = sharing;
  $("shareError").textContent = "";
  $("reachCheck").disabled = true;
  try {
    await api(`/v1/nodes/${id}/check`, { method: "POST", body: JSON.stringify({ port: +$("shareForm").elements.sshport.value || 22001 }) });
    reachFor = id;
    await refresh();
  } catch (e) { $("shareError").textContent = e.message; $("reachCheck").disabled = false; }
};

// The last check, and work the owner plans.
let careFor = 0;
const localTime = t => { const d = new Date(t); return new Date(d - d.getTimezoneOffset() * 6e4).toISOString().slice(0, 16); };
function drawCare(n) {
  const c = n.check, f = $("shareForm").elements, plan = planText(n) ? n.maintenance : null, key = `${n.id} ${plan?.from ?? ""} ${plan?.to ?? ""}`;
  $("checkFacts").replaceChildren(...(c ? [
    ["Last check", when(n.checked_at)], ["Test job", c.ok ? `Worked, ${c.start_s} s` : "Did not work: " + c.error],
    ...n.gpus ? [["Graphics card in the job", c.gpu || "Not seen"]] : [],
    ["Writing to the disk", c.disk_mb_s ? `${c.disk_mb_s} MB/s` : "Not measured"], ["Download from this server", c.download_mbit ? `${c.download_mbit} Mbit/s` : "Not measured"],
  ] : [["Last check", "None yet"]]).flatMap(([k, v]) => [el("dt", k), el("dd", v)]));
  $("checkNow").disabled = n.check_asked;
  $("checkState").textContent = n.check_asked ? n.online ? "Asked for. It starts when no job runs on the machine and takes a few minutes." : "Asked for. It starts when the machine is back online." : "";
  $("maintNow").hidden = !plan;
  $("maintNow").textContent = planText(n);
  $("maintSave").textContent = plan ? "Change" : "Announce";
  $("maintCancel").hidden = !plan;
  if (careFor === key) return; // keep what is being typed
  careFor = key;
  const from = plan ? new Date(plan.from) : new Date(Math.ceil((Date.now() + 25 * 36e5) / 36e5) * 36e5);
  f.maintfrom.value = localTime(from);
  f.maintto.value = localTime(plan ? plan.to : +from + 2 * 36e5);
  f.maintnote.value = plan?.note ?? "";
}
const care = async (path, body) => {
  $("shareError").textContent = $("shareSaved").textContent = "";
  try {
    await api(`/v1/nodes/${sharing}/${path}`, { method: "POST", body: JSON.stringify(body) });
    await refresh();
    return true;
  } catch (e) { $("shareError").textContent = e.message; }
};
$("checkNow").onclick = () => care("test", {});
$("maintSave").onclick = async () => {
  const f = $("shareForm").elements;
  if (!f.maintfrom.value || !f.maintto.value) return void ($("shareError").textContent = "Fill in when it starts and ends.");
  if (await care("maintenance", { from: new Date(f.maintfrom.value), to: new Date(f.maintto.value), note: f.maintnote.value })) $("shareSaved").textContent = "Announced. Partners who can use this machine are told.";
};
$("maintCancel").onclick = async () => { if (await care("maintenance", { cancel: true })) $("shareSaved").textContent = "Cancelled. Partners are told."; };

function drawControl(n, l) {
  const back = l && !l.removing, over = l && !left(l.at), box = (id, ...parts) => $(id).replaceChildren(...parts);
  $("takeText").textContent = l?.removing ? "This machine is being removed."
    : back ? over ? `The machine is yours: only your company's jobs start here.${n.run && !n.run.own ? " A partner's On demand job finishes first." : ""}`
      : !me.on_demand ? "Partners see the countdown. Their jobs stop at the end and move to other machines." : "Partners see the countdown. Their Spot jobs stop at the end, On demand jobs finish first."
      : !me.on_demand ? "Partners see a 2 minute countdown. Then their jobs stop and move to other machines, and no new ones start until you share it again. Your own jobs go on." : "Partners see a 2 minute countdown. Then their Spot jobs stop, On demand jobs finish, and no new ones start until you share it again.";
  box("takeAct", ...l?.removing ? [] : back ? [...over ? [] : [countdown(l.at)], button(over ? "Share again" : "Keep sharing", () => reclaim(n, { cancel: true }))] : [button("Take back", () => askReclaim(n))]);
  $("removeText").textContent = l?.removing ? "All its jobs stop at the end of the countdown and move to other machines."
    : "The machine leaves ComputeMesh after a 2 minute countdown. All jobs on it stop then.";
  box("removeAct", ...l?.removing ? [countdown(l.at), button("Keep machine", () => keepNode(n))] : [button("Remove machine", () => removeNode(n), "ghost danger")]);
}

// What the form shows follows what is chosen in it, saved or not.
function drawShareFields(n) {
  const f = $("shareForm").elements, market = f.who.value === "market", spot = f.plan.value === "spot";
  $("planBox").hidden = !market || !me.on_demand;
  $("priceBox").hidden = !market || !me.pricing || !canManage();
  $("priceLabel").textContent = !me.on_demand ? "Price" : spot ? "Spot" : "On demand";
  $("spotField").hidden = spot;
  $("podsBox").hidden = n.batch_only || !canManage() || (n.online && !n.pods && !n.ssh_host);
  $("partnerShell").hidden = !market;
  $("netFields").hidden = f.netmode.value === "private";
  $("oldAgent").hidden = f.netmode.value !== "restricted" || n.firewall;
  $("bookBox").hidden = !market || !me.pricing || !me.company || !canManage();
  $("tryBox").hidden = !market || n.confidential || !canManage();
  $("bookPrices").hidden = !f.bookable.checked || !!n.schedule;
  drawSameType(n);
  $("bookNote").textContent = n.schedule ? "This machine runs only at certain hours, so it cannot be booked." : f.bookable.checked ? `For comparison: ${eur((Math.round((+f.price.value || 0) * EURO)) * 24)} is what a full day costs at your hourly price.${f.bookauto.checked ? "" : " You accept or decline each offer yourself, within 48 hours."}` : "Partners can only run single jobs on it.";
  $("clusterBox").hidden = !market || (spot && me.on_demand) || !n.isolated || n.batch_only || !canManage() || me.signal_only;
  $("shareSave").hidden = !canManage() || ["control", "care", "load"].includes(shareTab);
  $("shareSave").textContent = market && n.private ? "Start sharing" : !market && !n.private && (n.isolated || n.sandboxed) ? "Stop sharing" : "Save changes";
  drawEarnings();
}

function drawEarnings() {
  const f = $("shareForm").elements, share = 100 - (me.pricing?.fee_percent ?? 15), micros = v => Math.round((+v || 0) * 1e6);
  const price = micros(f.price.value), spot = f.plan.value === "both" ? micros(f.spot.value) : 0;
  const gets = p => `€${(p * share / 100 / 1e6).toFixed(4)}`;
  $("earnings").textContent = !price ? `Partners can use this machine once it has a price. You receive ${share}% of it.`
    : `You receive ${gets(price)} per busy hour${spot ? `, ${gets(spot)} for Spot` : ""} (${share}%). ${cap(billedBy())}.`;
}
const shareTyped = e => {
  if (e.target.name === "about" || e.target.name.startsWith("maint")) return;
  $("shareForm").dataset.edited = "1";
  $("shareSaved").textContent = $("shareError").textContent = "";
  const n = nodes.find(n => n.id === sharing);
  if (n) { drawShareFields(n); drawNetwork(n); }
};
$("shareForm").oninput = $("shareForm").onchange = shareTyped;
// One button saves it all, in an order that never shares a machine without its price.
$("shareForm").onsubmit = e => {
  e.preventDefault();
  const n = nodes.find(n => n.id === sharing), f = $("shareForm").elements;
  if (!n || ["control", "care", "load"].includes(shareTab)) return;
  const market = f.who.value === "market", micros = v => Math.round((+v || 0) * 1e6), spotOnly = f.plan.value === "spot"
    && (me.on_demand || $("clusterBox").hidden || !f.clusters.checked); // clusters are not lent on Spot-only machines
  const post = (what, body) => api(`/v1/nodes/${n.id}/${what}`, { method: "POST", body: JSON.stringify(body) });
  $("shareError").textContent = "";
  const stop = (tab, text, field) => { shareTab = tab; drawShare(); $("shareError").textContent = text; field.focus(); };
  const price = micros(f.price.value), spot = f.plan.value === "spot" ? 0 : micros(f.spot.value);
  if (market && me.pricing && !me.admin && !price) return stop("sharing", "Enter a price per hour first.", f.price);
  if (market && me.pricing && spot > price) return stop("sharing", "The Spot price cannot be higher than the On demand price.", f.spot);
  const booking = !$("bookBox").hidden, steps = readSteps(), group = { group_from: +f.groupfrom.value || 0, group_off: +f.groupoff.value || 0 }, auto = f.bookable.checked && f.bookauto.checked;
  if (booking && f.bookable.checked && !n.schedule) {
    const field = (days, i) => $("priceSteps").querySelector(`[data-days="${days}"]`).querySelectorAll("input")[i], high = steps.find(p => p.start && p.least > p.start), bare = steps.find(p => !p.start);
    if (high) return stop("sharing", "The lowest price cannot be more than the start price.", field(high.days, 1));
    if (auto && bare) return stop("sharing", "Accepting automatically needs a start price in this row.", field(bare.days, 0));
    if ((auto || steps.length) && steps[0]?.days !== 1) return stop("sharing", "Fill in the first row, for 1 day or more.", field(1, 0));
  }
  if (booking && f.bookable.checked && !n.schedule && !group.group_from !== !group.group_off) return stop("sharing", "A group price needs both the number of machines and the discount.", group.group_from ? f.groupoff : f.groupfrom);
  const reachable = f.netmode.value !== "private";
  if (!$("podsBox").hidden && reachable && !f.sshhost.value.trim()) return stop("network", n.public_ip ? `Choose Use ${n.public_ip}, or enter a host name.` : "No public address was found for this server. Choose Private, or enter the address if you know it.", f.sshhost);
  $("shareSave").disabled = true;
  (async () => {
    if (!market) await post("access", { private: true });
    if (f.country.value !== n.country || f.green.checked !== n.green || f.probes.checked !== n.probes || f.nodetype.value.trim() !== n.node_type)
      await post("place", { country: f.country.value, green: f.green.checked, probes: f.probes.checked, node_type: f.nodetype.value });
    if (market) await post("price", { price: me.pricing ? price : n.price, spot_price: me.pricing ? spot : n.spot_price, spot_only: spotOnly });
    if (!$("podsBox").hidden) {
      const host = reachable ? f.sshhost.value.trim() : "";
      await post("pods", { host, port: +f.sshport.value || (host ? 22001 : 0), on: market && f.partnerpods.checked, require_allow: f.netmode.value === "restricted" });
    }
    if (!$("clusterBox").hidden) await post("clusters", { on: f.clusters.checked });
    if (booking && (f.bookable.checked !== n.bookable || auto !== n.book_auto || f.sametype.checked || group.group_from !== n.group_from || group.group_off !== n.group_off || stepsKey(steps) !== stepsKey(n.book_prices)))
      await post("booking", { bookable: f.bookable.checked, auto, prices: steps, ...group, same_type: f.sametype.checked });
    if (!$("tryBox").hidden && f.trials.checked !== n.trials) await post("trials", { on: f.trials.checked });
    if (market) await post("access", { private: false });
    // A mistake in the address, the port or the firewall shows at once.
    if (!$("podsBox").hidden && reachable && n.online && (n.reach !== "open" || n.reach_port !== +f.sshport.value || n.ssh_host !== f.sshhost.value.trim())) {
      await post("check", { port: +f.sshport.value || 22001 });
      reachFor = n.id;
    }
    delete $("shareForm").dataset.edited;
    $("shareSaved").textContent = market ? "Saved. Partners can use this machine." : "Saved. Only your company can use this machine.";
    await refresh();
  })().catch(err => $("shareError").textContent = err.message).finally(() => $("shareSave").disabled = false);
};
$("publish").onclick = () => send("listing", { listed: true, about: $("shareForm").elements.about.value })
  .catch(e => $("shareError").textContent = e.message);

const blockNode = (n, reason) => run(async () => {
  await api(`/v1/nodes/${n.id}/block`, { method: "POST", body: JSON.stringify({ reason }) });
  await refresh();
});

// The owner takes a machine back after a notice period, or gives it back.
const reclaim = (n, body) => run(async () => {
  await api(`/v1/nodes/${n.id}/reclaim`, { method: "POST", body: JSON.stringify(body) });
  await refresh();
});
async function askReclaim(n) {
  if (await ask({ title: `Take back ${short(n.owner)} #${n.id}?`, text: "Partners see a 2 minute countdown.", ok: "Take back", danger: breaks(n).length > 0,
    points: [...breaks(n), ...!n.run ? ["Nobody is using it now."] : [endsRun(n.run) + (n.run.own ? " It goes on." : n.run.spot ? " It stops in 2 minutes, and you are not paid for this run." : " It finishes first, and you are paid for it.")],
      "Only your company's jobs start here until you share it again."] }))
    return reclaim(n, { minutes: 2, break_booking: breaks(n).length > 0 });
}

// ---- notifications ----
const NOTICE_KINDS = { invite: ["Invitation", "+"], partner: ["Partner", "+"], check: ["Machine check", "!"], join: ["New server", "+"], maintenance: ["Maintenance", "⚒"], free: ["Machine free", "✓"], credit: ["Low credit", "€"], certificate: ["Certificate", "◆"], profile: ["Company profile", "◆"],  logo: ["Logo", "◆"], booking: ["Booking", "▦"], sshkey: ["SSH key added", "+"], price: ["Price change", "€"], stopped: ["Job stopped", "!"], ending: ["Machine leaving", "↩"], reclaimed: ["Machine taken back", "↩"] };
const NOTICE_PAGES = { invite: ["Open partners", "#/partners"], partner: ["Open partners", "#/partners"], booking: ["Open bookings", "#/market/bookings"], free: ["Open marketplace", "#/market"], credit: ["Open billing", "#/billing"], certificate: ["Open your offer", "#/market/offer"], check: ["Open hardware", "#/hardware"], join: ["Open hardware", "#/hardware"] };
let noticeTab = "all";
function drawNotices() {
  const list = inbox.notices ?? [], prices = me.consumer ? inbox.prices ?? [] : [], unread = list.filter(n => !n.read);
  // A price without an answer still counts after its notice was read.
  const waiting = unread.length || prices.length;
  $("nNotices").textContent = waiting > 99 ? "99+" : waiting;
  $("nNotices").hidden = !waiting;
  $("readAll").disabled = !unread.length;
  $("priceBoxes").hidden = !prices.length;
  $("priceAsks").replaceChildren(...prices.map(p => {
    const from = offers.find(o => o.id === p.node_id)?.company;
    const spot = p.new_spot_price !== p.new_price || p.spot_price !== p.price ? ` Spot: ${price2(p.spot_price)} → ${price2(p.new_spot_price)}.` : "";
    return taskRow(`${from ? org(from) + ", machine" : "Machine"} #${p.node_id}: ${price2(p.price)} → ${price2(p.new_price)} per hour`,
      `You keep paying the old price until you accept.${spot}`,
      me.company_admin || !me.company ? button("Accept new price", () => acceptPrice(p), "") : el("span", "Your company admin can accept it", "muted"));
  }));
  tabs($("noticeTabs"), [["all", "All", list.length], ["unread", "Unread", unread.length]], noticeTab, t => { noticeTab = t; drawNotices(); });
  const day = t => {
    const days = Math.round((new Date().setHours(0, 0, 0, 0) - new Date(t).setHours(0, 0, 0, 0)) / 864e5);
    return days < 1 ? "Today" : days < 2 ? "Yesterday" : days < 7 ? "This week" : "Earlier";
  };
  const shown = noticeTab === "unread" ? unread : list, out = [];
  let group = "", ul;
  for (const n of shown) {
    if (day(n.created_at) !== group) {
      group = day(n.created_at);
      out.push(el("h3", group), ul = el("ul", "", "notices"));
    }
    const [heading, icon] = NOTICE_KINDS[n.kind] ?? ["Update", "i"], li = el("li", "", n.read ? "" : "unread"), words = el("div");
    const job = me.consumer && /^Job #(\d+)/.exec(n.text)?.[1];
    words.append(el("strong", n.title || heading), el("p", n.text), since(n.created_at));
    li.append(el("span", icon, "sign " + n.kind), words, ...(job ? [button("Open job", () => { location.hash = "#/jobs/" + job; })] : n.kind in NOTICE_PAGES ? [button(NOTICE_PAGES[n.kind][0], () => { location.hash = NOTICE_PAGES[n.kind][1]; })] : []));
    if (!n.read) {
      // Whoever clicks it has seen it. The keyboard gets a button where there is no other.
      if (li.lastChild === words) li.append(button("Mark as read", () => {}));
      li.onclick = () => run(() => readNotice(n));
    }
    ul.append(li);
  }
  $("noticeList").replaceChildren(...(out.length ? out : [blank(list.length ? "You have read everything" : "No notifications yet",
    list.length ? "New ones appear here." : "You are told here when a price changes, or when a job loses its machine.")]));
}
async function readNotice(n) {
  n.read = true;
  drawNotices();
  await api("/v1/notices/read", { method: "POST", body: JSON.stringify({ id: n.id }) });
  await refresh();
}
async function acceptPrice(p) {
  try {
    await api(`/v1/prices/${p.node_id}/accept`, { method: "POST", body: JSON.stringify(p) });
    $("noticeError").textContent = "";
  } catch (e) { $("noticeError").textContent = "The price changed again. Check the new one."; }
  await refresh();
}
$("readAll").onclick = () => run(async () => { await api("/v1/notices/read", { method: "POST", body: "{}" }); await refresh(); });
$("noticeSettings").onclick = () => { settingsTab = "notifications"; location.hash = "#/settings"; };

const offerPrice = o => !me.on_demand ? hourly(o.price) : o.spot_only ? `Spot ${hourly(o.price)}` : hourly(o.price) + (o.spot_price ? ` · Spot ${hourly(o.spot_price)}` : "");
// A machine its provider takes away stays in view until it is gone.
const leavesIn = o => left(o.ends_at) ? words("sub ending-text", "Leaves in ", countdown(o.ends_at)) : el("span", "Taken back. Your On demand job finishes first.", "sub ending-text");

// Partners' machines are not yours to manage, so they are listed apart.
// Partner machines that reached each other in their owner's last check. Consumers
// see a number: the owner's name for the group stays private.
const linkedTo = o => o?.partner && o.connected ? offers.filter(x => x.partner && x.connected?.group === o.connected.group && x.company === o.company) : [];
function groupLine(o) {
  const list = linkedTo(o), net = o?.connected, able = list.filter(x => x.connected.jobs).length;
  if (list.length < 2) return [];
  const line = el("span", `Group ${net.group} · ${list.length} servers connected${net.mbps ? ` · ${speedText(net.mbps)} measured` : ""} on ${onDay(net.at)}${able === list.length ? "" : able > 1 ? ` · ${able} can run one job together` : " · cannot run one job together"}`, "sub linked");
  line.title = "They stand in one private network. Their agents checked it once, on that day.";
  return [line];
}
// Machines of o's group that one job can run on together, of the same type and free then.
function teamFree(o, from, days) {
  if (!o?.connected?.jobs || !o.bookable) return [];
  const kind = kindOf(o);
  return linkedTo(o).filter(x => x.connected.jobs && x.bookable && !x.booking_id && !x.ends_at && kindOf(x) === kind && (x.id === o.id || !working(x)) && freeThen(x, from, days));
}
function bookGroup(o) {
  const free = canBook() ? teamFree(o, new Date(), 30) : [], count = Math.min(free.length, 50);
  if (count < 2 || !free.includes(o)) return [];
  const b = button(`Book ${count} together`, () => showDeal({ machine: o, start: null, days: 30, count, together: true }));
  b.title = `${count} of this group are the same type and free for the next 30 days. One job can run on all of them.`;
  return [b];
}
// Keeps the machines of a group next to each other, where its first one stands.
function besideGroup(list, offerOf) {
  const key = m => linkedTo(offerOf(m)).length > 1 ? offerOf(m).connected.group : m, groups = new Map();
  for (const m of list) groups.set(key(m), [...groups.get(key(m)) ?? [], m]);
  return [...groups.values()].flat();
}

function drawPartnerNodes() {
  const list = besideGroup(me.consumer ? offers.filter(o => o.partner) : [], o => o);
  $("partnerCard").hidden = !list.length;
  rows($("partnerNodes"), list, o => {
    const size = el("td", `${o.cpu} CPU · ${amount(o.mem_mb)}${o.gpus ? " · " + o.gpus + " GPU" : ""}`);
    if (cardText(o)) size.append(el("span", cardText(o), "sub"));
    size.append(...groupLine(o));
    const actions = o.ends_at ? el("td") : cell(button("Deploy", () => openDeploy(0, o.id)));
    if (o.booking_id) actions.append(button("Open booking", () => openBooking(o.booking_id)));
    else if (o.bookable && canBook()) actions.append(button("Book", () => askToBook(o)), ...bookGroup(o));
    const state = cell(badge(o.busy ? "busy" : "online"));
    actions.className = "right partnerActions";
    if (o.ends_at) state.append(leavesIn(o));
    return [identityCell(`Machine #${o.id}`, org(o.company), o.company), state, size, tagCell(o),
      el("td", o.booking_id ? "Booked by you" : o.price ? offerPrice(o) : "–"), el("td", o.ssh ? "Offered" : "Not offered"), actions];
  });
}

// ---- groups: machines in one private network ----
const speedText = m => !m ? "" : m >= 1000 ? `${+(m / 1000).toFixed(1)} Gbit/s` : `${Math.round(m)} Mbit/s`;
const answerText = ms => `${ms < 1 ? ms.toFixed(2) : +ms.toFixed(1)} ms`;
const CHECK_TIME = 12e4; // as long as the server waits for results
function drawGroups() {
  const own = nodes.filter(ownMachine), groups = new Map();
  for (const n of own) if (n.group) groups.set(n.group, [...groups.get(n.group) ?? [], n]);
  $("groupsCard").hidden = own.length < 2 && !groups.size;
  $("addGroup").hidden = !canManage();
  $("groupList").replaceChildren(...[...groups].sort(([a], [b]) => a.localeCompare(b)).map(([name, list]) => {
    const box = el("section", "", "group"), top = el("div", "", "head"), words = el("div"), asked = list[0].link_asked, all = list.every(n => n.connected);
    const goesOn = asked && Date.now() - new Date(asked) < CHECK_TIME && !all && list.some(n => n.links.length < list.length - 1);
    const state = all ? chip("All connected", "green") : goesOn ? chip("Checking…", "blue") : asked ? chip("Not all connected", "red") : chip("Not checked");
    const title = el("h3", name + " ");
    title.append(state);
    words.append(title, el("span", [plural(list.length, "machine"), asked && `checked ${when(asked)}`, all && list[0].connected.mbps && `${speedText(list[0].connected.mbps)} measured`, all && `partners see it as Group ${list[0].connected.group}`].filter(Boolean).join(" · "), "sub"));
    const act = el("div", "", "row-actions");
    if (canManage()) {
      const check = button("Check private network", () => run(async () => {
        await api("/v1/groups/check", { method: "POST", body: JSON.stringify({ name }) });
        await refresh();
      }));
      check.disabled = goesOn || list.length < 2;
      act.append(check, button("Edit", () => editGroup(name, list)));
    }
    top.append(words, act);
    box.append(top);
    if (asked) {
      const scroll = el("div", "", "scroll"), table = el("table"), head = el("thead"), hr = el("tr"), body = el("tbody");
      hr.append(...["Machine", "Reaches", "Slowest answer", "Speed to one other"].map(t => el("th", t)));
      head.append(hr);
      rows(body, list, n => {
        const good = n.links.filter(l => l.ok), bad = list.filter(o => o.id !== n.id && !good.some(l => l.id === o.id));
        const reaches = el("td", `${good.length} of ${list.length - 1}`);
        if (bad.length && !goesOn) reaches.append(el("span", `Not ${bad.map(o => `${short(o.owner)} #${o.id}`).join(", ")}`, "sub blocked-why"));
        return [el("td", `${short(n.owner)} #${n.id}`), reaches, el("td", good.length ? answerText(Math.max(...good.map(l => l.ms))) : "–"), el("td", speedText(Math.max(0, ...good.map(l => l.mbps))) || "–")];
      }, "");
      table.append(head, body);
      scroll.append(table);
      box.append(scroll);
      if (!all && !goesOn) box.append(el("p", "Is every machine online, with an up-to-date agent that runs on the machine itself and not in a container? Then allow TCP connections between these machines in their firewall, only for your private network. Nothing has to be open to the internet.", "muted"));
    }
    return box;
  }));
  if (!groups.size) $("groupList").append(el("p", "No group yet.", "muted"));
}
let oldGroup = "";
function editGroup(name = "", list = []) {
  oldGroup = name;
  const f = $("groupForm").elements;
  $("groupTitle").textContent = name ? "Edit group" : "New group";
  f.name.value = name;
  $("groupError").textContent = "";
  $("groupPicks").replaceChildren(...nodes.filter(ownMachine).map(n => {
    const label = el("label", "", "check"), box = el("input");
    Object.assign(box, { type: "checkbox", value: n.id, checked: list.some(o => o.id === n.id) });
    label.append(box, ` ${short(n.owner)} #${n.id} · ${sizeOf(n)}${n.group && n.group !== name ? ` · now in ${n.group}` : ""}`);
    return label;
  }));
  $("groupDialog").showModal();
}
$("addGroup").onclick = () => editGroup();
$("groupForm").onsubmit = async e => {
  e.preventDefault();
  const name = e.target.elements.name.value.trim(), ids = [...$("groupPicks").querySelectorAll("input:checked")].map(i => +i.value);
  const save = (name, node_ids) => api("/v1/groups", { method: "POST", body: JSON.stringify({ name, node_ids }) });
  if (!ids.length && !oldGroup) return void ($("groupError").textContent = "Choose at least two machines.");
  if (ids.length === 1) return void ($("groupError").textContent = "Choose at least two machines, or none to end the group.");
  if (name !== oldGroup && nodes.some(n => ownMachine(n) && n.group === name)) return void ($("groupError").textContent = "You have a group with this name.");
  try {
    if (ids.length) await save(name, ids);
    if (oldGroup && (oldGroup !== name || !ids.length)) await save(oldGroup, []); // renamed, or ended
    $("groupDialog").close();
    await refresh();
  } catch (err) { $("groupError").textContent = err.message; }
};

function drawHardware() {
  drawPartnerNodes();
  drawGroups();
  const online = nodes.filter(n => n.online && !n.paused && !n.blocked), busy = online.filter(n => n.run);
  $("hwKpis").replaceChildren(
    kpi("Machines online", `${online.length} / ${nodes.length}`, plural(nodes.length - online.length, "machine") + " offline, paused or blocked"),
    kpi("In use now", `${busy.length} / ${online.length}`, `${sum(online, "cpu")} CPUs, ${amount(sum(online, "mem_mb"))}${sum(online, "gpus") ? `, ${plural(sum(online, "gpus"), "GPU")}` : ""} online`),
    ...(me.pricing && !me.admin ? [kpi("Earned in 24 hours", euro(sum(nodes, "earned_day")), "From finished jobs, after the fee")] : [kpi("GPUs online", String(sum(online, "gpus")), "Available for AI jobs")]),
    kpi("Shared with partners", String(nodes.filter(n => sharingState(n).tone === "shared").length), [...new Set(nodes.flatMap(n => n.partners))].map(org).join(", ") || "No partner yet"));
  const mayPick = nodes.filter(n => ownMachine(n) && canManage() && !n.blocked);
  for (const id of picked) if (!mayPick.some(n => n.id === id)) picked.delete(id);
  $("pickAll").checked = mayPick.length > 0 && picked.size === mayPick.length;
  $("pickAll").disabled = !mayPick.length;
  $("pickAll").onchange = e => { picked.clear(); if (e.target.checked) mayPick.forEach(n => picked.add(n.id)); drawHardware(); };
  $("pickBar").hidden = !picked.size;
  $("pickCount").textContent = `${plural(picked.size, "server")} chosen`;
  rows($("nodes"), paged("nodePager", "nodes", [...nodes].sort((a, b) => !!b.join_code - !!a.join_code), 25, drawHardware), n => {
    const name = el("td", "", "name"), l = leaving(n), manage = ownMachine(n) && canManage(), pick = el("input");
    Object.assign(pick, { type: "checkbox", checked: picked.has(n.id), disabled: !mayPick.includes(n), ariaLabel: `Choose ${short(n.owner)} #${n.id}` });
    pick.onchange = () => { pick.checked ? picked.add(n.id) : picked.delete(n.id); drawHardware(); };
    name.append(`${short(n.owner)} #${n.id}`, el("span", [n.group && `Group ${n.group}`, n.country && countryName(n.country)].filter(Boolean).join(" · "), "sub"));
    if (n.green) name.append(leaf());
    name.title = [level(n), n.added_by && "Added by " + n.added_by, n.country && whereFrom(n)].filter(Boolean).join(" · ");
    const state = cell(badge(nodeState(n)));
    if (l) state.append(!left(l.at) ? el("span", "Taken back", "sub") : words("sub ending-text", l.removing ? "Removed in " : "Yours in ", countdown(l.at)));
    if (n.run) state.append(el("span", runNow(n.run), "sub"));
    const booked = (n.booked ?? [])[0];
    if (booked) state.append(el("span", n.booked_by ? `Booked by ${org(n.booked_by)} until ${when(booked.to)}` : `Booked from ${when(booked.from)}`, "sub"));
    if (planText(n)) state.append(el("span", planText(n), "sub ending-text"));
    const size = el("td", n.gpus ? `${n.gpus} GPU${n.gpu_model ? "" : " · " + n.cpu + " CPU"}` : `${n.cpu} CPU · ${amount(n.mem_mb)}`);
    if (n.gpus && n.gpu_model) size.replaceChildren(cardText(n));
    size.append(el("span", n.gpus ? `${n.cpu} CPU · ${amount(n.mem_mb)}` : `${amount(n.disk_mb)} disk`, "sub"));
    if (n.schedule) size.append(el("span", `Jobs start ${hoursText(n.schedule)}`, "sub"));
    if (n.confidential_hw) size.append(hardwareLabel(n));
    const s = sharingState(n), price = el("td", "", "priceCell"), next = cell(nextStep(n, manage));
    price.append(el("span", s.label, "badge " + s.tone), ...!n.private && n.price ? [el("span", `${price2(n.price)}/h`, "amount")] : []);
    if (me.on_demand && !n.private && n.price) price.append(el("span", n.spot_only ? "Spot only" : `Spot ${price2(n.spot_price || n.price)}`, "sub"));
    const net = cell(netChip(n));
    net.append(el("span", n.public_ip ? `${n.public_ip}${n.public_direct ? "" : ", behind a router or cloud firewall"}` : n.online ? "No public address" : "", "sub"));
    if (offersSSH(n)) net.append(el("span", `SSH${offersWeb(n) ? " and web apps" : ""} on port ${n.ssh_port}`, "sub"));
    const menu = dots("machine " + n.id, () => [
      // Only people who run jobs can deploy or see them.
      ...(me.consumer && ownMachine(n) && !n.blocked && takesForms(n) ? [["Deploy to this machine", () => openDeploy(0, n.id)]] : []),
      ...(me.consumer && ownMachine(n) ? [["View its jobs", () => { statusTab = "all"; $("search").value = `${n.owner} #${n.id}`; at.jobs = 1; location.hash = "#/jobs"; reloadJobs(); }]] : []),
      ...(manage ? [["Network…", () => openShare(n.id, "network")], ["Details and location…", () => openShare(n.id, "place")], ["Check and maintenance…", () => openShare(n.id, "care")]] : []),
      ...(me.admin && n.country ? [[n.verified ? "Remove location check" : "Mark location verified", () => run(async () => {
        await api(`/v1/nodes/${n.id}/verify`, { method: "POST", body: JSON.stringify({ verified: !n.verified }) });
        await refresh();
      })]] : []),
      ...(ownMachine(n) && canManage() ? [n.remove_at ? ["Keep machine", () => keepNode(n)] : n.reclaim_at ? ["Share again", () => reclaim(n, { cancel: true })] : ["Take back…", () => askReclaim(n)]] : []),
      ...(ownMachine(n) ? [...n.partners.map(c => [`Stop sharing with ${org(c)}`, () => setPartner(n.id, c, false), { danger: true }])] : []),
      ...(me.admin ? [n.blocked ? ["Unblock machine", () => blockNode(n, "")] : ["Block machine…", () => {
        const reason = prompt("Why is this machine blocked? Its owner sees this.")?.trim();
        if (reason) return blockNode(n, reason);
      }, { danger: true }]] : []),
      ...(canManage() && !n.remove_at ? [["Remove machine…", () => removeNode(n), { danger: true }]] : []),
      ["Copy machine name", () => navigator.clipboard.writeText(n.owner)],
    ]);
    if (ownMachine(n)) menu.prepend(button("Manage", () => openShare(n.id)));
    menu.className = "right nowrap";
    return [cell(pick, "pickCell"), name, state, size, tagCell(n), net, price, next, menu];
  }, "No servers yet. Choose Add servers.");
}

const picked = new Set(); // servers chosen in the list

function netChip(n) {
  if (isChecking(n)) return chip("Checking…", "blue");
  const found = netTrouble(n), bad = found.some(l => l.tone === "bad");
  return !n.reach && !found.length ? chip("Not checked") : !found.length ? chip("OK", "green") : bad ? chip(`${found.filter(l => l.tone === "bad").length} not working`, "red") : chip(`${found.length} to check`, "blue");
}

// The one thing an owner should do next about a machine. What stops it from
// working comes first, then what stops it from earning.
function nextStep(n, manage) {
  const s = sharingState(n), say = (text, why = "") => { const d = el("div", text, "nextStep"); if (why) d.append(el("span", why, "sub wide")); return d; };
  const act = (label, tab, why) => { if (!manage) return say(label, why); const d = say(""); d.append(button(label, () => openShare(n.id, tab), "")); if (why) d.append(el("span", why, "sub wide")); return d; };
  if (n.join_code) {
    const d = el("div", "", "nextStep");
    d.append(joinNumber(n.join_code), el("span", "Is it the same on the server's screen?", "sub wide"));
    if (mayApprove() && ownMachine(n)) d.append(actionsRow(button("Approve", () => approveNode(n), ""), button("Remove", () => turnAway(n), "ghost danger")));
    d.append(el("span", `Joined from ${n.join_from || "an unknown address"}${n.added_by ? `, command by ${n.added_by}` : ""}.`, "sub wide"));
    return d;
  }
  if (n.blocked) return say("Blocked by the operator", n.blocked);
  if (leaving(n)) return say("–");
  if (!n.online) return act("Bring it online", "network", "It does not call in.");
  const found = netTrouble(n), bad = found.find(l => l.tone === "bad"), risk = found.find(l => l.tone === "risk");
  if (bad) return act(bad.next, "network", `${bad.what} (${bad.port})`);
  if (n.check && !n.check.ok) return act("Look at the test", "care", "The test job did not work.");
  if (risk) return act(risk.next, "network", `${risk.what} (${risk.port})`);
  if (!n.isolated && !n.sandboxed) return say("Ready for your own jobs", "To share it, install gVisor. See Supported platforms in the documentation.");
  if (me.pricing && !n.private && !n.price) return act("Set a price", "sharing", s.text);
  if (n.private) return !manage || !me.company && !me.admin ? say("Nothing to do", s.text) : act("Set price and share", "sharing", s.text);
  if (!n.country) return act("Set the country", "place", "Consumers can choose by it.");
  if (s.label === "Not published" || s.label === "Action needed") return act(s.label === "Not published" ? "Publish your company" : "Answer requests", "sharing", s.text);
  return say(s.tone === "shared" ? "✓ Nothing to do" : "Nothing to do", s.text);
}

// ---- a new server waits for its company ----
const mayApprove = () => !me.company || me.company_admin;
const joinNumber = code => { const box = el("div", "Number", "joinNumber"); box.append(el("strong", code)); return box; };
async function approveNode(n) {
  const all = nodes.filter(m => m.join_code && ownMachine(m)), name = m => `${short(m.owner)} #${m.id}`;
  const which = await ask({ title: `Approve ${name(n)}?`, text: `Its number is ${n.join_code}.`,
    points: ["Is the same number on the server's own screen?", "After you approve it, your company's jobs can run on it, and whoever controls it can read their data.", "It is not shared with partners yet."],
    choices: all.length > 1 ? [["", "Only this one", name(n)], ["all", `All ${all.length} that wait`, all.map(m => `${name(m)}: ${m.join_code}`).join(", ")]] : [], ok: "Approve" });
  if (which === false) return;
  try { for (const m of which === "all" ? all : [n]) await api(`/v1/nodes/${m.id}/approve`, { method: "POST" }); }
  finally { await refresh(); }
}
async function turnAway(n) {
  if (!await ask({ title: `Remove ${short(n.owner)} #${n.id}?`, text: "It is cut off at once and has seen nothing of yours.", points: ["If you do not know this server, somebody else has your command. Make a new one, and keep it private."], ok: "Remove", danger: true })) return;
  await api(`/v1/nodes/${n.id}/remove`, { method: "POST" });
  await refresh();
}

// ---- the same settings for several machines ----
let settingUp = [];
function openSetup(ids) {
  settingUp = [...ids];
  const list = nodes.filter(n => settingUp.includes(n.id)), able = list.filter(n => n.isolated || n.sandboxed), f = $("setupForm");
  f.reset();
  countryOptions(f.elements.country, COUNTRIES, "As it is");
  // The group they were added with: saving checks its network.
  if (list.length > 1 && list.every(n => n.group === list[0].group)) f.elements.group.value = list[0].group;
  $("setupTitle").textContent = `Set up ${plural(list.length, "server")}`;
  $("setupPrice").hidden = !me.pricing || !able.length;
  $("setupShare").hidden = !able.length || !(me.company || me.admin);
  $("setupNote").hidden = able.length === list.length;
  $("setupNote").textContent = `${plural(list.length - able.length, "server")} without a virtual machine or gVisor ${list.length - able.length === 1 ? "stays" : "stay"} private and without a price.`;
  $("setupError").textContent = "";
  $("setup").showModal();
}
$("setupForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements, list = nodes.filter(n => settingUp.includes(n.id)), price = Math.round((+f.price.value || 0) * 1e6), group = f.group.value.trim(), failed = [];
  const share = f.share.checked && !$("setupShare").hidden;
  if (share && me.pricing && !me.admin && !price && list.some(n => (n.isolated || n.sandboxed) && !n.price)) return void ($("setupError").textContent = "Enter a price: some of these servers have none yet.");
  const together = group ? [...new Set([...list, ...nodes.filter(n => ownMachine(n) && n.group === group)])] : [];
  if (group && together.length < 2) return void ($("setupError").textContent = "A group needs at least two servers.");
  $("setupSave").disabled = true;
  $("setupError").textContent = "";
  const post = (path, body) => api(path, { method: "POST", body: JSON.stringify(body) });
  for (const n of list) {
    const at = `/v1/nodes/${n.id}/`, able = n.isolated || n.sandboxed;
    try {
      const country = !n.cloud && f.country.value || n.country, node_type = f.nodetype.value.trim() || n.node_type;
      if (country !== n.country || node_type !== n.node_type) await post(at + "place", { country, green: n.green, probes: n.probes, node_type });
      if (able && price && me.pricing) await post(at + "price", { price, spot_price: Math.min(n.spot_price, price), spot_only: n.spot_only || (!me.on_demand && !n.clusters) });
      if (able && share && n.private) await post(at + "access", { private: false }); // last, so it is never shared without its price
    } catch (err) { failed.push(`${short(n.owner)} #${n.id}: ${err.message}`); }
  }
  try {
    if (group) {
      await post("/v1/groups", { name: group, node_ids: together.map(n => n.id) });
      await post("/v1/groups/check", { name: group });
    }
  } catch (err) { failed.push(`Group: ${err.message}`); }
  $("setupSave").disabled = false;
  await refresh().catch(report);
  if (failed.length) return void ($("setupError").textContent = "Not saved everywhere. " + failed.join(". "));
  picked.clear();
  $("setup").close();
  drawHardware();
  if ($("hardware").open) { showAddStep(4); watchConnect(); } // the last step
};
$("pickSetup").onclick = () => openSetup(picked);
$("pickNone").onclick = () => { picked.clear(); drawHardware(); };
$("pickCheck").onclick = () => run(async () => {
  const list = nodes.filter(n => picked.has(n.id) && n.online && !isChecking(n));
  for (const n of list) await api(`/v1/nodes/${n.id}/check`, { method: "POST", body: JSON.stringify({ port: n.ssh_port || 22001 }) });
  await refresh();
});

// Ends a pod before its time limit. Cancelling would lose what it changed in its volume.
async function finishJob(job) {
  if (!await ask({ title: `Finish ${title(job)}?`, ok: "Finish",
    points: ["It stops within seconds and the machine is free again. You pay for the time it ran.", job.volume ? `The files in /data are saved to the volume ${job.volume} first.` : "It has no volume, so its files are deleted.", ...staysPartner] })) return;
  return run(async () => { await api(`/v1/jobs/${job.id}/finish`, { method: "POST", body: "{}" }); await refresh(); });
}

// Who may connect to a running job, and who tried and was not let in.
function drawAccess(job) {
  const box = $("dAccess"), f = $("accessForm").elements;
  box.hidden = !active(job) || !(job.ssh_key || job.web_port);
  if (box.hidden) return;
  if (box.dataset.job !== String(job.id)) {
    box.dataset.job = job.id;
    delete box.dataset.edited;
    $("accessNote").textContent = "";
  }
  const list = job.allow_ips ?? [];
  // Typed values are kept: the page redraws itself every few seconds.
  if (!box.dataset.edited) f.ips.value = list.join(", ");
  $("accessState").textContent = list.length ? `Only ${list.length === 1 ? "this address" : `these ${list.length} addresses`} can connect. The machine turns all others away.`
    : "Any address can connect. Your SSH key or your sign-in is still needed.";
  $("accessBlocked").replaceChildren(...(job.blocked ?? []).map(b => {
    const li = el("li"), text = el("span");
    text.append(el("strong", b.ip), " was turned away ", since(b.at));
    li.append(text, button("Allow", () => { addTo(f.ips, b.ip); return saveAccess(); }));
    return li;
  }));
  $("accessBlocked").hidden = !job.blocked?.length;
}
async function saveAccess() {
  const box = $("dAccess"), note = (text, bad) => { $("accessNote").textContent = text; $("accessNote").className = bad ? "error" : "done"; };
  try {
    await api(`/v1/jobs/${box.dataset.job}/allow`, { method: "POST", body: JSON.stringify({ allow_ips: addresses($("accessForm").elements.ips.value) }) });
    delete box.dataset.edited;
    note("Saved. A running job follows it within seconds.");
    await drawJob(+box.dataset.job);
  } catch (e) { note(e.message, true); }
}
$("accessForm").oninput = () => { $("dAccess").dataset.edited = "1"; $("accessNote").textContent = ""; };
$("accessForm").onsubmit = e => { e.preventDefault(); return saveAccess(); };
$("accessMine").onclick = async () => {
  try { addTo($("accessForm").elements.ips, await myAddress()); $("dAccess").dataset.edited = "1"; }
  catch (e) { $("accessNote").textContent = e.message; }
};

// A folder of files: how far it is, and which machine did how much.
function drawGroup(job) {
  const parts = job.input_object ? job.parts ?? [] : [], is = (...states) => parts.filter(p => states.includes(p.state)).length;
  $("groupCard").hidden = !parts.length;
  if (!parts.length) return;
  const done = is("succeeded"), lost = is("failed", "cancelled"), running = is("running", "assigned"), waiting = is("pending"), id = job.batch_id;
  $("filesTitle").textContent = `Job group #${id}: ${done} of ${plural(parts.length, "file")} done`;
  $("groupBar").max = parts.length;
  $("groupBar").value = done;
  $("groupText").textContent = [running && `${running} running`, waiting && `${waiting} waiting for a machine`, lost && `${lost} failed or cancelled`].filter(Boolean).join(" · ")
    || `All results are in your storage, such as ${job.output_object}.`;
  const machines = new Map();
  for (const p of parts.filter(p => p.machine)) {
    const m = machines.get(p.machine) ?? { name: p.machine, done: 0, running: 0, seconds: 0 };
    m.done += p.state === "succeeded"; m.running += p.state === "running" || p.state === "assigned"; m.seconds += p.seconds ?? 0;
    machines.set(p.machine, m);
  }
  rows($("groupMachines"), [...machines.values()].sort((a, b) => b.done - a.done), m => [el("td", m.name, "name"), el("td", m.done, "right"), el("td", m.running, "right"), el("td", duration(Math.round(m.seconds)), "right")], "No machine has started yet.");
  rows($("groupRows"), parts, p => {
    const link = el("a", p.file || "#" + p.id);
    link.href = "#/jobs/" + p.id;
    return [cell(link, "name"), cell(el("span", p.state, "badge " + p.state)), el("td", p.machine || "–"), el("td", p.seconds ? duration(Math.round(p.seconds)) : "–", "right")];
  });
  $("groupActions").replaceChildren(
    ...(lost && !me.key_role ? [button(`Try ${plural(lost, "file")} again`, () => run(async () => { await post(`/v1/batches/${id}/retry`); await drawJob(job.id); }), "")] : []),
    ...(running + waiting ? [button("Cancel the rest", () => run(async () => {
      if (!await ask({ title: `Cancel ${plural(running + waiting, "job")}?`, text: "Files that are done stay in your storage. Work already done is charged.", ok: "Cancel the rest", danger: true })) return;
      await post(`/v1/batches/${id}/cancel`);
      await drawJob(job.id);
    }), "ghost danger")] : []));
}

async function drawJob(id) {
  const [job, logs] = await Promise.all([
    api("/v1/jobs/" + id).then(r => r.json()), api(`/v1/jobs/${id}/logs`).then(r => r.text())]);
  if (route().id !== id) return; // the user moved on while loading
  $("dCrumb").textContent = "#" + id;
  $("dTitle").textContent = title(job);
  $("dState").textContent = job.state;
  $("dState").className = "badge " + job.state;
  $("dWaiting").textContent = job.waiting ?? "";
  $("dWaiting").hidden = !job.waiting;
  if (job.ends_at && left(job.ends_at) && !allJobs.some(j => j.id === job.id)) { // else the bar on top says it
    $("dWaiting").replaceChildren("The provider takes this machine back. The job stops in ", countdown(job.ends_at), " and starts again on another machine. You do not pay for this run.");
    $("dWaiting").hidden = false;
  }
  $("dNotes").textContent = jobNotes(job);
  $("dNotes").hidden = !$("dNotes").textContent;
  drawGroup(job);
  run(() => drawJobLatency(job));
  const actions = job.cluster ? [] : [button("Clone and edit", () => clone(id))];
  if (job.cluster && job.state === "running") actions.push(button("Download kubeconfig", () => kubeconfig(id), ""));
  if (!active(job) && !job.network && !job.cluster && !job.nodes) actions.unshift(button("Run again", () => rerun(id), ""));
  if (job.state === "succeeded" && !job.cluster && !job.external) actions.push(button("Download result", () => download(id)));
  if (!job.input_object && job.parts?.every(p => p.state === "succeeded")) actions.push(button("Download all parts", () => downloadBatch(job.batch_id), ""));
  if (active(job)) actions.push(job.cluster ? button("Release cluster", () => release(id), "ghost danger") : button("Cancel job", () => cancelJobs([id]), "ghost danger"));
  if (job.image === NOTEBOOK && job.state === "running") actions.unshift(button("Open notebook", () => openNotebook(id), ""));
  if ((job.ssh_key || job.web_port) && job.state === "running") actions.push(button("Finish", () => finishJob(job)));
  if (job.web_port && job.web_ready && job.state === "running") actions.unshift(button("Open app", () => openWeb(id), ""));
  $("dActions").replaceChildren(...actions);
  if (job.cluster && detailTab === "yaml") detailTab = "summary";
  tabs($("dTabs"), [["summary", "Overview"], ["logs", "Logs"], ...(job.cluster ? [] : [["yaml", "YAML"]]),
    ["attempts", "Attempts", (job.history ?? []).length]], detailTab, t => { detailTab = t; return drawJob(id); });
  for (const t of ["summary", "logs", "yaml", "attempts"]) $("tab-" + t).hidden = t !== detailTab;
  const facts = [["Image", job.image], ["Size", `${job.cpu} CPU · ${amount(job.mem_mb)} memory · ${amount(job.disk_mb)} disk${job.gpus ? ` · ${job.gpus} GPU` : ""}`],
    ["Processor", job.arch], ["Time limit", duration(job.timeout_s)],
    ["Run on", job.node_id ? "Machine #" + job.node_id : "Any available machine"],
    ...(job.network ? [] : [["Runs as", !me.on_demand && job.interruptible ? "Gives way when another company takes its machine back, after a 2 minute countdown" : job.interruptible ? "Spot: the provider can take the machine back with 2 minutes' notice" : "On demand: it runs to its end when the provider takes the machine back"]]),
    ...(job.country ? [["Location", countryName(job.country)]] : []),
    ...(job.green ? [["Power", "Prefers renewable"]] : []),
    ...footprint(job)];
  if (job.cluster) facts.splice(0, 1, ["Type", "Kubernetes cluster"], ["kubectl", job.state === "running" ? `Run "mesh kube ${id}" with your server address and an access key, then use kubectl with the file it writes.` : "Available while the cluster is running"]);
  if (job.ssh_key) facts.push(["SSH", job.state === "running" && job.ssh_host
    ? `ssh -p ${job.ssh_port} pod@${job.ssh_host}`
    : ["pending", "assigned", "running"].includes(job.state) ? "The command appears here when the pod is running." : "The pod has ended."]);
  if (job.ssh_key && job.state === "running" && job.ssh_fingerprint) facts.push(["Host key", `${job.ssh_fingerprint}. ssh shows this the first time: accept only if it matches.`]);
  if (job.web_port) facts.push(["Web app", !active(job) ? "The app has ended." : job.state === "running" && job.web_ready ? `Port ${job.web_port}. Choose Open app.`
    : job.state === "running" ? "Getting its secure address. The first app on a machine can take a few minutes." : "It can be opened when the job is running."]);
  if (job.model_object) facts.push(["Model file", `${job.model_object}. ${job.keep_model ? "Stays on the machine for the next run." : "Deleted from the machine when the job ends."}`]);
  if (job.volume) facts.push(["Volume", `${job.volume}, at /data. Saved to your storage when the job ends or loses its machine.`]);
  if (job.network) facts.push(["Network access", "Yes, on your own machines"]);
  if (job.always) facts.push(["Always on", job.restarts ? `Yes, restarted ${job.restarts} times. Cancel the job to stop it.` : "Yes. Cancel the job to stop it."]);
  if (job.env?.length) facts.push(["Environment", job.env.join(", ")]);
  if (job.env_erased) facts.push(["Environment", "Erased when the job ended. Enter it again to run the job once more."]);
  $("dFacts").replaceChildren(...facts.flatMap(([k, v]) => [el("dt", k), el("dd", v)]));
  drawAccess(job);
  drawRanOn(job);
  $("dCommand").textContent = (job.command ?? []).join(" ") || "(image default)";
  $("dCommand").hidden = $("dCommand").previousElementSibling.hidden = !!job.cluster;
  // Rewrite only on change so scrolling and text selection survive refreshes.
  const set = (node, text) => { if (node.textContent !== text) node.textContent = text; };
  set($("dLogs"), logs || "No logs yet.");
  set($("dYaml"), toYaml(job));
  rows($("dHistory"), job.history ?? [], h => [el("td", short(h.machine)), el("td", h.outcome), el("td", when(h.started_at)),
    el("td", h.started_at && h.ended_at ? duration((new Date(h.ended_at) - new Date(h.started_at)) / 1000) : "–")],
    "No machine has taken this job yet.");
}
$("copyYaml").onclick = () => run(() => navigator.clipboard.writeText($("dYaml").textContent));

// ---- profile and settings ----
const displayName = () => me.full_name || me.name;
const initials = () => displayName().split(/\s+/).filter(Boolean).slice(0, 2).map(w => w[0].toUpperCase()).join("");
const roleName = () => me.admin ? "Operator" : me.consumer && me.provider ? "Consumer and provider" : me.provider ? "Provider" : me.consumer ? "Consumer" : "No role";

const facts = (list, pairs) => list.replaceChildren(...pairs.filter(p => p[1]).flatMap(([k, v]) => [el("dt", k), el("dd", v)]));

let settingsShown = false, settingsTab = "profile";

// The audit log stores requests; say what they mean.
const ACTIONS = [
  [/^POST \/v1\/admin\/signups\//, "Decided a company request"], [/^POST \/v1\/admin\/companies\/(.+)/, "Changed company "],
  [/^POST \/v1\/market\/invitations/, "Invited a company, or took it back"], [/^DELETE \/v1\/market\/invitations/, "Took back an invitation"],
  [/^POST \/v1\/team$/, "Added a person"], [/^POST \/v1\/team\//, "Changed a person’s access"],
  [/^POST \/v1\/ssh-keys/, "Added an SSH key"], [/^DELETE \/v1\/ssh-keys/, "Deleted an SSH key"],
  [/^POST \/v1\/jobs\/(\d+)\/finish/, "Finished job #"], [/^POST \/v1\/jobs\/(\d+)\/allow/, "Changed who can connect to job #"],
  [/^POST \/v1\/nodes\/(\d+)\/remove/, "Removed or kept machine #"], [/^POST \/v1\/nodes\/(\d+)\/price/, "Changed the price of machine #"],
  [/^POST \/v1\/nodes\/(\d+)\/approve/, "Approved machine #"], [/^POST \/v1\/enroll-tokens\/cancel/, "Cancelled a command to add machines"],
  [/^POST \/v1\/nodes\/(\d+)\/block/, "Blocked or unblocked machine #"],
  [/^POST \/v1\/nodes\/(\d+)\/(?:access|partners|clusters)/, "Changed sharing of machine #"],
  [/^POST \/v1\/nodes\/(\d+)\/place/, "Changed type and location of machine #"], [/^POST \/v1\/nodes\/(\d+)\/reclaim/, "Took back or shared again machine #"], [/^POST \/v1\/nodes\/(\d+)\/check/, "Checked the network of machine #"],
  [/^POST \/v1\/nodes\/(\d+)\/test/, "Asked for a check of machine #"], [/^POST \/v1\/nodes\/(\d+)\/maintenance/, "Changed maintenance of machine #"],
  [/^POST \/v1\/nodes\/(\d+)\/trials/, "Changed free tests of machine #"], [/^POST \/v1\/trials/, "Tested a machine for free"],
  [/^POST \/v1\/watches/, "Asked to be told about a free machine"], [/^DELETE \/v1\/watches/, "Stopped waiting for a free machine"], [/^POST \/v1\/billing\/warning/, "Changed the low credit message"],
  [/^(?:POST|DELETE) \/v1\/admin\/incidents/, "Changed the status page"], [/^POST \/v1\/market\/certificate$/, "Changed the data centre certificate"],
  [/^POST \/v1\/nodes\/(\d+)\/pods/, "Changed SSH and web apps of machine #"], [/^POST \/v1\/nodes\/(\d+)\/verify/, "Checked the location of machine #"],
  [/^POST \/v1\/bookings\/(\d+)\/accept/, "Accepted booking #"], [/^POST \/v1\/bookings\/(\d+)\/offer/, "Made an offer for booking #"],
  [/^POST \/v1\/bookings\/(\d+)\/decline/, "Declined or took back booking #"], [/^POST \/v1\/bookings\/(\d+)\/end/, "Ended booking #"],
  [/^POST \/v1\/groups$/, "Changed a group of machines"], [/^POST \/v1\/groups\/check$/, "Checked a private network"],
  [/^POST \/v1\/bookings$/, "Asked to book a machine"], [/^POST \/v1\/nodes\/(\d+)\/booking/, "Changed bookings of machine #"],
  [/^POST \/v1\/prices\//, "Accepted a new price"], [/^(?:POST|DELETE) \/v1\/latency/, "Changed the places for latency"],
  [/^POST \/v1\/notices\/read/, "Marked notifications as read"], [/^POST \/v1\/email/, "Changed email notifications"],
  [/^POST \/v1\/jobs\/(\d+)\/(?:open|web)/, "Opened the app of job #"],
  [/^POST \/v1\/enroll-tokens/, "Started adding a machine"], [/^POST \/v1\/jobs\/(\d+)\/cancel/, "Cancelled job #"],
  [/^POST \/v1\/jobs\/(\d+)\/rerun/, "Ran again job #"], [/^POST \/v1\/jobs/, "Deployed a job"], [/^POST \/v1\/clusters/, "Rented a cluster"],
  [/^POST \/v1\/keys/, "Created an access key"], [/^DELETE \/v1\/keys\//, "Revoked an access key"],
  [/^POST \/v1\/storage\/check/, "Tested the storage connection"], [/^POST \/v1\/storage/, "Connected storage"], [/^DELETE \/v1\/storage/, "Disconnected storage"], [/^POST \/v1\/webhook/, "Changed notifications"],
  [/^POST \/v1\/ci/, "Connected a repository"], [/^DELETE \/v1\/ci\//, "Disconnected a repository"],
  [/^POST \/v1\/billing\/credit/, "Added credit"], [/^POST \/v1\/me\/roles/, "Changed their own role"],
  [/^POST \/v1\/export/, "Downloaded the company’s data"], [/^POST \/v1\/market\/logo$/, "Changed the company logo"], [/^POST \/v1\/market\//, "Changed the marketplace"], [/^POST \/v1\/accounts/, "Created an account"]];
function describe(action) {
  for (const [pattern, text] of ACTIONS) {
    const m = action.match(pattern);
    if (m) return text + (m[1] ?? "");
  }
  return action;
}

const fileSize = n => n >= 1 << 30 ? (n / 2 ** 30).toFixed(1) + " GB" : n >= 1 << 20 ? (n / 2 ** 20).toFixed(1) + " MB" : Math.ceil(n / 1024) + " KB";
const canStorage = () => !me.company || me.company_admin || me.admin;
let bucketFiles = [], filesNote = "";

let folder = "";
function drawFiles() {
  const q = $("fileSearch").value.trim().toLowerCase();
  // Folders are the part of a name before a slash. A search looks in all of them.
  const inside = bucketFiles.filter(f => f.key.startsWith(folder)), folders = new Map(), list = [];
  if (q) list.push(...bucketFiles.filter(f => f.key.toLowerCase().includes(q)));
  else for (const f of inside) {
    const cut = f.key.indexOf("/", folder.length);
    if (cut < 0) { list.push(f); continue; }
    const name = f.key.slice(0, cut + 1), d = folders.get(name) ?? { dir: name, files: 0, size: 0 };
    d.files++; d.size += f.size;
    folders.set(name, d);
  }
  const open = to => { folder = to; at.files = 1; $("fileSearch").value = ""; drawFiles(); };
  const parts = folder.split("/").filter(Boolean);
  $("filePath").replaceChildren(...(parts.length && !q ? [button("Files", () => open(""), "link"), ...parts.flatMap((p, i) => [" / ",
    i < parts.length - 1 ? button(p, () => open(parts.slice(0, i + 1).join("/") + "/"), "link") : p])] : ["Files"]));
  rows($("files"), paged("filePager", "files", [...folders.values(), ...list], 25, drawFiles), f => f.dir ? [
    cell(button(f.dir.slice(folder.length), () => open(f.dir), "link folder"), "name"), el("td", `${plural(f.files, "file")} · ${fileSize(f.size)}`, "right muted"), el("td")]
    : [el("td", q ? f.key : f.key.slice(folder.length), "name"), el("td", fileSize(f.size), "right"), cell(button("Use in a job", () => openDeploy(0, 0, f.key)), "right")],
    filesNote || (bucketFiles.length ? "No file matches your search." : blank("The bucket is empty", "Upload files with your usual tool. They appear here when you open this page again.")));
}
$("fileSearch").oninput = () => { at.files = 1; drawFiles(); };
// What each service calls its keys, and what is needed there.
const SERVICE = {
  aws: ["Bucket name", "Access key", "Secret key", ""],
  google: ["Bucket name", "Access key", "Secret key", "In the Google Cloud console, open Cloud Storage, Settings, Interoperability, and create an HMAC key for a service account that can use only this bucket."],
  azure: ["Container name", "Storage account name", "Account access key", "This key opens the whole storage account. Create a storage account that holds nothing else."],
  other: ["Bucket name", "Access key", "Secret key", ""],
};
const GOOGLE = "https://storage.googleapis.com", azureAccount = /^https:\/\/([^.]+)\.blob\.core\.windows\.net$/i;
const serviceOf = c => !c?.endpoint ? "aws" : c.endpoint === GOOGLE ? "google" : azureAccount.test(c.endpoint) ? "azure" : "other";
const pickService = () => {
  const f = $("storageForm").elements, kind = f.service.value;
  [$("bucketLabel").textContent, $("accessLabel").textContent, $("secretLabel").textContent, $("storageHint").textContent] = SERVICE[kind];
  $("storageHint").hidden = !SERVICE[kind][3];
  $("storageAddress").hidden = kind !== "other";
  f.endpoint.required = kind === "other";
  $("regionBox").hidden = kind === "google" || kind === "azure";
};
$("storageForm").addEventListener("change", pickService);
function storageTyped() {
  const f = $("storageForm").elements, kind = f.service.value, name = f.access_key.value.trim();
  return { bucket: f.bucket.value, access_key: name, secret_key: f.secret_key.value,
    region: kind === "google" ? "auto" : kind === "azure" ? "azure" : f.region.value,
    endpoint: { aws: "", google: GOOGLE, azure: `https://${name.toLowerCase()}.blob.core.windows.net`, other: f.endpoint.value }[kind] };
}

// The tests to choose from, with what each found. Used before and after connecting.
const TESTS = [["list", "List", "See the names of the files"], ["write", "Write", "Add one small test file"], ["read", "Read", "Open the test file. Without Write: the first file found"], ["delete", "Delete", "Remove the test file again. Needs Write"]];
function storageTests(box) {
  const all = el("input"), ticks = {}, said = {}, list = el("div", "", "testList"), folder = el("input");
  const row = (input, name, text) => {
    const label = el("label", "", "check"), words = el("span");
    input.type = "checkbox";
    words.append(el("strong", name), el("small", text));
    label.append(input, words);
    return label;
  };
  const sync = () => { const on = TESTS.filter(([id]) => ticks[id].checked).length; all.checked = on === TESTS.length; all.indeterminate = on > 0 && on < TESTS.length; };
  list.append(row(all, "All tests", "List, write, read and delete"));
  for (const [id, name, text] of TESTS) {
    const line = row(ticks[id] = el("input"), name, text);
    line.append(said[id] = el("em", "", "said"));
    ticks[id].onchange = () => {
      if (id === "delete" && ticks.delete.checked) ticks.write.checked = true;
      if (id === "write" && !ticks.write.checked) ticks.delete.checked = false;
      sync();
    };
    list.append(line);
  }
  all.onchange = () => { for (const [id] of TESTS) ticks[id].checked = all.checked; sync(); };
  ticks.list.checked = true;
  sync();
  folder.placeholder = "Empty: the whole bucket";
  folder.maxLength = 200;
  const where = el("label", "Folder (optional)");
  where.append(folder);
  box.replaceChildren(el("p", "Write, read and delete use one small file that the test adds itself, named computemesh-test-… None of your own files is changed or deleted.", "muted"), list, where);
  const clear = () => { for (const [id] of TESTS) { said[id].textContent = ""; said[id].className = "said"; } };
  clear();
  return {
    chosen: () => TESTS.some(([id]) => ticks[id].checked),
    // Runs what is ticked and says if all of it works.
    run: async connection => {
      clear();
      const ask = { ...connection, folder: folder.value };
      for (const [id] of TESTS) { ask[id] = ticks[id].checked; if (ask[id]) said[id].textContent = "Testing…"; }
      try {
        const found = await (await api("/v1/storage/check", { method: "POST", body: JSON.stringify(ask) })).json();
        clear();
        for (const r of found) { said[r.check].textContent = (r.ok ? "✓ " : "✗ ") + r.text; said[r.check].className = "said " + (r.ok ? "works" : "fails"); }
        if (ask.write && !ask.delete && found.some(r => r.check === "write" && r.ok)) said.write.textContent += ". It stays there";
        return found.every(r => r.ok);
      } catch (e) { clear(); throw e; }
    },
  };
}
const formTests = storageTests(document.querySelector("#storageForm .tests"));
let dialogTests;
$("storageTest").onclick = async () => {
  if (!$("storageForm").reportValidity()) return;
  $("storageTest").disabled = true;
  $("storageMessage").textContent = "";
  try { $("storageMessage").textContent = !formTests.chosen() ? "Choose at least one test." : await formTests.run(storageTyped()) ? "Everything you chose works. Now choose Connect." : "Some of it does not work. Check the key's rights, then try again."; }
  catch (e) { $("storageMessage").textContent = e.message; }
  $("storageTest").disabled = false;
};
$("storageTry").onclick = () => {
  dialogTests = storageTests(document.querySelector("#storageDialog .tests"));
  $("storageDialogError").textContent = "";
  $("storageDialog").showModal();
};
document.querySelector("#storageDialog form").onsubmit = async e => {
  e.preventDefault();
  const go = e.submitter;
  $("storageDialogError").textContent = dialogTests.chosen() ? "" : "Choose at least one test.";
  if (!dialogTests.chosen()) return;
  if (go) go.disabled = true;
  try { await dialogTests.run({ saved: true }); } catch (err) { $("storageDialogError").textContent = err.message; }
  if (go) go.disabled = false;
};

function showSetup(show, connected) {
  $("storageSetup").hidden = !show;
  $("storageCancel").hidden = !connected;
}

async function loadStorage() {
  $("storageError").textContent = $("storageMessage").textContent = "";
  const c = await (await api("/v1/storage")).json(), f = $("storageForm");
  for (const k of ["bucket", "region", "access_key", "endpoint"]) f.elements[k].value = c?.[k] ?? "";
  f.elements.secret_key.value = "";
  f.elements.service.value = serviceOf(c);
  pickService();
  $("bucketCard").hidden = $("filesCard").hidden = !c;
  $("bucketActions").hidden = !canStorage();
  $("storageNone").hidden = !!c || canStorage();
  showSetup(!c && canStorage(), false);
  $("storageEdit").onclick = () => { showSetup(true, true); f.elements.secret_key.focus(); };
  $("storageCancel").onclick = () => run(loadStorage);
  if (!c) return;
  $("bucketTitle").textContent = c.bucket;
  facts($("bucketFacts"), [["Service", { aws: "Amazon S3", google: "Google Cloud Storage", azure: "Azure Blob Storage", other: c.endpoint }[serviceOf(c)]], ["Region", ["aws", "other"].includes(serviceOf(c)) ? c.region : ""], [SERVICE[serviceOf(c)][1], c.access_key]]);
  bucketFiles = []; folder = ""; filesNote = "Loading files…"; drawFiles();
  try {
    bucketFiles = await (await api("/v1/storage/files")).json() ?? [];
    filesNote = "";
  } catch (err) { filesNote = ""; $("storageError").textContent = err.message; }
  drawFiles();
}

$("storageForm").onsubmit = async e => {
  e.preventDefault();
  $("storageMessage").textContent = "Checking the connection…";
  const body = storageTyped();
  try {
    // An open test panel is part of connecting: what fails there would fail in a job.
    if ($("storageTests").open && formTests.chosen() && !await formTests.run(body)) {
      $("storageMessage").textContent = "Not connected: a test failed. Fix it, or untick that test.";
      return;
    }
    await api("/v1/storage", { method: "POST", body: JSON.stringify(body) });
    await loadStorage();
  } catch (err) { $("storageMessage").textContent = err.message; }
};
$("storageRemove").onclick = () => run(async () => {
  if (!await ask({ title: "Disconnect this bucket?", text: "Jobs can no longer read from it or write to it. Your files stay where they are.", ok: "Disconnect", danger: true })) return;
  await api("/v1/storage", { method: "DELETE" });
  await loadStorage();
});

// The deploy window offers the files of the connected bucket, if there is one.
async function fillBucket() {
  $("toStorage").onclick = () => $("submit").close();
  $("bucketBox").hidden = $("bucketHint").hidden = true;
  if (!await (await api("/v1/storage")).json()) { $("bucketHint").hidden = false; return; }
  const files = await (await api("/v1/storage/files")).json() ?? [];
  $("submitForm").elements.object.replaceChildren(new Option("No file from storage", ""),
    ...files.map(o => new Option(`${o.key} (${fileSize(o.size)})`, o.key)));
  // Every folder on the way to a file, with all that is below it.
  const folders = new Map();
  for (const o of files) for (let i = o.key.indexOf("/"); i >= 0; i = o.key.indexOf("/", i + 1)) if (i < o.key.length - 1) folders.set(o.key.slice(0, i + 1), (folders.get(o.key.slice(0, i + 1)) ?? 0) + 1);
  $("submitForm").elements.folder.replaceChildren(new Option("No folder", ""),
    ...[...folders].sort().map(([name, n]) => { const o = new Option(`${name} (${plural(n, "file")})`, name); o.dataset.files = n; return o; }));
  $("submitForm").elements.model.replaceChildren(new Option("No model file", ""),
    ...files.map(o => new Option(`${o.key} (${fileSize(o.size)})`, o.key)));
  $("bucketBox").hidden = false;
}

// The emails a person can choose, by the server's names.
const MAIL_GROUPS = [["Jobs and machines", { job_done: "A job has finished", job_failed: "A job has failed", offline: "A machine is offline", online: "A machine is back online" }],
  ["For company admins", { partner: "Partners: requests, answers, invitations and new conditions", booking: "Bookings: offers, answers, start and end", credit: "Billing: low credit and new billing rules",
    maintenance: "Planned maintenance on machines you use", machine: "Your machines: a new one waits for approval, or a check failed", free: "A machine you wait for is free", profile: "Company profile and data centre certificates" }]];
async function loadMail() {
  const m = await (await api("/v1/email")).json();
  // Without email here, only what is still switched on can be switched off.
  const shown = m.available ? m.choices : m.on;
  $("mailKinds").replaceChildren(...MAIL_GROUPS.map(([title, kinds]) => [title, Object.entries(kinds).filter(([k]) => shown.includes(k))]).filter(([, list]) => list.length).map(([title, list]) => {
    const set = el("fieldset");
    set.append(el("legend", title), ...list.map(([k, text]) => {
      const label = el("label", "", "check"), box = el("input");
      Object.assign(box, { type: "checkbox", value: k, checked: m.on.includes(k) });
      label.append(box, " " + text);
      return label;
    }));
    return set;
  }));
  $("mailState").textContent = m.available || m.on.length ? `Choose what is sent to ${m.email || "you"}${m.email ? ", the address you sign in with" : ""}. You always see everything important in the app.`
    : "Email is not available. It needs a mail server set up by the operator, and a sign-in with an email address.";
}
$("mailKinds").onchange = async e => {
  try {
    await api("/v1/email", { method: "POST", body: JSON.stringify({ on: [...$("mailKinds").querySelectorAll("input:checked")].map(b => b.value) }) });
    $("mailMessage").textContent = "Saved.";
  } catch (err) { e.target.checked = !e.target.checked; $("mailMessage").textContent = err.message; }
};

async function loadOps() {
  const hook = await (await api("/v1/webhook")).json();
  $("hookState").textContent = hook.connected ? "Connected. You are told when a job finishes or fails, and when a machine goes offline or comes back."
    : "Get a message when a job finishes or fails, and when a machine goes offline or comes back.";
  $("hookRemove").hidden = !hook.connected;
  const list = await (await api("/v1/activity")).json() ?? [];
  rows($("activity"), list, a => [el("td", when(a.at)), el("td", a.actor), el("td", describe(a.action))], "Nothing yet.");
}
async function saveHook(url) {
  $("hookMessage").textContent = url ? "Sending a test message…" : "";
  try {
    await api("/v1/webhook", { method: "POST", body: JSON.stringify({ url }) });
    $("hookForm").reset();
    await loadOps();
    $("hookMessage").textContent = url ? "Connected." : "Disconnected.";
  } catch (err) { $("hookMessage").textContent = err.message; }
}
$("hookForm").onsubmit = e => { e.preventDefault(); saveHook(e.target.elements.url.value.trim()); };
$("hookRemove").onclick = () => saveHook("");

$("exportData").onclick = async () => {
  const button = $("exportData"), a = document.createElement("a");
  button.disabled = true; $("exportMessage").textContent = "Collecting your data…";
  try {
    a.href = URL.createObjectURL(await (await api("/v1/export", { method: "POST" })).blob());
    a.download = "computemesh-export.json"; a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    $("exportMessage").textContent = "Downloaded. Keep the file private: it contains names and email addresses.";
  } catch (e) { $("exportMessage").textContent = e.message; }
  button.disabled = false;
};

function drawSettings() {
  // Loaded once per visit, so a redraw does not undo what is being typed.
  const boss = canStorage();
  $("hookForm").hidden = $("activityCard").hidden = !boss;
  $("exportCard").hidden = !boss || me.admin;
  if (!settingsShown) { settingsShown = true; run(loadMail); if (boss) run(loadOps); }
  tabs($("setTabs"), [["profile", "Profile and security"], ["notifications", "Notifications"], ...(boss ? [["activity", "Activity and data"]] : []), ["appearance", "Appearance"]],
    settingsTab, t => { settingsTab = t; drawSettings(); });
  document.querySelectorAll("[data-set]").forEach(p => p.hidden = p.dataset.set !== settingsTab);
  $("sInitials").textContent = initials();
  $("sName").textContent = displayName();
  $("sEmail").textContent = me.email || "";
  facts($("sProfile"), [["Username", me.name], ["Role", roleName()]]);
  facts($("sOrg"), me.company
    ? [["Company", org(me.account)], ["Shared", "Jobs and billing are shared with everyone in your company."], ["Members", me.directory ? "Managed by your company admins, under Team." : "Managed by your ComputeMesh operator."]]
    : [["Account", me.admin ? "Platform operator" : "Personal account"]]);
  const sso = !!session(), f = $("rolesForm");
  f.hidden = !sso || me.company || me.admin;
  // The page redraws every few seconds; do not undo a choice not yet saved.
  if (!f.dataset.edited) [f.elements.consumer.checked, f.elements.provider.checked] = [me.consumer, me.provider];
  $("password").hidden = !sso;
  $("sSecurity").textContent = sso ? "You are signed in with your ComputeMesh account." : "You are signed in with an API key.";
}

// ---- SSH keys ----
let sshKeys = [];
async function loadSSHKeys() {
  sshKeys = me.consumer && !me.key_role ? await (await api("/v1/ssh-keys")).json() ?? [] : [];
  drawSSHKeys();
}
function drawSSHKeys() {
  rows($("sshList"), sshKeys, k => [el("td", k.name, "name"), el("td", k.fingerprint, "mono wrap"), cell(since(k.created_at)), actions(button("Delete", () => run(async () => {
    if (!await ask({ title: `Delete "${k.name}"?`, text: "You can no longer choose it for new jobs. Jobs that already have it keep it until they end.", ok: "Delete key", danger: true })) return;
    await api(`/v1/ssh-keys/${k.id}`, { method: "DELETE" });
    await loadSSHKeys();
  }), "ghost danger"))], "No keys yet.");
}
const saveSSHKey = (name, key) => api("/v1/ssh-keys", { method: "POST", body: JSON.stringify({ name, key }) }).then(loadSSHKeys);
$("sshForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target, note = $("sshMessage");
  try {
    await saveSSHKey(f.elements.name.value.trim(), f.elements.key.value.trim());
    f.reset();
    [note.className, note.textContent] = ["done", "Saved. Choose it under SSH when you deploy a job."];
  } catch (err) { [note.className, note.textContent] = ["error", err.message]; }
};
// The saved keys in the job form. The chosen one is copied into the job.
function fillSSH() {
  $("submitForm").elements.sshpick.replaceChildren(new Option("No SSH", ""), ...sshKeys.map(k => new Option(k.name, k.key)), new Option(sshKeys.length ? "Another key…" : "Add my public key…", "new"));
}
$("submitForm").elements.sshpick.onchange = () => {
  const f = $("submitForm").elements, pick = f.sshpick.value;
  f.sshkey.value = pick === "new" ? "" : pick;
  $("sshNew").hidden = pick !== "new";
  $("sshSaveRow").hidden = !!me.key_role;
  if (pick === "new") f.sshkey.focus();
  checkFit();
};

$("rolesForm").onchange = () => { $("rolesForm").dataset.edited = "1"; $("rolesMessage").textContent = ""; };
$("rolesForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target;
  try {
    await api("/v1/me/roles", { method: "POST", body: JSON.stringify({ consumer: f.elements.consumer.checked, provider: f.elements.provider.checked }) });
    delete f.dataset.edited;
    await refresh();
    $("rolesMessage").textContent = "Saved.";
  } catch (err) { $("rolesMessage").textContent = err.message; }
};

function applyTheme() {
  const chosen = localStorage.getItem("theme");
  const system = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  document.documentElement.dataset.theme = chosen || system;
  $("theme").value = chosen || "";
  // The screenshots on the main page follow the theme.
  const suffix = document.documentElement.dataset.theme === "dark" ? "-dark.png" : ".png";
  document.querySelectorAll("#login .shot a").forEach(a => {
    const img = a.querySelector("img"), src = a.getAttribute("href").replace(/(-dark)?\.png$/, suffix);
    a.setAttribute("href", src);
    if (img.getAttribute("src") !== src) img.setAttribute("src", src);
  });
}
$("theme").onchange = () => { localStorage.setItem("theme", $("theme").value); applyTheme(); };
$("themeToggle").onclick = () => {
  localStorage.setItem("theme", document.documentElement.dataset.theme === "dark" ? "light" : "dark");
  applyTheme();
};
matchMedia("(prefers-color-scheme: dark)").onchange = applyTheme;
applyTheme();

// ---- charts ----
let drawnCharts = "", chartTab = "";
const dayName = d => new Date(d + "T00:00:00Z").toLocaleDateString([], { month: "short", day: "numeric", timeZone: "UTC" });

async function drawCharts() {
  const days = await (await api("/v1/stats?tz=" + encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone))).json();
  const list = [];
  const count = v => String(v);
  if (me.consumer) {
    list.push({ tab: "Jobs", title: "Jobs per day", format: count, series: [["succeeded", "Succeeded", "good"], ["failed", "Failed", "bad"], ["cancelled", "Cancelled", "off"]] });
    if (me.pricing) list.push({ tab: "Spending", title: "Spending per day", format: euro, series: [["spent", "Spent", "one"]] });
  }
  if (me.provider) {
    if (me.pricing) list.push({ tab: me.admin ? "Fees" : "Earnings", title: me.admin ? "Platform fees per day" : "Earnings per day", format: euro, series: [["earned", me.admin ? "Fees" : "Earned", "one"]] });
    list.push({ tab: "Busy time", title: me.admin ? "Busy time, all machines" : "Busy time on your machines", format: v => v ? duration(v) : "0", series: [["busy_seconds", "Busy", "one"]] });
  }
  // Redrawing on every refresh would close the tooltip and the table.
  if (!list.some(c => c.tab === chartTab)) chartTab = list[0]?.tab;
  const key = JSON.stringify([days, list.map(c => c.title), chartTab]);
  if (key === drawnCharts) return;
  drawnCharts = key;
  tabs($("chartTabs"), list.map(c => [c.tab, c.tab]), chartTab, t => { chartTab = t; return drawCharts(); });
  $("charts").closest(".split").hidden = !list.length;
  $("charts").replaceChildren(...list.filter(c => c.tab === chartTab).map(c => chart(c, days)));
}

function chart({ title, series, format }, days) {
  const card = el("figure", "", "chart");
  const total = d => series.reduce((t, [k]) => t + d[k], 0);
  const top = Math.max(...days.map(total));
  const sum = days.reduce((t, d) => t + total(d), 0);
  card.append(el("figcaption", title), el("p", `${format(sum)} in the last 14 days`, "muted"));
  if (series.length > 1) {
    const legend = el("div", "", "legend");
    legend.append(...series.map(([, label, color]) => { const s = el("span", label); s.prepend(el("i", "", color)); return s; }));
    card.append(legend);
  }
  if (!top) { card.append(el("p", "No activity yet.", "empty muted")); return card; }
  const plot = el("div", "", "plot"), tip = el("div", "", "tip");
  tip.hidden = true;
  plot.append(el("span", format(top), "max"), ...days.map(d => {
    const column = el("div", "", "column");
    column.tabIndex = 0;
    const text = [dayName(d.date), ...series.map(([k, label]) => `${label}: ${format(d[k])}`)];
    column.ariaLabel = text.join(", ");
    column.append(...series.filter(([k]) => d[k]).reverse().map(([k, , color]) => {
      const bar = el("div", "", "bar " + color);
      bar.style.height = d[k] / top * 100 + "%";
      return bar;
    }));
    column.onpointerenter = column.onfocus = () => {
      tip.replaceChildren(...text.map((t, i) => el(i ? "span" : "strong", t)));
      tip.hidden = false;
      tip.style.left = Math.min(column.offsetLeft, plot.clientWidth - tip.offsetWidth) + "px";
    };
    column.onpointerleave = column.onblur = () => tip.hidden = true;
    return column;
  }), tip);
  const axis = el("div", "", "axis muted");
  axis.append(el("span", dayName(days[0].date)), el("span", dayName(days.at(-1).date)));
  const details = el("details"), table = el("table"), head = el("tr"), body = el("tbody");
  head.append(el("th", "Day"), ...series.map(([, label]) => el("th", label)));
  body.append(head, ...days.filter(total).map(d => { const tr = el("tr"); tr.append(el("td", dayName(d.date)), ...series.map(([k]) => el("td", format(d[k])))); return tr; }));
  table.append(body);
  details.append(el("summary", "Show as table"), table);
  card.append(plot, axis, details);
  return card;
}

// ---- marketplace ----
const send = async (path, body) => {
  await api("/v1/market/" + path, { method: "POST", body: JSON.stringify(body) });
  await refresh();
};
// What an agreement says, one line per limit.
const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
function termLines(t) {
  if (!t) return [];
  return [
    (t.from || 0) !== (t.to || 0) && `Jobs start only from ${fullHour(t.from || 0)} to ${fullHour(t.to || 0)} UTC`,
    t.days?.length && `Jobs start only on ${dayNames(t.days)} (UTC)`,
    t.max_minutes && `Each job has a time limit of at most ${plural(t.max_minutes, "minute")}`,
    t.max_price && `Only machines priced up to ${hourly(t.max_price)}`,
    t.countries?.length && `Only machines in ${t.countries.join(", ")}`,
    t.vm_only && "Only machines with virtual machine isolation",
    t.notes && `Provider's note (not checked by ComputeMesh): ${t.notes}`,
  ].filter(Boolean);
}
// How time is billed, as the operator chose.
const minutes = s => s >= 3600 ? "1 hour" : plural(s / 60, "minute");
const billedBy = () => {
  const { unit = 60, least = 60 } = me.pricing ?? {};
  return `billed per ${unit === 1 ? "second" : unit === 60 ? "started minute" : "started hour"}` + (least > unit ? `, at least ${minutes(least)}` : "");
};
const billedSeconds = s => Math.ceil(Math.max(s, me.pricing.least) / me.pricing.unit) * me.pricing.unit;
const terms = who => [`${who} can read the data of jobs that run on its machines.`,
  `You pay each machine's hourly price, ${billedBy()}.`,
  "The price is fixed when you deploy. The machine is released when the job ends.", "Either side can end the partnership at any time."];
const requestAccess = async c => await ask({ title: `Request access to ${org(c.name)}`,
  text: "They must accept before any of your jobs run on their machines.", points: [...termLines(c.terms), ...terms(org(c.name))],
  consent: "I accept these terms for my company", ok: "Send request" }) && send("requests", { owner: c.id, terms: true, terms_version: c.terms_version }).then(() => marketNote(`Request sent to ${org(c.name)}. Waiting for them to accept. You can follow it under Partners.`));
const joinInvited = async c => await ask({ title: `Accept the invitation of ${org(c.name)}?`,
  text: "Your jobs can then run on their machines. You need no further answer from them.", points: [...termLines(c.terms), ...terms(org(c.name))],
  consent: "I accept these terms for my company", ok: "Accept invitation" }) && send("requests", { owner: c.id, terms: true, terms_version: c.terms_version }).then(() => marketNote(`${org(c.name)} is now your partner.`));
// A provider's later conditions hold for a partner only once the partner accepts them.
const otherTerms = (a, b) => termLines(a).join("\n") !== termLines(b).join("\n");
const hasNewTerms = c => c.new_terms && otherTerms(c.terms, c.agreement);
const termsText = t => termLines(t).join(". ") || "No conditions";
const reviewTerms = async c => await ask({ title: `New conditions of ${org(c.name)}`,
  text: "Your present conditions stay until you accept the new ones. You stay partners either way.",
  points: [`Now: ${termsText(c.agreement)}.`, `New: ${termsText(c.terms)}.`, "They hold for jobs that start from then on. Running jobs and bookings go on."],
  consent: "I accept the new conditions for my company", ok: "Accept new conditions" }) && send("requests", { owner: c.id, terms: true, terms_version: c.terms_version }).then(() => marketNote(`The new conditions of ${org(c.name)} hold from now on.`));
const reviewButton = c => me.company_admin && hasNewTerms(c) ? [button("Review new conditions", () => reviewTerms(c))] : [];
const declineInvite = async c => await ask({ title: `Decline the invitation of ${org(c.name)}?`, text: "They are told. If they show their offer only to invited companies, you no longer see it.",
  ok: "Decline", danger: true }) && send("requests", { owner: c.id, end: true });
const invitations = () => (market.companies ?? []).filter(c => c.invited);
const acceptPartner = async company => await ask({ title: `Accept ${org(company)}?`,
  text: "Their jobs can then run on all the machines you offer.", points: [...termLines(market.incoming?.find(r => r.company === company)?.agreement), `Your company can read the data of ${org(company)}'s jobs that run on your machines, and must handle it responsibly.`,
    `You set each machine's hourly price and receive ${100 - (me.pricing?.fee_percent ?? 15)}%, ${billedBy()}.`,
    "Your machine is released when each job ends.", "Either side can end the partnership at any time."],
  consent: "I accept these terms for my company", ok: "Accept partner" }) && send("incoming", { company, accept: true, terms: true });
// What happens to a partner's jobs that run now; asked only when there are some.
const jobsNow = r => r.running ? [["", `Let ${r.running === 1 ? "the running job" : `the ${r.running} running jobs`} finish`, me.pricing ? "You are paid until the end" : "Nothing changes for them"],
  ["stop", `Stop ${r.running === 1 ? "it" : "them"} in 2 minutes`, `They see a countdown to save their files, then ${r.running === 1 ? "the job starts" : "the jobs start"} again elsewhere.${me.pricing ? ` You earn nothing for ${r.running === 1 ? "this run" : "these runs"}.` : ""}`]] : [];
async function endUse(r) {
  const name = org(r.company);
  if (r.booked) {
    if (await ask({ title: `${name} has ${plural(r.booked, "booking")} with you`, text: "Sharing can stop after the booking is over, or after you end it.", ok: "Open bookings",
      points: r.paused ? [] : ["Until then you can pause: no new jobs start, and only the booking goes on."] })) location.hash = "#/market/bookings";
    return;
  }
  const how = await ask({ title: `Stop sharing with ${name}?`, text: r.running ? `${plural(r.running, "job")} of theirs ${r.running === 1 ? "runs" : "run"} on your machines now.` : "None of their jobs runs on your machines now.",
    points: ["No new jobs of theirs start on your machines.", "The partnership ends, and so does an invitation you sent them. They are told.", "To stop only for a while, choose Pause instead."], choices: jobsNow(r), ok: "Stop sharing", danger: true });
  if (how === false) return;
  await send("incoming", { company: r.company, stop_jobs: how === "stop" });
  marketNote(`You no longer share with ${name}.${how === "stop" ? " Their jobs stop in 2 minutes." : r.running ? " Their running jobs finish." : ""}`);
}
async function pausePartner(r) {
  const name = org(r.company);
  const how = await ask({ title: `Pause ${name}?`, text: r.running ? `${plural(r.running, "job")} of theirs ${r.running === 1 ? "runs" : "run"} on your machines now.` : "No new jobs of theirs start until you resume.",
    points: ["No new jobs or bookings of theirs start on your machines.", "You stay partners, and the conditions stay.", ...r.booked ? ["Bookings you agreed go on."] : [], "They are told. You can resume at any time."], choices: jobsNow(r), ok: "Pause" });
  if (how === false) return;
  await send("incoming", { company: r.company, paused: true, stop_jobs: how === "stop" });
  marketNote(`${name} is paused.${how === "stop" ? " Their jobs stop in 2 minutes." : r.running ? " Their running jobs finish." : ""}`);
}
const resumePartner = async r => { await send("incoming", { company: r.company, paused: false }); marketNote(`${org(r.company)} can start jobs on your machines again.`); };
const actions = (...buttons) => { const td = el("td", "", "right"); td.append(...buttons); return td; };
// What a company states about itself, or nothing.
const townText = p => [p.location, countryName(p.country)].filter(Boolean).join(", ");
function profileFacts(p = {}) {
  const box = el("div", "", "profileFacts");
  const link = (text, href) => { const a = el("a", text); a.href = href; a.target = "_blank"; a.rel = "noopener noreferrer"; return a; };
  const who = [p.legal_name, townText(p)].filter(Boolean).join(" · ");
  if (who) box.append(el("span", who));
  if (p.website?.startsWith("https://")) box.append(link(p.website.slice(8).replace(/\/$/, ""), p.website));
  if (p.contact) box.append(link(p.contact, "mailto:" + p.contact));
  if (box.childElementCount) box.title = "Stated by the company. ComputeMesh does not check it.";
  return box;
}

// What was agreed with a partner company, under its name.
function partnerCell(name, r, under) {
  const td = identityCell(org(name), under, name), box = td.querySelector(".who > div"), lines = termLines(r.agreement);
  if (r.profile?.about || r.about) box.append(el("small", r.about || r.profile.about));
  box.append(profileFacts(r.profile), el("small", lines.length ? lines.join(" · ") : "No conditions"));
  return td;
}
const onDate = t => t ? new Date(t).toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" }) : "";

// "2 × Tesla T4 16 GB", one entry for each kind of card.
const cardsText = cards => (cards ?? []).map(c => `${c.count > 1 ? c.count + " × " : ""}${c.model ? `${c.model} ${Math.round(c.mem_mb / 1024)} GB` : "GPU"}`);
const endAccess = async c => await ask({ title: c.status === "partner" ? `End the partnership with ${org(c.name)}?` : `Withdraw the request to ${org(c.name)}?`,
  text: c.status === "partner" ? "Your new jobs no longer run on their machines. To come back, request access again." : "They no longer see it. You can ask again later.",
  points: c.status === "partner" ? ["To give back only a machine, cancel the job on it or end its booking. You then stay partners."] : [],
  ok: c.status === "partner" ? "End partnership" : "Withdraw", danger: true }) && send("requests", { owner: c.id, end: true });

// Deploys to a company's machine: the cheapest free one if there is one.
const runnable = c => offers.filter(o => o.partner && o.company === c.name && takesForms(o) && !o.ends_at).sort((a, b) => !!a.busy - !!b.busy || a.price - b.price);
function runWith(c) {
  const b = button("Run a job", () => openDeploy(0, runnable(c)[0].id), "");
  b.disabled = !runnable(c).length;
  if (!b.disabled) return b;
  const both = el("span", "", "whyNot");
  both.append(el("small", c.paused ? "They paused sharing with you." : "None of their machines is available right now.", "muted"), b);
  return both;
}

// A certificate the operator has checked.
function certificateText(c) {
  const p = el("p", `${c.kind} for ${c.site}, issued by ${c.issuer}, no. ${c.number}, valid until ${onDate(c.until)}.`, "muted certified");
  if (c.link?.startsWith("https://")) {
    const a = el("a", "Look it up");
    a.href = c.link; a.target = "_blank"; a.rel = "noopener noreferrer";
    p.append(" ", a);
  }
  return p;
}

// The page redraws every few seconds; what was unfolded stays so.
const unfolded = new Set();
function seeMachines(c) {
  const a = el("a", `${plural(c.online, "machine")} online ›`, "chip green");
  a.href = "#/market/company/" + c.id;
  return a;
}
function companyCard(c, preview = false) {
  const card = el("article", "", "card company"), head = el("header", ""), name = el("div", "", "grow");
  const places = (c.countries ?? []).map(countryName).join(", ");
  const opens = me.consumer && !c.mine && !preview;
  const title = el(opens ? "a" : "strong", org(c.name), "companyName");
  if (opens) { title.href = "#/market/company/" + c.id; title.title = "See all their machines"; }
  name.append(title, el("small", places || townText(c.profile) || "Location not stated", "muted"));
  head.append(avatar(c.name, "avatar", preview ? market.logo_new || market.logo : c.logo), name);
  if (c.mine) head.append(chip("That's you", "blue"));
  else if (c.invited) head.append(chip("Invites you", "blue"));
  else if (c.paused) head.append(chip("Paused", "amber"));
  else if (c.status) head.append(chip(c.status === "partner" ? "Partner" : "Request sent", c.status === "partner" ? "green" : "amber"));

  // Only machines that are on now count, so say that instead of "no GPU".
  const has = c.online ? el("dl", "", "offers") : el("p", "No machines available right now.", "offers none"), cards = cardsText(c.cards);
  if (c.online) for (const [label, value, tone] of [["GPU", cards.join(", ") || "None", cards.length ? "strong" : "muted"], ["CPU", c.cpu ? `${c.cpu} cores` : "–"], ["Memory", c.mem_mb ? amount(c.mem_mb) : "–"]])
    has.append(el("dt", label), el("dd", value, tone));

  const facts = el("div", "", "chips");
  if (c.mine) facts.append(market.mine.approved ? chip("In the marketplace", "green") : chip("In review, only you see it", "amber"));
  if (c.online) facts.append(!opens ? chip(`${plural(c.online, "machine")} online`, "green") : seeMachines(c));
  if (c.online > c.standard) facts.append(chip("Isolated (VM)", "blue"));
  if (c.standard) facts.append(chip("Standard (gVisor)"));
  if (c.certificate) facts.append(chip("Checked data centre", "blue"));
  if (c.jobs) facts.append(chip(`${plural(c.jobs, "job")} done`));
  if (c.bookings) facts.append(chip(`${plural(c.bookings, "booking")} kept`));
  if (c.bookings_broken) facts.append(chip(`${plural(c.bookings_broken, "booking")} broken`, "red"));

  // A partner sees what was agreed; anyone else sees what would be asked today.
  const lines = termLines(c.status ? c.agreement : c.terms), deal = el("details", "", "terms"), ul = el("ul", "");
  deal.append(el("summary", `${plural(lines.length, "condition")}${c.accepted_at ? ` · agreed on ${onDate(c.agreed_at ?? c.accepted_at)}` : ""}`), ul);
  ul.append(...lines.map(l => el("li", l)));
  deal.open = unfolded.has(c.id);
  deal.ontoggle = () => deal.open ? unfolded.add(c.id) : unfolded.delete(c.id);

  const foot = el("footer", ""), price = el("div", "", "price");
  if (me.pricing && c.price_to) price.append(el("strong", price2(c.price_from)), el("span", c.price_from === c.price_to ? "per hour" : "per hour and up", "sub"));
  foot.append(price);
  if (c.mine) { if (me.company_admin) foot.append(button("Edit offer", () => { location.hash = "#/market/offer"; })); }
  else if (preview) foot.append(el("span", "Request access", "fake"));
  else if (c.status === "partner") {
    if (me.consumer) foot.append(...reviewButton(c), runWith(c));
    else foot.append(...reviewButton(c));
    if (me.company_admin) foot.append(...dots(org(c.name), () => [["End partnership", () => endAccess(c), { danger: true }]]).childNodes);
  } else if (c.invited && me.company_admin) foot.append(button("Decline", () => declineInvite(c)), button("Accept", () => joinInvited(c), ""));
  else if (!me.company_admin) foot.append(el("span", c.invited ? "Your company admin can accept the invitation" : c.status ? "Waiting for their answer" : "Your company admin can request access", "muted"));
  else foot.append(c.status ? button("Withdraw request", () => endAccess(c)) : button("Request access", () => requestAccess(c), ""));
  card.append(head, el("p", c.about || c.profile.about || "No description yet.", "about"), has, facts, profileFacts({ ...c.profile, location: places ? c.profile.location : "", country: places ? c.profile.country : "" }), ...c.certificate ? [certificateText(c.certificate)] : [], ...lines.length ? [deal] : [], foot);
  return card;
}

function drawCompanies() {
  const others = market.companies ?? [], own = me.provider && me.company && market.mine?.listed, form = $("companyFilters"), f = form.elements, q = f.q.value.trim().toLowerCase();
  // A company sees its own offer as it is saved, but cannot ask itself for access.
  const companies = own ? [{ ...ownCompany(market.mine.about, market.mine.terms, market.profile), id: "mine", mine: true, certificate: market.certificate }, ...others] : others;
  whereOptions(f.where, companies.flatMap(c => (c.countries ?? []).map(country => ({ country }))));
  const shown = companies.filter(c => `${c.name} ${org(c.name)} ${c.about} ${c.profile.legal_name} ${cardsText(c.cards)}`.toLowerCase().includes(q)
    && (!f.where.value || (c.countries ?? []).some(country => inPlace({ country }, f.where.value)))
    && (!f.level.value || (f.level.value === "standard" ? c.standard > 0 : c.online > c.standard))
    && (!f.gpu.checked || c.cards?.length)
    && (!f.online.checked || c.online > 0));
  form.hidden = !others.length;
  $("clearCompanies").hidden = !(q || f.where.value || f.level.value || f.gpu.checked || f.online.checked);
  // Your own, then invitations, then partners, then whoever is online, then whoever has a GPU.
  const rank = c => !!c.mine * 16 + !!c.invited * 8 + (c.status === "partner") * 4 + !!c.online * 2 + !!c.cards?.length;
  shown.sort((a, b) => rank(b) - rank(a));
  const list = paged("companyPager", "companies", shown, 12, drawCompanies);
  const only = $("ownHidden");
  only.hidden = !me.provider || !me.company || own;
  $("ownPublish").hidden = !me.company_admin;
  $("ownNote").textContent = own && market.mine.approved && market.mine.audience?.restricted ? "Only the companies you chose can see your offer." : "";
  $("ownNote").hidden = !$("ownNote").textContent;
  $("mCompanies").replaceChildren(...list.map(c => companyCard(c)),
    ...others.length ? list.length ? [] : [el("p", "No company matches these filters.", "card muted empty")] : [el("p", `No ${own ? "other " : ""}company is listed yet. When one is, you can request access here.`, "card muted empty")]);
}
// A changed filter starts again at the first page. Reset clears the fields first.
for (const [form, name, redraw] of [["machineFilters", "machines", () => drawAvailable($("mAvailable"))], ["companyFilters", "companies", drawCompanies]]) {
  const change = () => { at[name] = 1; redraw(); };
  $(form).oninput = change;
  $(form).onreset = () => setTimeout(change);
  $(form).onsubmit = e => e.preventDefault();
}

// One company with all its machines that are on. Before a partnership they have
// no numbers, and nothing can be started on them.
const lookedAt = () => location.hash.startsWith("#/market/company/") ? +location.hash.split("/")[3] || 0 : 0;
let offersOf = 0; // the company whose machines were loaded with the partners'
const companyOf = id => (market.companies ?? []).find(c => c.id === id);
function drawCompany() {
  const c = companyOf(lookedAt());
  if (!c) return;
  if (!latencyLoaded) loadLatency().then(drawCompany, () => {});
  const partner = c.status === "partner" && !c.paused;
  const list = offers.filter(o => o.owner === c.id).map((o, i) => o.partner ? offerRow(o) : { ...offerRow(o), name: `Machine ${i + 1}`, from: c.name, look: true, rentable: false, bookable: false });
  $("companyTop").replaceChildren(companyCard(c));
  const loading = !list.length && offersOf !== c.id;
  $("companyCount").textContent = loading ? "Loading machines…" : plural(list.length, "machine") + " online";
  $("companyHint").textContent = c.paused ? "They paused your company, so new jobs do not start here for now." : partner ? "You can run jobs on these machines." : "You can compare these machines now. To use them, request access first.";
  const best = fastest(list), page = paged("companyMachinePager", "companyMachines", besideGroup(list, m => m.offer), 10, drawCompany);
  $("companyMachines").replaceChildren(...page.map(m => machineRow(m, m.id && m.id === best)), ...list.length || loading ? [] : [el("p", "None of their machines is available right now.", "card muted")]);
}

function described(c) {
  const td = el("td", [c.about, c.notes && `Note: ${c.notes}`].filter(Boolean).join(" · "));
  td.append(profileFacts(c.profile));
  return td;
}

function drawMarket() {
  const m = market;
  $("reviewCard").hidden = !me.admin;
  if (me.admin) rows($("mReviews"), m.reviews ?? [], c => [identityCell(org(c.name), "Company"), described(c),
    badges([chip(c.approved ? "Approved" : "Waiting", c.approved ? "green" : "amber")]),
    actions(button(c.approved ? "Remove approval" : "Approve", () => send("approve", { id: c.id, approved: !c.approved })))], "No company has asked to be listed.");
  $("profileCard").hidden = !me.admin;
  if (me.admin) drawProfiles();
  $("logoCard").hidden = !me.admin || !(m.logos ?? []).length;
  if (me.admin) rows($("mLogos"), m.logos ?? [], c => {
    const picture = cell(avatar(c.name, "avatar large", c.logo)), answer = yes => run(async () => { await api("/v1/market/logo/approve", { method: "POST", body: JSON.stringify({ id: c.id, logo: c.logo, approved: yes }) }); await refresh(); });
    return [picture, el("td", org(c.name), "name"), actions(button("Decline", () => answer(false), "ghost danger"), button("Approve", () => answer(true), ""))];
  }, "");

  const badged = (m.companies ?? []).filter(c => c.certificate), asking = m.certificates ?? [];
  $("certReview").hidden = !me.admin || !(badged.length + asking.length);
  if (me.admin) {
    const answer = body => run(async () => { await api("/v1/market/certificate/approve", { method: "POST", body: JSON.stringify(body) }); await refresh(); });
    rows($("mCerts"), [...asking.map(c => ({ ...c, waiting: true })), ...badged], c => [el("td", org(c.name), "name"), cell(certificateText(c.certificate)),
      c.waiting ? actions(button("Decline", () => answer({ id: c.id, hash: c.hash, approved: false }), "ghost danger"), button("Approve", () => answer({ id: c.id, hash: c.hash, approved: true }), ""))
        : actions(button("Remove badge", () => answer({ id: c.id, revoke: true }), "ghost danger"))], "");
  }
  if (me.admin) {
    for (const id of ["tryCard", "watchCard", "mTabs", "mView", "mPath", "directoryCard", "companyBox", "mAvailableCard", "offerBox", "bookingsBox"]) $(id).hidden = true;
    return;
  }
  // Each view has its own address, so links and the Back button work.
  const selling = me.provider;
  const mayOffer = selling || me.company_admin;
  const wanted = location.hash.split("/")[2] || "companies";
  const view = (wanted === "offer" && !mayOffer) || (["machines", "tested"].includes(wanted) && !me.consumer) || (wanted === "waiting" && !(me.consumer && me.company)) || (wanted === "bookings" && !me.pricing) || !["companies", "machines", "tested", "waiting", "offer", "bookings", "company"].includes(wanted) || (wanted === "company" && !(me.consumer && companyOf(lookedAt()))) ? "companies" : wanted;
  const go = v => { $("mNote").hidden = true; location.hash = v === "companies" ? "#/market" : "#/market/" + v; };
  const finding = ["companies", "machines", "tested", "waiting", "company"].includes(view);
  tabs($("mTabs"), [["companies", "Find capacity"], ...mayOffer ? [["offer", selling ? "Your offer" : "Company profile"]] : [],
    ...me.pricing ? [["bookings", toAnswer() ? `Bookings · ${toAnswer()} to answer` : "Bookings"]] : []], finding ? "companies" : view, go);
  const usable = offers.filter(o => o.partner), own = me.consumer ? deployable() : [];
  $("mView").hidden = !finding || !me.consumer;
  tabs($("mView"), [["companies", "Companies"], ["machines", `Machines you can use (${own.length + usable.length})`], ["tested", `Machines you tested${trials.length ? ` (${trials.length})` : ""}`],
    ...me.company ? [["waiting", `Not what you need?${watches.length ? ` (${watches.length})` : ""}`]] : []], view === "company" ? "companies" : view, go);
  // How it works, until there is a first partner.
  $("mPath").hidden = view !== "companies" || !me.consumer || (m.companies ?? []).some(c => c.status === "partner");
  $("companyBox").hidden = view !== "company";
  if (view === "company") drawCompany();
  $("watchCard").hidden = view !== "waiting";
  $("tryCard").hidden = view !== "tested";
  if (finding) { drawWatches(); drawTrials(); }
  $("directoryCard").hidden = view !== "companies";
  $("mAvailableCard").hidden = view !== "machines";
  $("offerBox").hidden = view !== "offer";
  $("bookingsBox").hidden = view !== "bookings";
  if (view === "companies") drawCompanies();
  if (view === "machines") drawAvailable($("mAvailable"));
  if (view === "offer") drawOffer();
  if (view === "bookings") drawBookings();
}
$("ownPublish").onclick = () => { location.hash = "#/market/offer"; };
const toAnswer = () => canManage() ? together(bookings).filter(b => b.my_turn && !lastOffer(b).refused).length : 0;
const marketNote = text => { const note = $(route().page === "partners" ? "pNote" : "mNote"); note.textContent = text; note.hidden = false; };

// ---- free tests of partners' machines ----
let trials = [];
const lastTrial = id => trials.find(t => t.node_id === id && !["failed", "cancelled"].includes(t.state));
const mbs = v => v ? `${Math.round(v).toLocaleString("en")} MB/s` : "–";
async function loadTrials() { trials = me.consumer ? await (await api("/v1/trials")).json() ?? [] : []; }
async function tryMachine(o) {
  if (!await ask({ title: `Test machine #${o.id} for free?`, text: `A short test runs on this machine of ${org(o.company)}.`, ok: "Start the test",
    points: ["It costs you nothing.", "It measures the processor and the disk" + (o.gpus ? ", and shows the graphics card a job sees." : "."), "It takes about 15 seconds once it runs. The first time, the machine may have to download the test program.", "One test for each machine every 30 days. To try your own program, deploy a normal job with a short time limit."] })) return;
  return run(async () => {
    await api("/v1/trials", { method: "POST", body: JSON.stringify({ node_id: o.id }) });
    await refresh();
    marketNote("The test has started. The result appears under Machines you tested.");
  });
}
function drawTrials() {
  $("tryNone").hidden = trials.length > 0;
  $("tryTable").hidden = !trials.length;
  rows($("tryList"), trials, t => {
    const o = offers.find(o => o.id === t.node_id), name = el("td", `Machine #${t.node_id}`, "name"), size = [`${t.cpu} CPU`, ...t.gpus ? [t.gpu.length ? t.gpu.join("; ") : `${t.gpus} GPU`] : []];
    name.append(el("span", [org(t.company), ...size].join(" · "), "sub"));
    const state = cell(badge(t.state === "assigned" ? "running" : t.state));
    state.append(el("span", when(t.created_at), "sub"));
    return [name, state, el("td", mbs(t.core_mb_s)), el("td", mbs(t.all_mb_s)), el("td", mbs(t.disk_mb_s)), el("td", t.start_s ? `${t.start_s} s` : "–"), el("td", o ? offerPrice(o) : "–"),
      cell(o && !o.ends_at ? button("Deploy", () => openDeploy(0, o.id)) : el("span", "Not available now", "sub"), "right nowrap")];
  }, "");
}

// ---- machines a company waits for ----
let watches = [];
const watchText = w => [w.gpus > 0 && `${w.gpus} × ${w.gpu_model || "any GPU"}${w.gpu_mem_mb ? ` with ${amount(w.gpu_mem_mb)} or more` : ""}`, w.cpu > 0 && `${w.cpu} CPUs or more`, w.mem_mb > 0 && `${amount(w.mem_mb)} memory or more`, w.max_price > 0 && `up to ${price2(w.max_price)} per hour`].filter(Boolean).join(", ");
function drawWatches() {
  $("watchList").hidden = !watches.length;
  $("watchList").replaceChildren(...watches.map(w => taskRow(watchText(w), `Since ${onDate(w.created_at)}. Ends after 90 days.`,
    button("Delete", () => run(async () => { await api("/v1/watches/" + w.id, { method: "DELETE" }); await refresh(); })))));
}
$("watchOpen").onclick = () => { $("watchForm").reset(); $("watchError").textContent = ""; $("watchForm").elements.price.closest("label").hidden = !me.pricing; $("watchDialog").showModal(); };
$("watchForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    await api("/v1/watches", { method: "POST", body: JSON.stringify({ gpu_model: f.model.value, gpu_mem_mb: Math.round(+f.gpumem.value * 1024), gpus: +f.gpus.value, cpu: +f.cpu.value, mem_mb: Math.round(+f.mem.value * 1024), max_price: Math.round(+f.price.value * 1e6) }) });
    $("watchDialog").close();
    await refresh();
  } catch (err) { $("watchError").textContent = err.message; }
};

// ---- your data centre certificate ----
function drawCertificate() {
  const now = market.certificate, waits = market.certificate_new, f = $("certForm"), late = now && now.until < new Date().toISOString().slice(0, 10);
  $("certForm").hidden = !me.company_admin || !me.provider;
  $("certState").replaceChildren(...waits ? [el("strong", "Waiting for the operator, who looks it up."), certificateText(waits)] : now ? [el("strong", late ? "It has run out, so the badge is gone. Send the new one." : "Companies see the badge “Checked data centre”."), certificateText(now)] : []);
  $("certState").hidden = !now && !waits;
  $("certRemove").hidden = !now && !waits;
  if (f.dataset.edited) return;
  for (const k of ["kind", "issuer", "number", "site", "until", "link"]) f.elements[k].value = (waits ?? now)?.[k] ?? "";
}
$("certForm").oninput = () => { $("certForm").dataset.edited = "1"; $("certSaved").textContent = ""; };
const sendCertificate = async (body, said) => {
  $("certError").textContent = "";
  try {
    await api("/v1/market/certificate", { method: "POST", body: JSON.stringify(body) });
    delete $("certForm").dataset.edited;
    await refresh();
    $("certSaved").textContent = said;
  } catch (e) { $("certError").textContent = e.message; }
};
$("certForm").onsubmit = e => { e.preventDefault(); return sendCertificate(Object.fromEntries(["kind", "issuer", "number", "site", "until", "link"].map(k => [k, e.target.elements[k].value])), "Sent. You are told when the operator has checked it."); };
$("certRemove").onclick = () => sendCertificate({ remove: true }, "Removed.");

// ---- company profiles ----
const PROFILE = { name: "Company name", legal_name: "Legal name", country: "Country", location: "City", website: "Website", contact: "Contact email", about: "Description" };
const readProfile = f => Object.fromEntries(Object.keys(PROFILE).map(k => [k, f.elements[k].value.trim()]));
function fillProfile(f, p = {}) {
  if (!f.elements.country.options.length) countryOptions(f.elements.country, COUNTRIES, "Not stated");
  if (p.country && ![...f.elements.country.options].some(o => o.value === p.country)) f.elements.country.add(new Option(countryName(p.country), p.country));
  for (const k of Object.keys(PROFILE)) f.elements[k].value = p[k] ?? "";
}
// What a change would do, one line for each field.
function profileDiff(old = {}, now = {}) {
  const list = el("dl", "", "diff"), text = (p, k) => (k === "country" ? countryName(p[k]) : p[k]) || "";
  for (const [k, label] of Object.entries(PROFILE)) {
    if ((old[k] || "") === (now[k] || "")) continue;
    const dd = el("dd");
    dd.append(el("del", text(old, k) || "empty"), " → ", el("ins", text(now, k) || "empty"));
    list.append(el("dt", label), dd);
  }
  return list;
}
const answerProfile = (path, body) => run(async () => { await api(path, { method: "POST", body: JSON.stringify(body) }); delete $("offerForm").dataset.edited; $("offerSaved").textContent = ""; await refresh(); });
let stateFor;
function drawProfileState() {
  const c = market.profile_new, box = $("profileState");
  box.hidden = !c;
  if (stateFor === (c?.hash ?? "")) return; // keeps the focus on a button
  stateFor = c?.hash ?? "";
  if (!c) return;
  const mine = JSON.stringify(market.profile), answer = accept => answerProfile("/v1/market/profile/answer", { hash: c.hash, accept });
  box.replaceChildren(el("strong", c.operator ? "The operator suggests this change" : "Waiting for the operator"),
    el("p", c.operator ? "Others see it only after you accept." : "Others see the old details until the operator accepts.", "muted"), profileDiff(market.profile, c.profile),
    ...c.note ? [el("p", `The operator says: ${c.note}`)] : [],
    c.operator ? actionsRow(button("Decline", () => answer(false), "ghost danger"), button("Accept", () => answer(true), "")) : actionsRow(button("Take back", () => answerProfile("/v1/market/profile", JSON.parse(mine)))));
}
function actionsRow(...buttons) {
  const row = el("div", "", "toolbar-actions");
  for (const b of buttons) b.type = "button";
  row.append(...buttons);
  return row;
}
let editing; // the company whose profile the operator edits
function editProfile(c) {
  editing = c;
  $("profileTitle").textContent = `Edit the profile of ${org(c.name)}`;
  $("profileError").textContent = "";
  $("profileForm").reset();
  fillProfile($("profileForm"), c.change?.profile ?? c.profile);
  $("profileDialog").showModal();
}
$("profileForm").onsubmit = async e => {
  e.preventDefault();
  $("profileError").textContent = "";
  try {
    await api("/v1/admin/profiles/" + editing.id, { method: "POST", body: JSON.stringify({ ...readProfile(e.target), note: e.target.elements.note.value }) });
    $("profileDialog").close();
    await refresh();
  } catch (err) { $("profileError").textContent = err.message; }
};
$("profileSearch").oninput = () => { at.profiles = 1; drawProfiles(); };
function drawProfiles() {
  const list = (market.profiles ?? []).filter(c => matches("profileSearch", c.name, org(c.name), c.profile.legal_name));
  rows($("mProfiles"), paged("profilePager", "profiles", list, 10, drawProfiles), c => {
    const what = el("td"), path = `/v1/admin/profiles/${c.id}`, answer = accept => answerProfile(path + "/answer", { hash: c.change.hash, accept });
    if (c.change) what.append(el("strong", c.change.operator ? "Waiting for the company" : "The company asks for this change"), profileDiff(c.profile, c.change.profile));
    else what.append(c.profile.about || "", profileFacts(c.profile));
    const edit = button("Edit", () => editProfile(c));
    return [identityCell(org(c.name), c.name), what, !c.change ? actions(edit) : c.change.operator ? actions(button("Take back", () => answerProfile(path, c.profile)), edit)
      : actions(edit, button("Decline", () => answer(false), "ghost danger"), button("Accept", () => answer(true), ""))];
  }, "No companies yet.");
}

// ---- your offer ----
let audience = []; // short names of the companies this one invites
function drawAudience() {
  const partners = new Map((market.incoming ?? []).map(r => [r.company.toLowerCase(), r.accepted])), m = market.mine, saved = m?.audience?.companies ?? [];
  const state = name => partners.get(name) ? "Partner" : partners.has(name) ? "Has asked for access. Answer under Partners" : !saved.includes(name) ? "Save to invite" : m.listed && m.approved ? "Invited, no answer yet" : "Invited once your offer is approved";
  $("audienceKnown").replaceChildren(...[...new Set([...partners.keys(), ...(market.companies ?? []).map(c => c.name)])].filter(c => !audience.includes(c)).map(c => new Option(org(c), c)));
  const now = JSON.stringify(audience.map(name => [name, state(name)])), list = $("audienceChosen");
  if (list.dataset.shown === now) return; // keeps the focus on a button
  list.dataset.shown = now;
  list.replaceChildren(...audience.map(name => {
    const li = el("li"), words = el("div"), remove = button("Remove", () => { audience = audience.filter(c => c !== name); audienceTyped(); });
    remove.type = "button";
    remove.ariaLabel = `Remove ${name}`;
    words.append(el("strong", org(name)), el("span", name, "sub"), el("span", state(name), "muted"));
    li.append(words, remove);
    return li;
  }), ...audience.length ? [] : [el("li", "Nobody invited yet.", "muted")]);
}
const audienceTyped = () => { $("offerForm").oninput(); drawAudience(); };
function addAudience() {
  const names = $("audienceName").value.split(/[,;\n]+/).map(slugOf).filter(Boolean);
  if (!names.length) return;
  audience = [...new Set([...audience, ...names])].sort();
  $("audienceName").value = "";
  audienceTyped();
}
$("audienceAdd").onclick = addAudience;
$("audienceName").onkeydown = e => { if (e.key === "Enter") { e.preventDefault(); addAudience(); } };
const canOffer = n => (n.isolated || n.sandboxed) && !n.private && !n.blocked;
function drawOffer() {
  const f = $("offerForm"), m = market;
  drawCertificate();
  drawProfileState();
  f.hidden = !me.company_admin;
  $("logoNow").replaceChildren(avatar(me.account, "avatar large", m.logo_new || m.logo));
  $("logoRemove").hidden = !(m.logo || m.logo_new);
  $("logoPick").textContent = m.logo || m.logo_new ? "Change logo" : "Upload logo";
  $("logoState").textContent = m.logo_new ? "Waiting for the operator. Until then others see your " + (m.logo ? "old logo." : "initials.") : m.logo ? "Shown on your company card and on each of your machines." : "PNG or JPEG, up to 1 MB. Square works best. Use only a logo that belongs to your company.";
  $("sellBox").hidden = $("offeredCard").hidden = $("offerSteps").hidden = !me.provider;
  if (!f.dataset.edited) {
    fillProfile(f, m.profile_new && !m.profile_new.operator ? m.profile_new.profile : { ...m.profile, about: m.profile?.about || m.mine.about });
    f.elements.listed.checked = !!m.mine.listed;
    fillTerms(f, m.mine.terms ?? {});
    f.elements.audience.value = m.mine.audience?.restricted ? "some" : "all";
    audience = [...m.mine.audience?.companies ?? []];
  }
  $("shortName").textContent = me.account;
  drawAudience();
  const mine = nodes.filter(canOffer), priced = mine.filter(n => n.price || !me.pricing);
  const steps = [
    ["Describe your company", !!(m.mine.about || m.profile?.about || m.profile_new?.profile.about), "Fill in the description and save."],
    ["Add a machine to share", !!mine.length, nodes.length ? "Choose Share next to a machine below." : "Open Hardware and add one.", nodes.length ? "" : "#/hardware"],
    ...me.pricing ? [["Set its price", !!priced.length, "Choose Manage next to the machine below."]] : [],
    ["Show your company", !!m.mine.listed, "Tick the box in the form and save."],
    ["Approval by the operator", !!(m.mine.listed && m.mine.approved), m.mine.listed ? "Waiting for the operator. Nothing for you to do." : "Starts when you show your company."],
  ];
  const left = steps.filter(s => !s[1]).length;
  $("offerTitle").textContent = left ? `${plural(left, "step")} left` : m.mine.audience?.restricted ? "Only companies you invite and your partners can find you" : "You are in the marketplace";
  $("offerChecks").replaceChildren(...steps.map(checkRow));
  rows($("mMachines"), paged("offeredPager", "offered", nodes, 10, drawOffer), n => {
    const size = el("td", `${n.cpu} CPU · ${amount(n.mem_mb)}`);
    if (cardText(n)) size.append(el("span", cardText(n), "sub"));
    return [el("td", `${short(n.owner)} #${n.id}`, "name"), size, el("td", hourly(n.price)), access(n)];
  }, "No machines yet. Add one on the Hardware page.");
  drawPreview();
}

// The company's card as others see it, with what is typed right now.
// The caller's own company, the way others see it.
function ownCompany(about, terms, profile) {
  const on = nodes.filter(n => canOffer(n) && n.online && !n.paused && (n.price || !me.pricing)), cards = {}, prices = on.map(n => n.price).filter(Boolean);
  for (const n of on) if (n.gpus) (cards[`${n.gpu_model}/${n.gpu_mem_mb}`] ??= { model: n.gpu_model, mem_mb: n.gpu_mem_mb, count: 0 }).count += n.gpus;
  return { id: "preview", name: me.account, logo: market.logo, about, status: "", terms, online: on.length, jobs: 0,
    standard: on.filter(n => !n.isolated).length, cpu: sum(on, "cpu"), mem_mb: sum(on, "mem_mb"), cards: Object.values(cards), countries: [...new Set(on.map(n => n.country).filter(Boolean))],
    price_from: Math.min(...prices, Infinity), price_to: Math.max(...prices, 0), profile: profile ?? {} };
}
// Conditions that shut out the provider's own machines, so that no partner's job can start there.
function shutBy(t) {
  const list = nodes.filter(canOffer), shut = [];
  const out = (off, text) => { if (off.length) shut.push([off, text]); };
  if (t.vm_only) out(list.filter(n => !n.isolated), "have no virtual machine isolation, which your conditions ask for");
  if (t.countries?.length) out(list.filter(n => !t.countries.includes(n.country)), `are not in ${t.countries.map(countryName).join(" or ")}, or state no country`);
  if (t.max_price) out(list.filter(n => n.price > t.max_price), `cost more than ${hourly(t.max_price)}`);
  const names = off => off.slice(0, 5).map(n => "#" + n.id).join(", ") + (off.length > 5 ? ` and ${off.length - 5} more` : "");
  return { list, all: new Set(shut.flatMap(([off]) => off)), why: shut.map(([off, text]) => `${names(off)}: ${text}.`) };
}
const blockedText = ({ list, all }) => all.size === list.length ? `With these conditions no partner can use ${list.length === 1 ? "your machine" : "any of your machines"}.` : `With these conditions partners cannot use ${all.size} of your ${list.length} machines.`;
const listOf = words => words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words.at(-1)}`;
const dayNames = days => listOf([1, 2, 3, 4, 5, 6, 0].filter(d => days.includes(d)).map(d => DAYS[d]));
const daysOff = t => t.days.length ? dayNames([0, 1, 2, 3, 4, 5, 6].filter(d => !t.days.includes(d))) : "";
// What the conditions mean for partners' jobs, in one or two sentences.
function termsSummary(t, { list, all }) {
  const open = list.filter(n => !all.has(n)), vm = open.filter(n => n.isolated).length, soft = open.length - vm;
  const hours = t.from !== t.to ? `from ${fullHour(t.from)} to ${fullHour(t.to)} UTC` : "at any time";
  if (list.length && !open.length) return `Partners' jobs cannot start on any of your ${list.length === 1 ? "machines" : `${list.length} machines`}.`;
  const where = !list.length ? "You share no machine yet" : open.length === list.length ? `on ${list.length === 1 ? "your machine" : `all ${list.length} of your machines`}` : `on ${open.length} of your ${list.length} machines`;
  const jail = !open.length ? "" : !soft ? " Each job runs in its own virtual machine." : !vm ? " Each job runs in its own gVisor sandbox." : ` Each job runs in its own virtual machine on ${vm} of them, and in a gVisor sandbox on ${soft}.`;
  return `Partners' jobs can start ${t.days.length ? `on ${dayNames(t.days)} only` : "every day"}, ${hours}${list.length ? `, ${where}.` : `. ${where}.`}${t.max_minutes ? ` A job can run for up to ${plural(t.max_minutes, "minute")}.` : ""}${jail}`;
}
function drawTermsBlock(t) {
  const shut = shutBy(t), { all, why } = shut, ul = el("ul");
  $("termsSum").textContent = termsSummary(t, shut);
  $("dayBoxes").hidden = !$("offerForm").elements.daymode.value;
  $("termsBlock").hidden = !all.size;
  ul.append(...why.map(text => el("li", text)));
  $("termsBlock").replaceChildren(el("strong", blockedText(shut)), ul,
    el("span", "Change them under Conditions. Companies that are your partners already keep the conditions they agreed to until they accept the new ones.", "muted"));
}
function drawPreview() {
  const f = $("offerForm").elements;
  $("aboutLeft").textContent = `${f.about.value.length} of 300 characters`;
  $("previewBox").hidden = !me.company_admin;
  const t = readTerms($("offerForm")), lines = termLines(t);
  drawTermsBlock(t);
  $("conditionsSum").textContent = lines.length ? `${lines.length} set` : "none: any partner, any time";
  $("offerPreview").replaceChildren(companyCard(ownCompany(f.about.value.trim(), t, readProfile($("offerForm"))), true));
}

// A titled table; nothing at all when it would be empty.
function tableCard(heading, note, list, cells, tone) {
  if (!list.length) return [];
  const card = el("div", "", "card flush" + (tone ? " " + tone : "")), bar = el("div", "", "cardbar"), words = el("div"), scroll = el("div", "", "scroll"), table = el("table", "", "people"), body = el("tbody");
  words.append(el("h2", heading), el("small", note, "muted"));
  bar.append(words);
  rows(body, list, cells, "");
  table.append(body);
  scroll.append(table);
  card.append(bar, scroll);
  return [card];
}

// ---- bookings ----
// A booking keeps a partner's machine for one company for a number of days. The
// consumer offers a price once; the answer is yes or no. The server enforces the rules; the page explains them.
const DAY = 864e5, NOTICE_DAYS = 7, EURO = 1e6;
let bookings = [], deal = null; // deal: what the drawer shows, a booking's id or a machine to ask for
const canBook = () => !!me.pricing && me.company && canManage();
const eur = n => "€" + (n / EURO).toLocaleString("en", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const lastOffer = b => b.offers[b.offers.length - 1];
const bookedNow = n => (n.booked ?? []).find(p => new Date(p.from) <= Date.now() && new Date(p.to) > Date.now());
const span = (from, to) => {
  const [a, b] = [new Date(from), new Date(to)];
  return `${when(from)} – ${a.toDateString() === b.toDateString() ? b.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) : when(to)}`;
};
const startText = at => at ? "from " + when(at) : "as soon as it is accepted";
const bookingOpen = b => b.state === "open", bookingOn = b => b.state === "booked" && new Date(b.ends_at) > Date.now();
// The provider's own words, which nobody checks. They must never look like facts.
function tagList(m) {
  const box = el("div", "", "ownTags");
  box.append(...(m.node_type ?? "").split(",").map(t => t.trim()).filter(Boolean).map(t => {
    const tag = el("span", t, "ownTag");
    tag.title = `${t}: a tag the provider wrote. It is not checked. CPUs, memory, disk and graphics card come from the agent.`;
    return tag;
  }));
  return box;
}
const tagCell = m => m.node_type ? cell(tagList(m)) : el("td", "–", "muted");
const sizeOf = m => [`${m.cpu} CPU`, amount(m.mem_mb), m.gpus ? `${m.gpus} × ${m.gpu_model || "GPU"}` : ""].filter(Boolean).join(" · ");
const machineOf = b => b.all ? `${b.all.length} machines` : b.machine ? `${short(b.machine)} #${b.node_id}` : `Machine #${b.node_id}`;
// Machines booked together show as one booking, as long as they share its fate.
function together(list) {
  const seen = new Map();
  for (const b of list) {
    const key = b.group_id ? [b.group_id, b.state, b.starts_at, b.ends_at, b.ended_by].join() : "one" + b.id;
    seen.set(key, [...seen.get(key) ?? [], b]);
  }
  return [...seen.values()].map(all => {
    if (all.length < 2) return all[0];
    all.sort((a, b) => a.id - b.id);
    const sum = f => all.reduce((n, b) => n + f(b), 0), downs = all.filter(b => b.down_since).length;
    return { ...all[0], all, downs, price: sum(b => b.price), paid: sum(b => b.paid), next_part: sum(b => b.next_part), hourly: sum(b => b.hourly),
      down_since: downs === all.length ? all[0].down_since : null, offers: all[0].offers.map((o, i) => ({ ...o, price: sum(b => b.offers[i].price) })) };
  });
}
const numbers = b => (b.all ?? [b]).map(b => b.node_id).sort((a, b) => a - b).map(n => "#" + n).join(", ");
// Days are paid a week at a time; the parts add up to the price.
const firstPart = (price, days) => Math.floor(price * Math.min(days, 7) / days);

function bookingState(b) {
  if (bookingOpen(b)) return b.my_turn ? ["Your answer", "amber"] : ["Waiting for them", "blue"];
  if (b.state === "booked") return !bookingOn(b) ? ["Ending", ""] : b.downs && !b.down_since ? [`${b.downs} of ${b.all.length} offline`, "red"] : b.down_since ? [b.all ? "Machines offline" : "Machine offline", "red"] : b.active ? ["Booked now", "green"] : ["Booked", "green"];
  return { declined: ["Declined", ""], withdrawn: ["Taken back", ""], expired: ["No answer", ""], taken: ["Booked by another company", ""], cancelled: ["Cancelled", ""],
    ended: b.broken ? ["Ended at once by the provider", "red"] : ["Completed", ""] }[b.state] ?? [b.state, ""];
}

// Everything about bookings, sorted by what has to happen next.
function drawBookings() {
  const mine = together(bookings), last = b => lastOffer(b) ?? { price: b.price, days: b.days };
  const line = b => {
    const o = last(b), open = bookingOpen(b), price = open ? o.price : b.price || o.price, days = open ? o.days : b.days || o.days;
    const time = el("td", b.starts_at ? span(b.starts_at, b.ends_at) : plural(days, "day")), cost = el("td", eur(price)), [state, tone] = bookingState(b), what = cell(chip(state, tone));
    time.append(el("span", b.starts_at ? plural(days, "day") : startText(o.starts_at), "sub"));
    cost.append(el("span", `${eur(price / days)} per day`, "sub"));
    if (open) what.append(el("span", `Until ${when(b.answer_by)}`, "sub"));
    else if (bookingOn(b) && b.ended_by) what.append(el("span", "Ends early", "sub"));
    const act = el("div", "", "row-actions");
    act.append(button(open && b.my_turn && canManage() ? "Answer" : "Open", () => openBooking(b.id), open && b.my_turn && canManage() ? "" : "ghost"));
    return [identityCell(org(b.company), `${b.side === "provider" ? "Books your" : "You book"} ${b.all ? `${b.all.length} machines: ${numbers(b)}` : b.machine ? machineOf(b) : "machine #" + b.node_id}`, b.company), time, cost, what, cell(act, "right")];
  };
  const open = mine.filter(bookingOpen), on = mine.filter(bookingOn).sort((a, b) => new Date(a.starts_at) - new Date(b.starts_at));
  const parts = [
    ...tableCard("Waiting for your answer", "Accept or decline. Without an answer a request ends by itself.", open.filter(b => b.my_turn), line, "urgent"),
    ...tableCard("Waiting for the other company", "You get an email when they answer.", open.filter(b => !b.my_turn), line),
    ...tableCard("Booked", "Now and later. The price no longer changes.", on, line),
    ...tableCard("Earlier", "", paged("bookingPager", "bookings", mine.filter(b => !bookingOpen(b) && !bookingOn(b)), 10, drawBookings), line)];
  if (!mine.length) {
    const none = el("div", "", "card empty"), books = me.consumer && canBook();
    none.append(el("h2", "No bookings yet"), el("p", books ? "Book a partner's machine for days or months, at the start price or your own. Nobody else can use it during that time." : "When a partner asks to book one of your machines, you answer here.", "muted"));
    if (books) none.append(button("Choose a machine", () => { location.hash = "#/market/machines"; }, ""));
    parts.push(none);
  }
  $("bookingsList").replaceChildren(...parts);
}

// openBooking shows one booking; askToBook asks for a machine.
function openBooking(id, alone = false) { showDeal({ id, alone }); }
function askToBook(m, start = null, days = 30, count = 1) { showDeal({ machine: m, start, days, count }); }
function showDeal(d) {
  deal = { ...d, writing: !d.id };
  $("bookingError").textContent = "";
  if (deal.writing) fillOffer(deal.start, deal.days, 0);
  drawDeal();
  if (!$("booking").open) $("booking").showModal();
  document.querySelector("#booking .body").scrollTop = 0;
  document.activeElement?.blur();
}
const dayValue = d => new Date(d - new Date(d).getTimezoneOffset() * 6e4).toISOString().slice(0, 10);
function fillOffer(start, days, price) {
  const f = $("bookingForm").elements;
  f.startday.min = dayValue(Date.now() + DAY);
  f.startday.max = dayValue(Date.now() + 365 * DAY);
  f.when.value = start ? "date" : "now";
  f.startday.value = start ? dayValue(new Date(start).getTime()) : "";
  deal.exact = start || null; // keeps the hour of a start that is not changed
  f.days.value = days;
  f.count.value = deal.count ?? 1;
  f.total.value = price ? (price / EURO).toFixed(2) : "";
  f.message.value = "";
}
function readOffer() {
  const f = $("bookingForm").elements;
  let start = "";
  if (f.when.value === "date" && f.startday.value) {
    const day = f.startday.value;
    start = deal.exact && dayValue(new Date(deal.exact).getTime()) === day ? new Date(deal.exact).toISOString() : new Date(day + "T00:00").toISOString();
  }
  const days = Math.floor(+f.days.value) || 0, own = f.how.value !== "start", count = $("countBox").hidden ? 1 : Math.floor(+f.count.value) || 0;
  return { start, days, count, own, price: own ? Math.round((+f.total.value || 0) * 100) * EURO / 100 : startPrice(offers.find(o => o.id === deal.machine.id), days, count), message: f.message.value.trim() };
}

// What the provider asks for so many days; 0 if it states no price.
const stepOf = (list, days) => (list ?? []).filter(p => p.days <= days).at(-1);
// The same sum as the server's: whole cents, less the discount for a group.
function startPrice(offer, days, count = 1) {
  const all = (stepOf(offer?.book_prices, days)?.start ?? 0) * days * count, cent = EURO / 100;
  return offer?.group_from && count >= offer.group_from ? Math.floor(all / 100 * (100 - offer.group_off) / cent) * cent : all;
}
// Machines of the same owner that are the same in what matters, as the server picks them.
const kindOf = o => JSON.stringify([o.company, o.cpu, o.arch, o.gpus, o.gpu_model, Math.round(o.gpu_mem_mb / 1024), Math.round(o.mem_mb / 1024), o.standard, o.confidential, o.country, o.green, o.book_auto, o.book_prices, o.group_from, o.group_off]);
const alike = (offer, kind = kindOf(offer)) => offers.filter(o => o.bookable && kindOf(o) === kind);
const freeThen = (o, from, days) => !bookings.some(b => b.node_id === o.id && b.side === "consumer" && bookingOpen(b))
  && !(o.booked ?? []).some(p => new Date(p.from) < +from + days * DAY && new Date(p.to) > +from);
const freeOf = (offer, from, days) => alike(offer).filter(o => o.id === offer.id || (freeThen(o, from, days) && !working(o))).length;
// Somebody who was told no names a price for this type of machine again a day later.
const triedToday = m => bookings.some(b => (b.node_id === m.id || b.company === m.company && b.cpu === m.cpu && b.gpus === m.gpus && b.gpu_model === m.gpu_model && Math.round(b.mem_mb / 1024) === Math.round(m.mem_mb / 1024)) && b.side === "consumer" && b.state === "declined" && Date.now() - new Date(b.created_at) < DAY);

function drawDeal() {
  if (!deal) return;
  const b = !deal.id ? null : deal.alone ? bookings.find(b => b.id === deal.id) : together(bookings).find(b => (b.all ?? [b]).some(x => x.id === deal.id));
  if (deal.id && !b) return $("booking").close();
  const m = b ?? deal.machine, company = org(m.company), consumer = !b || b.side === "consumer", may = canManage(), open = b && bookingOpen(b);
  const offer = offers.find(o => o.id === (b ? b.node_id : m.id)), foot = [];
  $("bookingTitle").textContent = b ? machineOf(b) : `Book machine #${m.id}`;
  $("bookingSub").textContent = `${consumer ? "Provided by" : "Consumer:"} ${company} · ${sizeOf(m)}${b?.all ? " each" : ""}`;
  $("bookingLogo").replaceChildren(avatar(m.company, "avatar square"));
  $("bookingChip").replaceChildren(...b ? [chip(...bookingState(b))] : []);
  // Where it stands, in one sentence.
  const o = b && lastOffer(b), again = b && consumer && offer?.book_auto && b.state === "declined" ? startPrice(offer, o.days, b.all?.length) : 0, say = !b ? ["One offer, one answer.", offer?.book_auto ? "You get the answer at once." : `${company} accepts or declines within 48 hours.`]
    : open ? b.my_turn ? [`${company} offers ${eur(o.price)} for ${b.all ? `${b.all.length} machines and ` : ""}${plural(o.days, "day")}`, `${eur(o.price / o.days)} per day, ${startText(o.starts_at)}. Answer by ${when(b.answer_by)}.`]
      : [`Waiting for ${company}`, `They can answer until ${when(b.answer_by)}. Until then your offer binds you, unless you take it back.`]
    : b.state === "booked" ? b.downs && !b.down_since ? [`${b.downs} of ${b.all.length} machines offline`, "This time is not paid for. The others go on. Open a machine below to see what you can do."]
      : b.down_since ? [b.all ? "The machines are offline" : "The machine is offline", `Since ${when(b.down_since)}. This time is not paid for. After 24 hours the consumer can leave at once.`]
      : b.active ? [consumer ? `The ${b.all ? "machines are" : "machine is"} yours` : `${company} has booked ${b.all ? "these machines" : "this machine"}`, `Until ${when(b.ends_at)}. ${consumer ? "Your jobs there cost nothing more." : "Only their jobs run there."}`]
      : [`Starts on ${when(b.starts_at)}`, consumer ? `Choose ${b.all ? "one of the machines" : "the machine"} when you deploy a job, from then on.` : "Jobs of others that still run then move to other machines."]
    : o?.refused ? ["Your price was too low", again ? `You can still book at the start price: ${eur(again)} for ${plural(o.days, "day")}. You can name your own price again in 24 hours.` : "You can name your own price for this type of machine again in 24 hours."]
    : [bookingState(b)[0], b.state === "ended" ? `It ran until ${when(b.ends_at)}.` : "Nothing was booked and nothing is paid."];
  $("bookingState").replaceChildren(el("strong", say[0]), el("span", say[1]));

  // The agreement and its money.
  $("bookingFacts").hidden = !b || !b.agreed_at;
  if (b?.agreed_at) {
    const share = 1 - b.fee_percent / 100;
    facts($("bookingFacts"), [["Time", span(b.starts_at, b.ends_at)], ["Agreed", `${eur(b.price)} for ${plural(b.days, "day")} (${eur(b.price / b.days)} per day)`],
      ...consumer ? [["Paid so far", eur(b.paid)], ["Next payment", b.state === "booked" && b.next_at ? `${eur(b.next_part)} on ${when(b.next_at)}` : ""]]
        : [["You receive", b.ended_by ? "" : `${eur(b.price * share)} after the fee, if it runs to its end`], ["Paid to you", "After each week, for the time the machine was online"]],
      ["Ended early by", { consumer: "The consumer", provider: "The provider", offline: "The consumer, because the machine was offline", unpaid: "ComputeMesh, because the consumer's credit was used up" }[b.ended_by]]]);
  }

  // Each machine of a group can fail or end alone.
  $("bookingMachines").hidden = !b?.all;
  if (b?.all) $("memberList").replaceChildren(...b.all.map(x => {
    const li = el("li");
    li.append(el("strong", machineOf(x)), chip(...bookingState(x)), button("Open", () => openBooking(x.id, true)));
    return li;
  }));

  // What was offered before.
  $("bookingTalk").hidden = !b;
  if (b) $("bookingOffers").replaceChildren(...[...b.offers].reverse().map((o, i) => {
    const own = o.side === b.side, li = el("li", "", (own ? "own" : "") + (i || !open ? "" : " latest")), head = el("div");
    head.append(el("strong", own ? "Your offer" : `${company}'s offer`), since(o.created_at));
    li.append(head, el("p", `${eur(o.price)} for ${plural(o.days, "day")}, ${startText(o.starts_at)}`), el("span", [`${eur(o.price / o.days)} per day`, own && o.actor && `by ${o.actor}`, o.refused && "refused automatically"].filter(Boolean).join(" · "), "sub"));
    if (o.message) li.append(el("q", o.message));
    return li;
  }));

  $("bookingWrite").hidden = !deal.writing;
  if (deal.writing) {
    const taken = offer?.booked ?? [];
    $("bookingTaken").hidden = !taken.length;
    $("bookingTaken").textContent = "Already booked: " + taken.map(p => span(p.from, p.to)).join(", ") + ".";
  }
  const close = $("bookingClose");
  if (!may && (open || !b)) foot.push(el("span", "Your company admin answers", "muted"));
  else if (deal.writing) foot.push(deal.send = button("Send offer", () => sendOffer(m, offer, company), ""));
  else if (open) {
    foot.push(button(b.my_turn ? "Decline" : "Take back offer", () => closeTalk(b, company), "ghost danger"));
    if (b.my_turn) foot.push(button(`Accept ${eur(o.price)}`, () => acceptOffer(b, o, consumer, company), ""));
  } else if (again && may) foot.push(button(`Book for ${eur(again)}`, () => askToBook(offer, o.starts_at, o.days, b.all?.length), ""));
  else if (b) foot.push(...agreedButtons(b, consumer, company, may, offer));
  const group = deal.alone && b ? bookings.filter(x => x.group_id === b.group_id).length : 0;
  $("bookingActions").replaceChildren(close, ...group > 1 ? [button("Show the group", () => openBooking(b.id))] : [], ...foot);
  if (deal.writing) offerTyped();
}

// What an offer costs, next to what the same time costs without a booking.
function offerTyped() {
  if (!deal?.writing) return;
  const m = deal.machine, offer = offers.find(o => o.id === m.id) ?? m, f = $("bookingForm").elements, company = org(m.company);
  const days = Math.floor(+f.days.value) || 0, auto = offer.book_auto, tried = triedToday(m);
  // How many there are for these days, before the price for so many.
  const from = new Date(readOffer().start || Date.now()), team = teamFree(offer, from, days).length, most = Math.min(50, deal.together ? team : freeOf(offer, from, days));
  $("countBox").hidden = most < 2 && (+f.count.value || 1) < 2;
  f.count.max = most;
  $("countFree").textContent = `of ${most} free`;
  const net = offer.connected, linked = net ? alike(offer).filter(o => o.connected?.group === net.group && (o.id === offer.id || freeThen(o, from, days))).length : 0;
  $("netNote").hidden = linked < 2 && !deal.together;
  if (linked > 1) $("netNote").textContent = `${deal.together ? "Only machines of this group are booked" : `${linked} of them stand in one private network and are chosen first`}. Their agents measured it once, on ${when(net.at)}: ${[net.mbps && speedText(net.mbps), `answers within ${answerText(net.ms)}`].filter(Boolean).join(", ")}. ${team < 2 ? "One job cannot run on several of them together." : `One job can run on ${team === 2 ? "2" : "up to " + team} of them together, but slower than that, because its traffic is encrypted. Try a short booking first.`}`;
  else if (deal.together) $("netNote").textContent = "The other machines of this group are not free for these days. Choose fewer days or another start.";
  $("countNote").textContent = `You get all of them or none. If one fails later, the others stay booked and paid, and a job that runs on all of them stops.${offer.group_from ? ` From ${offer.group_from} machines you pay ${offer.group_off}% less.` : ""}`;
  const count = $("countBox").hidden ? 1 : Math.floor(+f.count.value) || 0, start = startPrice(offer, days, count);
  $("bookingTitle").textContent = count > 1 ? `Book ${count} machines` : `Book machine #${m.id}`;
  const each = count > 1 ? `${count} machines, ` : "";
  $("startDayBox").hidden = f.when.value !== "date";
  if (tried && f.how.value === "own" && start && auto) f.how.value = "start";
  if (!f.how.value || (!start && f.how.value === "start")) f.how.value = start ? "start" : "own";
  const a = readOffer(), rate = m.hourly ?? m.price ?? 0, normal = rate * 24 * days * count, list = offer.book_prices ?? [], used = stepOf(list, days);
  $("stepBox").hidden = !list.length;
  $("stepList").replaceChildren(...list.map(p => {
    const b = button("", () => { f.days.value = Math.max(days, p.days); offerTyped(); }, "step" + (p === used ? " on" : ""));
    b.append(el("span", stepName(p.days)), el("strong", eur(p.start)), el("small", count > 1 ? "per day and machine" : "per day"));
    return b;
  }));
  $("howBox").hidden = !start;
  $("howStart").textContent = `Pay the start price: ${eur(start)}`;
  $("howStartSub").textContent = auto ? "Booked at once" : `${company} still has to accept`;
  f.how[1].disabled = tried && auto;
  $("howOwnBox").classList.toggle("off", tried && auto);
  $("howOwnSub").textContent = tried ? "Possible again 24 hours after your last try" : auto ? "One try: yes or no at once" : "One try: yes or no within 48 hours";
  $("ownPrice").hidden = !a.own;
  const longer = list.find(p => p.days > days && days && start && startPrice(offer, p.days, count) <= start);
  $("longerHint").hidden = !longer;
  if (longer) $("longerHint").textContent = `${plural(longer.days, "day")} cost ${eur(startPrice(offer, longer.days, count))}, not more than ${plural(days, "day")}.`;
  facts($("offerSum"), [["Normal price", rate && days ? `${eur(normal)} for ${each}${plural(days, "day")}, if used all the time` : ""],
    ...a.price && days ? [[a.own ? "Your price" : "Start price", `${eur(a.price / days)} per day${count > 1 ? `, ${eur(a.price / days / count)} for each machine` : ""}${normal && a.price !== normal ? `, ${Math.abs(Math.round(100 - 100 * a.price / normal))}% ${a.price < normal ? "below" : "above"} the normal price` : ""}`],
      ["First payment", days <= 7 ? `${eur(a.price)} at the start, the whole price` : `${eur(firstPart(a.price, days))} at the start, then each week in advance`]] : []]);
  $("offerMessage").hidden = auto;
  $("offerBinds").textContent = `This offer binds your company. ${auto ? "If the price is accepted" : `If ${company} accepts it`}, ${count > 1 ? "the machines are" : "the machine is"} booked and you pay for the whole time, also when you do not use ${count > 1 ? "them" : "it"}.`;
  $("ownPriceName").textContent = count > 1 ? `Your price for all ${count} machines and the whole time` : "Your price for the whole time";
  if (deal.send) deal.send.textContent = auto && (!a.own || start && a.price >= start) ? `Book for ${eur(start)}` : "Send offer";
}
$("bookingForm").oninput = $("bookingForm").onchange = () => { $("bookingError").textContent = ""; offerTyped(); };
$("bookingForm").onsubmit = e => { e.preventDefault(); deal?.send?.click(); };
$("bookingClose").onclick = () => $("booking").close();
$("booking").onclose = () => { deal = null; };

// Sends something about a booking; an error stays in the drawer, next to the buttons.
async function bookingCall(path, body) {
  $("bookingError").textContent = "";
  for (const x of $("bookingActions").querySelectorAll("button")) x.disabled = true;
  try {
    const text = await (await api("/v1/bookings" + path, { method: "POST", body: JSON.stringify(body) })).text();
    await refresh();
    return text ? JSON.parse(text) : {};
  } catch (e) {
    $("bookingError").textContent = e.message;
    refresh().catch(() => {}); // the other side may just have answered
    return null;
  } finally { for (const x of $("bookingActions").querySelectorAll("button")) x.disabled = false; }
}
async function sendOffer(m, offer, company) {
  const { own, ...a } = readOffer(), f = $("bookingForm").elements, wrong = (text, field) => { $("bookingError").textContent = text; field.focus(); };
  if (f.when.value === "date" && !a.start) return wrong("Choose the start day.", f.startday);
  if (a.days < 1 || a.days > 365) return wrong("Choose 1 to 365 days.", f.days);
  if (a.count < 1 || a.count > +f.count.max && a.count > 1) return wrong(`Choose 1 to ${f.count.max} machines: no more are free for these days.`, f.count);
  if (!a.price) return wrong("Enter the price for the whole time.", f.total);
  const start = startPrice(offer, a.days, a.count), what = a.count > 1 ? `${a.count} machines` : `machine #${m.id}`;
  if (own && start) a.price = Math.min(a.price, start);
  if (offer?.book_auto && !await ask({ title: a.price === start ? `Book ${what} for ${eur(start)}?` : `Offer ${eur(a.price)} for ${what}?`,
    text: `${deal.together && a.count > 1 ? "All in one connected group. " : ""}${plural(a.days, "day")}, ${a.start ? "from " + when(a.start) : "starting now"}.${a.price < start ? " If it is accepted, it is booked at once. You have one try in 24 hours." : ""}`,
    ok: a.price === start ? "Book now" : "Send offer", points: bindingPoints(true, a.price, a.days, company) })) return;
  const done = await bookingCall("", { ...a, node_id: m.id, together: !!deal.together && a.count > 1 });
  if (!done) return;
  showDeal({ id: done.id });
  if (location.hash.startsWith("#/market")) location.hash = "#/market/bookings";
}
const bindingPoints = (consumer, price, days, company) => consumer ? [
  days <= 7 ? `You pay ${eur(price)} at the start.` : `You pay ${eur(firstPart(price, days))} at the start, then each week in advance, ${eur(price)} in total.`,
  "You pay for the whole time, also when you do not use the machine. Hours when it is offline are paid back.",
  days < 7 ? "A booking of less than 7 days cannot be ended early for money back." : "To end it early you give 7 days' notice."]
  : [`Only ${company} can use the machine during that time. Your own jobs cannot run on it.`, "You are paid after each week, for the time the machine was online.",
    days < 7 ? "If you end it early, you are paid for the time they had, and your profile shows it." : "To end it early you give 7 days' notice. Ending it at once is possible, but your profile shows it."];
async function acceptOffer(b, o, consumer, company) {
  if (await ask({ title: `Accept ${eur(o.price)} for ${plural(o.days, "day")}?`, text: `${b.all ? `${b.all.length} machines (${numbers(b)})` : `Machine #${b.node_id}`}, ${o.starts_at ? "from " + when(o.starts_at) : "starting now"}. This books ${b.all ? "all of them" : "the machine"}.`, ok: "Accept and book", points: bindingPoints(consumer, o.price, o.days, company) }))
    await bookingCall(`/${b.id}/accept`, { offer_id: o.id });
}
async function closeTalk(b, company) {
  if (await ask({ title: b.my_turn ? `Decline the offer of ${company}?` : "Take back your offer?", text: "The request ends. Nothing is booked and nothing is paid.", ok: b.my_turn ? "Decline" : "End request", danger: true }))
    await bookingCall(`/${b.id}/decline`, {});
}

// ---- a machine's price list ----
const stepName = days => days === 1 ? "1 day or more" : `${days} days or more`;
const stepsKey = list => JSON.stringify((list ?? []).map(p => [p.days, p.start, p.least ?? 0]));
function fillSteps(n) {
  const list = n.book_prices ?? [], usual = [1, 3, 7], days = list.every(p => usual.includes(p.days)) ? usual : list.map(p => p.days);
  $("priceSteps").replaceChildren(...days.map(d => {
    const p = list.find(p => p.days === d) ?? {}, tr = el("tr");
    tr.dataset.days = d;
    tr.append(el("td", stepName(d)), ...[["start", "Start price"], ["least", "Lowest price"]].map(([key, name]) => {
      const unit = el("span", "", "unit"), input = el("input");
      Object.assign(input, { type: "number", min: 0, max: 24000, step: 0.01, value: p[key] ? (p[key] / EURO).toFixed(2) : "", ariaLabel: `${name} per day for ${stepName(d)}`, placeholder: key === "start" ? "–" : "Start price" });
      unit.append(input, el("em", "€"));
      return cell(unit);
    }));
    return tr;
  }));
}
function readSteps() {
  const cents = v => Math.round((+v || 0) * 100) * EURO / 100;
  return [...$("priceSteps").children].map(tr => { const [start, least] = [...tr.querySelectorAll("input")].map(i => cents(i.value)); return { days: +tr.dataset.days, start, least }; }).filter(p => p.start || p.least);
}
// Machines with the same processor, memory and card, as the server compares them.
const sameType = n => nodes.filter(o => o.id !== n.id && o.cpu === n.cpu && o.arch === n.arch && o.gpus === n.gpus && o.gpu_model === n.gpu_model && Math.round(o.mem_mb / 1024) === Math.round(n.mem_mb / 1024));
function drawSameType(n) {
  const others = sameType(n);
  $("groupPrice").hidden = !others.length;
  $("sameTypeBox").hidden = !others.length;
  $("sameTypeText").textContent = `Use these prices for all ${others.length + 1} machines of this type`;
  $("sameTypeSub").textContent = `${sizeOf(n)}. It replaces the price list of ${others.map(o => `${short(o.owner)} #${o.id}`).slice(0, 4).join(", ")}${others.length > 4 ? ` and ${others.length - 4} more` : ""}.`;
}

// What each side can still do about an agreed booking; the same rules as the server's.
function agreedButtons(b, consumer, company, may, offer) {
  const list = [], notice = Date.now() + NOTICE_DAYS * DAY, end = (label, title, why, now) => button(label, async () => {
    const points = [...why, "You stay partners."];
    if (await ask({ title, ok: "End booking", danger: true, points: b.all ? [`This ends all ${b.all.length} machines. To end only one, open it in the list.`, ...points] : points })) await bookingCall(`/${b.id}/end`, { now, all: !!b.all });
  }, "ghost danger");
  if (!bookingOn(b)) {
    if (consumer && may && offer?.bookable) list.push(button("Book again", () => askToBook(offer, null, b.days || 30, b.all?.length), ""));
    return list;
  }
  if (may && new Date(b.starts_at) > notice) list.push(end("Cancel booking", "Cancel this booking?", ["It starts in more than 7 days, so cancelling is free for both sides."], false));
  else if (may && consumer) {
    if (b.down_since && Date.now() - new Date(b.down_since) >= DAY) list.push(end("Leave now", "Leave this booking now?", ["The machine has been offline for more than 24 hours.", "You get the days you paid for and did not have back."], false));
    else if (b.days >= NOTICE_DAYS && !b.ended_by && new Date(b.ends_at) > notice) list.push(end("End early…", "End this booking early?", [`It ends in 7 days, on ${when(notice)}.`, "You pay until then. Days you paid for after that are paid back.", "This cannot be undone."], false));
  } else if (may) {
    if (b.days >= NOTICE_DAYS && !b.ended_by && new Date(b.ends_at) > notice) list.push(end("End in 7 days…", "End this booking with 7 days' notice?", [`It ends on ${when(notice)}. ${company} pays until then.`, "Your profile does not show this as broken.", "This cannot be undone."], false));
    list.push(end("End now…", "End this booking at once?", [b.active ? `Jobs of ${company} get 2 minutes to save their files, then they stop.` : `It does not start, and ${company} pays nothing.`, "You are paid only for the time they had.", "Your profile shows other companies that you broke a booking."], true));
  }
  if (consumer && may && offer?.bookable && !b.ended_by) list.push(button("Ask for more days", () => askToBook(offer, b.ends_at, 7, b.all?.length)));
  if (consumer && b.active && me.consumer && offer && !b.down_since) list.push(button("Deploy a job", () => { $("booking").close(); return openDeploy(0, b.node_id); }, ""));
  return list;
}
// What an owner breaks by taking a machine back or removing it; [] if nothing.
const breaks = (n, later) => (later ? (n.booked ?? []).length : n.booked_by) ? [`This machine is booked${n.booked_by ? ` by ${org(n.booked_by)}` : ""}. The booking ends ${n.booked_by ? "at once" : "before it starts"}, you are paid only for the time they had, and your profile shows that you broke it.`] : [];

// ---- partners ----
function drawPartners() {
  const m = market, admin = me.company_admin, asked = (m.incoming ?? []).filter(r => !r.accepted), using = (m.incoming ?? []).filter(r => r.accepted);
  const waiting = admin && me.provider ? (m.mine?.audience?.companies ?? []).filter(name => !(m.incoming ?? []).some(r => r.company.toLowerCase() === name)) : [];
  const theirs = (m.companies ?? []).filter(c => c.status === "partner"), sent = (m.companies ?? []).filter(c => c.status === "requested" && !c.invited);
  const block = tableCard;
  $("partnersSub").textContent = me.provider ? "Who may use your machines, and whose machines you may use." : "The companies whose machines you may use.";
  $("invitePartner").hidden = !admin || !me.provider;
  const does = (...buttons) => { const box = el("div", "", "row-actions"); box.append(...buttons); return cell(box, "right"); };
  const shown = [
    ...block("Waiting for your answer", "Nothing of theirs runs on your machines until you accept.", asked,
      r => [partnerCell(r.company, r, `Asked to use your machines on ${onDate(r.requested_at)}`),
        does(...admin ? [button("Decline", async () => await ask({ title: `Decline ${org(r.company)}?`, text: "They are told by email. They can ask again.", ok: "Decline", danger: true }) && send("incoming", { company: r.company })),
          button("Accept", () => acceptPartner(r.company), "")] : [el("span", "Your company admin answers", "muted")])], "urgent"),
    ...block("Invitations for you", "Accept their conditions and you can run jobs at once.", invitations(),
      c => [partnerCell(c.name, c, `${c.online ? plural(c.online, "machine") + " online" : "No machine online"}${me.pricing && c.price_from ? ` · from ${price2(c.price_from)} per hour` : ""}`),
        does(...admin ? [button("Decline", () => declineInvite(c)), button("Accept", () => joinInvited(c), "")] : [el("span", "Your company admin answers", "muted")])], "urgent"),
    ...block("Companies you invited", m.mine?.listed && m.mine?.approved ? "They get access when they accept your conditions." : "They are told once your offer is in the marketplace.",
      admin && me.provider ? [...companyInvites, ...waiting.map(name => ({ name }))] : [],
      i => i.name ? [identityCell(org(i.name), i.name), badges([chip("No answer yet", "amber")]), does(button("Take back", () => takeBack(i)))]
        : [identityCell(i.company, `${i.first_name} ${i.last_name} · ${i.email}`), badges([i.registered ? chip("Operator is checking", "blue") : chip(`Link works until ${onDate(i.expires_at)}`, "amber")]),
          does(...i.registered ? [] : [button("New link", () => inviteAgain(i))], button("Take back", () => takeBack(i)))]),
    ...block("Companies that use your machines", "Pause a company for a while, or stop sharing with it.", using, r => [partnerCell(r.company, r, r.accepted_at ? `Partner since ${onDate(r.accepted_at)}` : "Partner"),
      badges([...r.paused ? [chip("Paused", "amber")] : [], ...m.mine?.listed && otherTerms(r.agreement, m.mine.terms) ? [chip("Has your earlier conditions")] : [], chip(r.running ? `${plural(r.running, "job")} running` : "No jobs running", r.running ? "green" : ""), ...r.booked ? [chip(plural(r.booked, "booking"), "blue")] : [],
        ...me.pricing ? [chip(`${eur(r.earned)} earned in 30 days`)] : []]),
      ...admin ? [does(r.paused ? button("Resume", () => resumePartner(r), "") : button("Pause", () => pausePartner(r)), button("Stop sharing", () => endUse(r), "ghost danger"))] : []]),
    ...block("Companies whose machines you use", "", theirs, c => [partnerCell(c.name, c, `${c.online ? plural(c.online, "machine") + " online" : "No machine online"}${c.accepted_at ? ` · partner since ${onDate(c.accepted_at)}` : ""}`),
      badges([...c.paused ? [chip("They paused sharing with you", "amber")] : [], ...hasNewTerms(c) ? [chip("New conditions", "blue")] : []]),
      ...me.consumer || admin ? [does(...reviewButton(c), ...me.consumer ? [runWith(c)] : [], ...admin ? [button("End partnership", () => endAccess(c), "ghost danger")] : [])] : []]),
    ...block("Requests you sent", "You get an email when they answer.", sent, c => [partnerCell(c.name, c, "Waiting for their answer"),
      ...admin ? [does(button("Withdraw", () => endAccess(c)))] : []]),
  ];
  if (!shown.length) {
    const none = el("div", "", "card empty");
    none.append(el("h2", "No partners yet"), el("p", me.provider ? "Invite a company to use your machines, or request access to theirs." : "Request access to a company to run jobs on its machines.", "muted"),
      button("Find capacity", () => { location.hash = "#/market"; }, ""));
    shown.push(none);
  }
  $("partnersBox").replaceChildren(...shown);
}
// Invitations to companies that are not here yet. Loaded on arrival and after a change.
let companyInvites = [], inviteMail = false;
async function loadInvites() {
  if (!me.company_admin || !me.provider) return;
  const got = await (await api("/v1/market/invitations")).json();
  companyInvites = got.invitations ?? [];
  inviteMail = got.mail;
  drawPartners();
}
function inviteHow() {
  const f = $("inviteCompanyForm").elements, fresh = f.how.value === "new";
  $("inviteNew").hidden = !fresh;
  $("inviteKnown").hidden = fresh;
  for (const name of ["company", "first_name", "last_name", "email", "expected"]) f[name].required = fresh;
  f.short.required = !fresh;
  $("inviteCompanySend").textContent = !fresh ? "Invite" : inviteMail ? "Send invitation" : "Create link";
}
const invitePage = done => { $("inviteCompanyForm").hidden = done; $("inviteCompanyDone").hidden = !done; };
// The link is shown once: the server keeps only its hash.
function showInvite(made) {
  invitePage(true);
  $("inviteDoneTitle").textContent = made.sent ? `Invitation sent to ${made.email}` : "Send this link to your contact";
  $("inviteDoneText").textContent = (made.sent ? "Ask them to check spam. You can also send them the link yourself." : `This server sends no email, so send the link to ${made.email} yourself.`) + " It is shown only once. Give it to nobody else.";
  $("inviteLink").textContent = `${location.origin}/#/join/${made.token}`;
  $("inviteCopy").textContent = "Copy link";
  if (!$("inviteCompany").open) $("inviteCompany").showModal();
}
$("invitePartner").onclick = () => { $("inviteCompanyForm").reset(); $("inviteCompanyError").textContent = ""; invitePage(false); inviteHow(); $("inviteCompany").showModal(); };
$("inviteCompany").onclose = () => { $("inviteLink").textContent = ""; };
$("inviteCompanyForm").onchange = inviteHow;
$("inviteCopy").onclick = () => run(async () => { await navigator.clipboard.writeText($("inviteLink").textContent); $("inviteCopy").textContent = "Copied"; });
$("inviteCompanyForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements, fresh = f.how.value === "new";
  $("inviteCompanyError").textContent = "";
  $("inviteCompanySend").disabled = true;
  try {
    const res = await api("/v1/market/invitations", { method: "POST", body: JSON.stringify(fresh
      ? { company: f.company.value, first_name: f.first_name.value, last_name: f.last_name.value, email: f.email.value, expected: f.expected.checked }
      : { company: slugOf(f.short.value) }) });
    if (fresh) showInvite(await res.json()); else $("inviteCompany").close();
    await refresh();
    await loadInvites();
  } catch (err) { $("inviteCompanyError").textContent = err.message; }
  $("inviteCompanySend").disabled = false;
};
const inviteAgain = i => run(async () => {
  if (!await ask({ title: `New link for ${i.company}?`, text: `The old link stops working. The new one works for 14 days${inviteMail ? ` and is emailed to ${i.email}` : ""}.`, ok: inviteMail ? "Send again" : "Create link" })) return;
  showInvite(await (await api("/v1/market/invitations/" + i.id, { method: "POST" })).json());
  await loadInvites();
});
const takeBack = i => run(async () => {
  if (!await ask({ title: `Take back the invitation of ${i.name ? org(i.name) : i.company}?`, text: i.name ? "They can no longer accept it." : i.registered ? "Their registration stays with the operator, but they do not get on your list." : "The link stops working and the contact's details are deleted.", ok: "Take back", danger: true })) return;
  await (i.name ? api("/v1/market/invitations", { method: "POST", body: JSON.stringify({ company: i.name, end: true }) }) : api("/v1/market/invitations/" + i.id, { method: "DELETE" }));
  await refresh();
  await loadInvites();
});

for (const name of ["from", "to"]) $("offerForm").elements[name].replaceChildren(...Array.from({ length: name === "to" ? 25 : 24 }, (_, h) =>
  new Option(`${String(h).padStart(2, "0")}:00`, h)));
function fillTerms(f, t) {
  const e = f.elements;
  e.from.value = t.from || 0;
  e.to.value = t.to || 0;
  e.max_minutes.value = t.max_minutes || "";
  e.max_price.value = t.max_price ? t.max_price / 1e6 : "";
  e.countries.value = (t.countries ?? []).join(", ");
  drawTermCountries();
  e.vm_only.checked = !!t.vm_only;
  e.notes.value = t.notes ?? "";
  for (const box of f.querySelectorAll("[name=day]")) box.checked = !!t.days?.includes(+box.value);
  e.daymode.value = t.days?.length ? "some" : "";
}
const chosenDays = f => [...f.querySelectorAll("[name=day]:checked")].map(b => +b.value);
const readTerms = f => ({
  from: +f.elements.from.value, to: +f.elements.to.value,
  days: f.elements.daymode.value && chosenDays(f).length < 7 ? chosenDays(f) : [], // []: every day
  max_minutes: +f.elements.max_minutes.value, max_price: Math.round(+f.elements.max_price.value * 1e6),
  countries: f.elements.countries.value.split(/[\s,]+/).filter(Boolean),
  vm_only: f.elements.vm_only.checked, notes: f.elements.notes.value,
});
// Countries are chosen one by one; the field keeps their codes.
const termCountries = () => $("offerForm").elements.countries.value.split(/[\s,]+/).filter(Boolean);
function drawTermCountries() {
  const now = termCountries(), add = $("addCountry");
  const set = codes => { $("offerForm").elements.countries.value = codes.join(", "); drawTermCountries(); $("offerForm").dispatchEvent(new Event("input")); };
  $("countryChips").replaceChildren(...now.map(c => {
    const b = button(countryName(c) + " ×", () => set(now.filter(x => x !== c)), "chip");
    b.type = "button"; b.ariaLabel = "Remove " + countryName(c);
    return b;
  }));
  countryOptions(add, COUNTRIES.filter(c => !now.includes(c)), now.length ? "Add another country" : "Any country");
  add.oninput = e => { e.stopPropagation(); if (add.value) set([...now, add.value]); };
}
async function sendLogo(image) {
  $("offerError").textContent = "";
  try {
    await api("/v1/market/logo", { method: "POST", body: JSON.stringify({ image }) });
    await refresh();
  } catch (e) { $("offerError").textContent = $("logoState").textContent = e.message; }
}
$("logoPick").onclick = () => $("logoFile").click();
$("logoRemove").onclick = () => run(async () => { if (await ask({ title: "Remove your logo?", text: "Others see your initials instead.", ok: "Remove", danger: true })) await sendLogo(""); });
$("logoFile").onchange = () => {
  const file = $("logoFile").files[0], reader = new FileReader();
  $("logoFile").value = "";
  if (!file) return;
  if (file.size > 1 << 20) { $("logoState").textContent = "The logo must be smaller than 1 MB."; return; }
  reader.onload = () => sendLogo(reader.result.split(",")[1] ?? "");
  reader.readAsDataURL(file);
};
$("offerForm").oninput = () => { $("offerForm").dataset.edited = "1"; $("offerSaved").textContent = "Not saved yet"; drawPreview(); };
$("offerForm").onsubmit = async e => {
  e.preventDefault();
  const form = e.target, f = form.elements, save = form.querySelector(".actions button"), about = f.about.value.trim();
  const post = (path, body) => api("/v1/market/" + path, { method: "POST", body: JSON.stringify(body) });
  addAudience(); // a name that was typed but not added counts
  $("offerError").textContent = "";
  if (me.provider) {
    const t = readTerms(form), shut = shutBy(t), off = daysOff(t);
    if (f.daymode.value && !chosenDays(form).length) return void ($("conditions").open = true, $("offerError").textContent = "Choose at least one day, or Every day.");
    if ((off || shut.all.size) && otherTerms(t, market.mine.terms) && !await ask({ title: "Save these conditions?", text: termsSummary(t, shut),
      points: [...off ? [`Jobs will not start on ${off}.`] : [], ...shut.all.size ? [blockedText(shut), ...shut.why] : []], ok: "Save" })) return;
  }
  save.disabled = true;
  try {
    await post("profile", readProfile(form));
    // A listed description changes when the operator accepts the profile.
    if (me.provider) await post("listing", { listed: f.listed.checked, about: market.mine.approved ? market.mine.about : about, terms: readTerms(form), audience: { restricted: f.audience.value === "some", companies: audience } });
    delete form.dataset.edited;
    await refresh();
    $("offerSaved").textContent = market.profile_new && !market.profile_new.operator ? "Sent to the operator" : "Saved";
  } catch (err) { $("offerError").textContent = err.message; }
  save.disabled = false;
};
$("moreFilters").onclick = () => {
  const box = $("extraFilters");
  box.hidden = !box.hidden;
  $("moreFilters").ariaExpanded = String(!box.hidden);
};
// ---- CI/CD ----
const CI_HOSTS = {
  github: { token: "GitHub token", placeholder: "github_pat_…", repo: "your-name/your-repo",
    where: "Save it as .github/workflows/build.yml. Run it from the Actions tab on GitHub.",
    workflow: "name: build\non: workflow_dispatch\njobs:\n  build:\n    runs-on: [self-hosted, computemesh]\n    steps:\n      - run: echo hello from ComputeMesh" },
  gitlab: { token: "GitLab token", placeholder: "glpat-…", repo: "your-group/your-project",
    where: "Save it as .gitlab-ci.yml. Run it from Build → Pipelines. The image: keyword is ignored: steps run in GitLab's runner image.",
    workflow: "build:\n  tags: [computemesh]\n  script:\n    - echo hello from ComputeMesh" },
};
let ciTab = "github";
function pickCIHost() {
  const f = $("ciForm").elements, host = CI_HOSTS[f.provider.value];
  $("ciTokenLabel").textContent = host.token;
  f.token.placeholder = host.placeholder;
  f.repo.placeholder = host.repo;
  $("ciServer").hidden = f.provider.value !== "gitlab";
  $("ciHelpGitHub").hidden = f.provider.value !== "github";
  $("ciHelpGitLab").hidden = f.provider.value !== "gitlab";
}
// The file that sends a build here, for the chosen service.
function drawWorkflow() {
  tabs($("ciTabs"), [["github", "GitHub Actions"], ["gitlab", "GitLab CI"]], ciTab, t => { ciTab = t; drawWorkflow(); });
  $("ciWhere").textContent = CI_HOSTS[ciTab].where;
  // Unchanged text is left alone, so a selection survives the periodic redraw.
  if ($("ciWorkflow").textContent !== CI_HOSTS[ciTab].workflow) $("ciWorkflow").textContent = CI_HOSTS[ciTab].workflow;
}
const openCI = () => { $("ciError").textContent = ""; $("ciForm").elements.token.value = ""; pickCIHost(); $("ciDialog").showModal(); };
$("ciOpen").onclick = openCI;
$("ciForm").elements.url.oninput = e => {
  const base = /^https:\/\/[^\/]+/.exec(e.target.value)?.[0] ?? "https://gitlab.com";
  $("ciHelpGitLab").querySelector("a").href = base + "/-/user_settings/personal_access_tokens";
};
$("ciForm").elements.provider.onchange = () => { $("ciError").textContent = ""; $("ciForm").elements.token.value = ""; pickCIHost(); };

async function drawCI() {
  drawWorkflow();
  const list = await (await api("/v1/ci")).json() ?? [];
  rows($("ciList"), list, c => {
    const state = cell(badge(c.error ? "failed" : c.checked_at ? "online" : "pending"));
    state.firstChild.textContent = c.error ? "problem" : c.checked_at ? "watching" : "starting";
    state.append(el("span", c.error || (c.checked_at ? "" : "First check within 30 seconds"), "sub"));
    if (c.checked_at && !c.error) state.lastChild.append("Checked ", since(c.checked_at));
    const repo = el("td", c.repo, "name");
    repo.append(el("span", c.provider === "gitlab" ? c.url ? `GitLab · ${c.url.slice(8)}` : "GitLab" : "GitHub", "sub"));
    return [repo, state, el("td", `${c.cpu} CPU · ${amount(c.mem_mb)}`), el("td", c.builds, "right"),
      dots(c.repo, () => [["Disconnect", async () => {
        if (!await ask({ title: `Disconnect ${c.repo}?`, text: "Its token is deleted and new builds are no longer picked up.", ok: "Disconnect", danger: true })) return;
        await api(`/v1/ci/${c.id}`, { method: "DELETE" });
        await drawCI();
      }, { danger: true }]])];
  }, blank("No repository yet", "Connect one, and its builds run on your own machines.", button("Connect repository", openCI, "")));
  // Builds run only on your own machines, so say so before they sit waiting.
  const need = list.length ? Math.max(...list.map(c => c.mem_mb)) : 1024;
  const fits = nodes.some(n => n.online && !n.paused && n.mem_mb >= need && (n.isolated || n.sandboxed || !n.shared));
  $("ciWarn").hidden = fits;
  $("ciWarn").textContent = `No machine of your own is online with ${amount(need)} of memory, so builds will wait. ` +
    (me.provider ? "Add one on the Hardware page." : "Turn on hardware sharing in Settings, then add one.");
}
$("ciForm").onsubmit = e => {
  e.preventDefault();
  const form = e.target, f = form.elements, send = form.querySelector("button:not([type])");
  $("ciError").textContent = "";
  send.disabled = true;
  run(async () => {
    try {
      await api("/v1/ci", { method: "POST", body: JSON.stringify({ provider: f.provider.value, url: f.provider.value === "gitlab" ? f.url.value : "", repo: f.repo.value, token: f.token.value, cpu: +f.cpu.value, mem_mb: Math.round(+f.mem.value * 1024), arch: f.arch.value }) });
      ciTab = f.provider.value;
      f.repo.value = f.token.value = "";
      $("ciDialog").close();
      await drawCI();
    } catch (error) {
      $("ciError").textContent = error.message;
    } finally {
      send.disabled = false;
    }
  });
};

// ---- AI assistants ----
const KEY_ROLES = {
  viewer: { name: "Viewer", can: ["See jobs, logs and results", "See machines and prices", "See spending, earnings and partners"], cannot: ["Deploy or cancel jobs", "Change machines"] },
  jobs: { name: "Jobs", can: ["Everything a Viewer can", "Deploy and cancel jobs, using files in the assistant/ folder of your storage"], cannot: ["Change machines"] },
  manager: { name: "Manager", can: ["Everything Jobs can", "Change your machines' prices", "Make a machine owner-only or shared"], cannot: [] },
  admin: { name: "Admin", can: ["Everything a Manager can", "Partnerships, and adding and removing machines", "Manage team members, access keys, storage, profile and listing"], cannot: [] },
};
const NOT_ADMIN = ["Accept or end partnerships", "Add or remove machines", "Manage keys or team members"];

function drawRoles() {
  const form = $("keyCreate"), options = [...form.querySelectorAll("[name=role]")];
  for (const o of options) {
    o.disabled = o.value === "jobs" ? !me.consumer : o.value === "manager" ? !(me.provider && canManage())
      : o.value === "admin" ? !(me.company && me.company_admin) : false;
    o.closest("label").classList.toggle("off", o.disabled);
  }
  if (form.elements.role.value === "" || options.find(o => o.checked)?.disabled) options.find(o => !o.disabled).checked = true;
  const role = KEY_ROLES[form.elements.role.value];
  const can = role === KEY_ROLES.manager
    ? [me.consumer ? "Everything Jobs can" : "Everything a Viewer can", ...role.can.slice(1)] : role.can;
  $("roleCan").replaceChildren(...can.map(t => el("li", t)));
  $("roleCannot").replaceChildren(...[...(role === KEY_ROLES.manager && !me.consumer ? ["Deploy or cancel jobs"] : role.cannot), ...(role === KEY_ROLES.admin ? [] : NOT_ADMIN)].map(t => el("li", t)));
}
$("keyCreate").onchange = () => { drawRoles(); drawSetup(); };
let aiView = "";
let freshKey = "", aiTab = "claudeCode"; // the key is kept only while the page is open

// Members revoke their own keys, a company admin all of the company's.
const mayRevoke = k => !me.company || me.company_admin || k.created_by === me.name;

async function drawKeys() {
  drawRoles();
  drawSetup();
  const keys = await (await api("/v1/keys")).json() ?? [];
  // Someone who has keys mostly comes back to look after them.
  aiView ||= keys.length ? "keys" : "connect";
  tabs($("aiView"), [["connect", "Connect an assistant"], ["keys", "Access keys", keys.length]], aiView, t => { aiView = t; return drawKeys(); });
  $("aiConnect").hidden = aiView !== "connect";
  $("aiKeys").hidden = aiView !== "keys";
  const used = keys.filter(k => k.used_at).map(k => k.used_at).sort().at(-1);
  $("aiState").textContent = used ? "Last used " + when(used) : keys.length ? "Waiting for first use" : "Not set up";
  $("aiState").className = "badge " + (used ? "online" : keys.length ? "pending" : "");
  rows($("keyList"), keys, k => [el("td", k.name, "name"), cell(chip(KEY_ROLES[k.role]?.name ?? k.role, k.role === "admin" ? "amber" : "")), (() => { const by = el("td", k.created_by); const at = el("span", "", "sub"); at.append(since(k.created_at)); by.append(at); return by; })(),
    k.used_at ? cell(since(k.used_at)) : el("td", "Never", "muted"),
    el("td", !k.expires_at ? "No end" : (Date.parse(k.expires_at) < Date.now() ? "Ended " : "") + new Date(k.expires_at).toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" })), actions(...mayRevoke(k) ? [button("Revoke", async () => {
      if (!await ask({ title: `Revoke "${k.name}"?`, text: "Tools using this key stop working at once.", ok: "Revoke key", danger: true })) return;
      await api(`/v1/keys/${k.id}`, { method: "DELETE" });
      forgetKey();
      await drawKeys();
    })] : [])], blank("No access keys yet", "An assistant needs a key to act for you.", button("Connect an assistant", () => { aiView = "connect"; return drawKeys(); }, "")));
}

// How each assistant is connected. Those that can reach a web address use the
// hosted connector; Claude Desktop needs the small program on the computer.
function assistants(server, key) {
  const url = server + "/mcp", headers = { Authorization: "Bearer " + key }, json = o => JSON.stringify(o, null, 2);
  const program = `os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')\n` +
    `mkdir -p ~/.computemesh/bin\ncurl -fsSL ${server}/downloads/mcp-$os-$arch -o ~/.computemesh/bin/mcp\nchmod +x ~/.computemesh/bin/mcp\n` +
    `cat <<EOF\n{ "mcpServers": { "computemesh": {\n  "command": "$HOME/.computemesh/bin/mcp",\n` +
    `  "env": { "MESH_SERVER": "${server}", "MESH_API_KEY": "${key}" }\n} } }\nEOF`;
  return {
    claudeCode: { name: "Claude Code", help: "Run this once in a terminal. It works in every folder:",
      text: `claude mcp add --scope user --transport http computemesh ${url} --header "Authorization: Bearer ${key}"` },
    cursor: { name: "Cursor", help: "Add this to ~/.cursor/mcp.json:",
      text: json({ mcpServers: { computemesh: { url, headers } } }) },
    vscode: { name: "VS Code", help: "Run “MCP: Open User Configuration” from the command palette and add:",
      text: json({ servers: { computemesh: { type: "http", url, headers } } }) },
    desktop: { name: "Claude Desktop", help: "Run this in a terminal on your Mac or Linux computer. It downloads the connector and prints the settings:", text: program,
      after: "Then in Claude Desktop open Settings, Developer, Edit Config, add the printed settings and restart the app." },
    other: { name: "Other", help: "For assistants that connect to an MCP web address and let you set a header:",
      text: json({ mcpServers: { computemesh: { type: "http", url, headers } } }),
      after: "ChatGPT and Claude's web connectors need sign-in support that ComputeMesh does not have yet." },
  };
}

function drawSetup() {
  const all = assistants(location.origin, freshKey || "YOUR_ACCESS_KEY");
  // Unchanged text is left alone, so a selection survives the periodic redraw.
  const set = (id, text) => { if ($(id).textContent !== text) $(id).textContent = text; };
  set("aiHelp", all[aiTab].help);
  set("aiConfig", all[aiTab].text);
  set("aiAfter", all[aiTab].after ?? "");
  $("aiAfter").hidden = !all[aiTab].after;
  $("keyFresh").hidden = !freshKey;
  tabs($("aiTabs"), Object.entries(all).map(([id, a]) => [id, a.name]), aiTab, t => { aiTab = t; drawSetup(); });
  // A signal-only server takes no jobs from assistants, so do not suggest it.
  $("aiSignal").hidden = !me.signal_only;
  // Suggest only what this server and the chosen key's role can answer.
  const role = $("keyCreate").elements.role.value;
  set("ex2", role !== "jobs" ? "What have we spent this month, and on which jobs?"
    : me.signal_only ? "Show the files in my assistant folder and run text embeddings on one of them." : "Run a job that counts the words in this text, and show me the result.");
  set("ex3", me.signal_only ? "What kinds of jobs can I run on ComputeMesh?" : "Show the logs of my last job and explain why it failed.");
}

function forgetKey() {
  freshKey = "";
  drawSetup();
}
$("keyCreate").onsubmit = e => {
  e.preventDefault();
  const f = e.target;
  $("keyError").textContent = "";
  run(async () => {
    if (f.elements.role.value === "admin" && !await ask({ title: "Create an admin key?", danger: true, ok: "Create admin key",
      text: "This key can do everything you can for your company. Whoever has it, or an assistant that is misled, can invite people as company admins, create more keys, read your storage and remove machines. Revoking this key does not undo that: also check your Team page and key list." })) return;
    try {
      freshKey = (await (await api("/v1/keys", { method: "POST", body: JSON.stringify({ name: f.elements.name.value, role: f.elements.role.value, days: +f.elements.days.value }) })).json()).key;
      f.elements.name.value = "";
      await drawKeys();
    } catch (error) { $("keyError").textContent = error.message; }
  });
};
document.querySelectorAll("[data-copy]").forEach(b => b.onclick = () => run(async () => {
  await navigator.clipboard.writeText($(b.dataset.copy).textContent);
  b.textContent = "Copied";
  setTimeout(() => b.textContent = "Copy", 1500);
}));
// Do not leave a key on a page that is no longer being looked at.
addEventListener("hashchange", forgetKey);

// ---- billing ----
// Amounts arrive in millionths of a euro.
const money = n => (n <= -50 ? "−" : "") + price2(Math.abs(n));
// €0.35, and €0.0042 where the small digits matter.
// Totals read best in whole cents; only amounts under ten cents need more digits.
const euro = n => (n <= -50 ? "−" : "") + "€" + (Math.abs(n) / 1e6).toLocaleString("en", { minimumFractionDigits: 2, maximumFractionDigits: Math.abs(n) >= 1e5 ? 2 : 4 });
// Whole cents need two digits; everything else gets four, so amounts line up.
const price2 = n => "€" + (n / 1e6).toLocaleString("en", { minimumFractionDigits: Math.round(n / 100) % 100 ? 4 : 2, maximumFractionDigits: 4 });
const hourly = price => price ? `${price2(price)} per hour` : "No price set";
const billingRules = () => `${cap(billedBy())}. The price is fixed when the job is deployed, and the machine is released when the job ends.`;
const entryName = e => !e.booking_id ? kinds[e.kind] : e.kind === "charge" ? e.amount > 0 ? "Booking refund" : "Booking payment" : e.kind === "earning" ? "Booking earning" : kinds[e.kind];
const kinds = { credit: "Credit", charge: "Job charge", earning: "Earning", fee: "ComputeMesh fee" };

async function drawBilling() {
  const b = await (await api("/v1/billing?page=" + at.bills)).json(), p = me.pricing;
  $("bSub").textContent = me.admin ? "Platform fees, and what each company paid and earned." : me.consumer && me.provider ? "What your company spent and earned." : me.provider ? "What your company earned." : "Your credit, and what each job cost.";
  $("bKpis").replaceChildren(
    kpi(me.admin ? "Platform fees" : "Balance", euro(b.balance), me.admin ? "Earned by the platform" : me.consumer ? "The operator adds credit" : "Earnings so far"),
    ...(me.consumer ? [kpi(me.admin ? "Paid by consumers this month" : "Spent this month", euro(b.month_spent), `${euro(b.spent)} in total`)] : []),
    ...(me.consumer && !me.admin ? [kpi("Held", euro(b.reserved), bookings.some(b => b.side === "consumer" && bookingOn(b)) ? "For running jobs and the next booking payment" : "For jobs that have not ended")] : []),
    ...(me.provider ? [kpi(me.admin ? "Earned by providers" : "Earned", euro(b.earned), me.admin ? "In total" : "From partners' jobs, in total")] : []));
  $("bRules").replaceChildren(...[
    `${cap(billedBy())}.`,
    "The price is fixed when the job is deployed.",
    "Jobs on your own machines are free, and so are runs that fail because of the machine.",
    "A booking is paid each week in advance, also for days without a job. Its jobs cost nothing more.",
    "A job whose own program fails is charged for the time it used.",
    ...(me.provider ? [`Providers set an hourly price and receive ${100 - p.fee_percent}% of it.`] : [])].map(t => el("li", t)));
  const costs = (b.month_by_job ?? []).slice(0, 5);
  $("lowForm").hidden = me.admin || !me.consumer || !canManage();
  if (!$("lowForm").dataset.edited) $("lowForm").elements.amount.value = b.low_credit ? (b.low_credit / 1e6).toFixed(2) : "";
  $("costCard").hidden = !costs.length;
  $("bCosts").replaceChildren(...costs.map(c => {
    const li = el("li"), name = el("a", c.booking_id ? "Booking #" + c.booking_id : c.name || "Job #" + c.job_id), bar = el("i");
    name.href = c.booking_id ? "#/market/bookings" : "#/jobs/" + c.job_id;
    bar.style.width = Math.max(2, 100 * c.amount / costs[0].amount) + "%";
    li.append(name, el("span", euro(c.amount)), bar);
    return li;
  }));
  $("accountsCard").hidden = $("rulesForm").hidden = !me.admin;
  if (!$("rulesForm").dataset.edited) for (const k of ["fee_percent", "unit", "least"]) $("rulesForm").elements[k].value = p[k];
  accountList = b.accounts ?? [];
  if (me.admin) drawAccounts();
  $("bWho").hidden = !me.admin;
  pager($("billPager"), "bills", b.total_entries, 25, () => run(drawBilling));
  rows($("bEntries"), b.entries ?? [], e => {
    const what = el("td"), about = el("span", e.job_id ? "Job #" + e.job_id : e.booking_id ? "Booking #" + e.booking_id : "", "sub");
    if (e.job_name && e.kind === "charge") {
      const link = el("a", e.job_name);
      link.href = "#/jobs/" + e.job_id;
      about.prepend(link, " · ");
    }
    what.append(el("strong", entryName(e)), about);
    return [el("td", when(e.created_at)), what, ...(me.admin ? [el("td", org(e.account))] : []),
      el("td", (e.amount > 0 ? "+" : "") + money(e.amount), "right num" + (e.amount > 0 ? " plus" : ""))];
  }, blank("No transactions yet", "Credit, job charges and earnings appear here."));
}

$("rulesForm").oninput = () => { $("rulesForm").dataset.edited = "1"; $("rulesSaved").textContent = ""; };
$("rulesForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target, chosen = Object.fromEntries(["fee_percent", "unit", "least"].map(k => [k, +f.elements[k].value])), was = me.pricing;
  me.pricing = chosen; // so the question shows the new rules in the app's own words
  const points = [`${cap(billedBy())}.`, `The platform keeps ${chosen.fee_percent}% of each charge, and providers receive ${100 - chosen.fee_percent}%.`,
    "This holds for new jobs and bookings. Those agreed before keep their rules.", "Every company gets a notification."];
  me.pricing = was;
  if (!await ask({ title: "Change the billing rules?", points, ok: "Change rules" })) return;
  try {
    await api("/v1/billing/rules", { method: "POST", body: JSON.stringify(chosen) });
    me.pricing = chosen;
    delete f.dataset.edited;
    await drawBilling();
    $("rulesSaved").textContent = "Saved.";
  } catch (err) { $("rulesSaved").textContent = err.message; }
};

$("lowForm").oninput = () => { $("lowForm").dataset.edited = "1"; $("lowSaved").textContent = ""; };
$("lowForm").onsubmit = async e => {
  e.preventDefault();
  try {
    await api("/v1/billing/warning", { method: "POST", body: JSON.stringify({ amount: Math.round(+e.target.elements.amount.value * 1e6) }) });
    delete e.target.dataset.edited;
    $("lowSaved").textContent = "Saved.";
  } catch (err) { $("lowSaved").textContent = err.message; }
};

let accountList = [];
function drawAccounts() {
  const shown = accountList.filter(a => matches("accountSearch", a.name, org(a.name)));
  rows($("bAccounts"), paged("accountPager", "accounts", shown, 10, drawAccounts), a => [identityCell(org(a.name), a.name), el("td", euro(a.balance), "right num"),
    cell(button("Add credit", () => addCredit(a)), "right")], accountList.length ? "No company matches." : "No companies yet.");
}
$("accountSearch").oninput = () => { at.accounts = 1; drawAccounts(); };

function addCredit(account) {
  const form = $("creditForm"), field = form.elements.euros;
  const draw = () => {
    const euros = Number(field.value) || 0;
    $("creditOk").textContent = euros < 0 ? "Remove credit" : "Add credit";
    $("creditOk").className = euros < 0 ? "danger-fill" : "";
    $("creditOk").disabled = !euros;
    $("creditAfter").textContent = euros ? `New balance: ${money(account.balance + Math.round(euros * 1e6))}` : "";
  };
  form.reset();
  $("creditSub").textContent = `${org(account.name)} · balance ${money(account.balance)}`;
  $("creditError").textContent = "";
  field.oninput = draw;
  $("creditChips").onclick = e => {
    if (!e.target.dataset.eur) return;
    field.value = e.target.dataset.eur;
    draw();
  };
  form.onsubmit = async e => {
    e.preventDefault();
    const euros = Number(field.value);
    if (!euros) return;
    $("creditOk").disabled = true; // a second click must not add it twice
    try {
      await api("/v1/billing/credit", { method: "POST", body: JSON.stringify({ account: account.id, amount: Math.round(euros * 1e6) }) });
    } catch (err) {
      $("creditError").textContent = err.message;
      $("creditOk").disabled = false;
      return;
    }
    $("creditDialog").close();
    run(drawBilling);
  };
  draw();
  $("creditDialog").showModal();
  field.focus();
}
$("creditCancel").onclick = () => $("creditDialog").close();

// ---- routing and refresh ----
// ---- companies and people ----
let shownPage = "";
const canTeam = () => me.directory && (me.admin ? !!teamCompany() : me.company && me.company_admin);
const canAdmin = () => me.directory && me.admin;
// The operator reaches one company's people at #/team/name.
const teamCompany = () => location.hash.startsWith("#/team/") ? decodeURIComponent(location.hash.slice(7)) : "";
const teamURL = (id, action) => "/v1/team" + (id ? "/" + encodeURIComponent(id) : "") + (action ? "/" + action : "") + (me.admin ? "?company=" + encodeURIComponent(teamCompany()) : "");
// A one-time password, shown once with a button to copy it.
function showSecret(box, made) {
  if (made.invited) {
    const done = el("button", "Done", "ghost");
    done.type = "button";
    done.onclick = () => { box.hidden = true; box.replaceChildren(); };
    const row = el("div", "", "toolbar-actions");
    row.append(done);
    box.replaceChildren(el("strong", `Invitation sent to ${made.email}`),
      el("p", "The email has a link to set their password. It works once, for 3 days. Ask them to check spam.", "muted"), row);
    box.hidden = false;
    return;
  }
  const copy = el("button", "Copy password", "ghost");
  copy.type = "button";
  copy.onclick = () => run(async () => { await navigator.clipboard.writeText(made.password); copy.textContent = "Copied"; });
  const close = el("button", "Done", "ghost");
  close.type = "button";
  close.onclick = () => { box.hidden = true; box.replaceChildren(); };
  const actions = el("div", "", "toolbar-actions");
  actions.append(copy, close);
  box.replaceChildren(el("strong", `${made.email} can now sign in`),
    el("p", "Send this password privately. It is shown only once, and they choose their own when they first sign in.", "muted"),
    el("code", made.password), actions);
  box.hidden = false;
}

const chip = (text, tone = "") => el("span", text, "chip " + tone);
const badges = list => { const box = el("div", "", "chips"); box.append(...list); return cell(box); };
// A name with its initials, and a line under it.
function identityCell(name, under, company) {
  const box = el("div", "", "who"), words = el("div", "");
  words.append(el("strong", name), el("small", under));
  box.append(company ? avatar(company) : el("span", initialsOf(name), "avatar"), words);
  return cell(box);
}
const matches = (input, ...values) => values.join(" ").toLowerCase().includes($(input).value.trim().toLowerCase());

let teamList = [], companyList = [];

const RIGHTS = ["consumer", "provider", "admin"];
let member; // the person whose access is open

async function saveMember(m, patch) {
  await api(teamURL(m.id), { method: "POST", body: JSON.stringify({ ...m, ...patch }) });
  await drawTeam();
}

function editPerson(m) {
  member = m;
  const f = $("editPersonForm").elements;
  for (const r of RIGHTS) f[r].checked = m[r];
  $("editPersonTitle").textContent = `Access of ${m.first_name} ${m.last_name}`;
  $("editPersonWho").textContent = m.email + (m.email === me.email ? " (you)" : "");
  $("editPersonError").textContent = "";
  $("editPersonNote").hidden = true;
  $("editPerson").showModal();
}
$("editPersonForm").onchange = e => {
  const f = e.currentTarget.elements;
  $("editPersonNote").hidden = !RIGHTS.some(r => member[r] && !f[r].checked);
};
$("editPersonForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    await saveMember(member, Object.fromEntries(RIGHTS.map(r => [r, f[r].checked])));
    $("editPerson").close();
  } catch (err) { $("editPersonError").textContent = err.message; }
};
$("removePerson").onclick = () => run(async () => {
  const m = member;
  $("editPerson").close();
  if (await ask({ title: `Remove ${m.first_name} ${m.last_name}?`, text: "They are signed out at once and their access keys are revoked. You can let them back in later.", ok: "Remove", danger: true })) await saveMember(m, { enabled: false });
});

function drawMembers() {
  const access = m => [m.admin && chip("Company admin", "blue"), m.consumer && chip("Runs jobs"), m.provider && chip("Shares hardware")].filter(Boolean);
  const resend = m => button("Resend invitation", async () => showSecret($("secretNote"), await (await api(teamURL(m.id, "invite"), { method: "POST" })).json()));
  const shown = teamList.filter(m => matches("memberSearch", m.first_name, m.last_name, m.email));
  rows($("members"), shown, m => [identityCell(`${m.first_name} ${m.last_name}${m.email === me.email ? " (you)" : ""}`, m.email),
    badges(access(m).length ? access(m) : [chip("No access", "amber")]), badges([!m.enabled ? chip("Removed", "red") : m.pending ? chip("Invited", "amber") : chip("Active", "green")]),
    actions(...m.enabled ? [...m.pending ? [resend(m)] : [], button("Edit access", () => editPerson(m))]
      : [button("Let back in", () => saveMember(m, { enabled: true }))])], teamList.length ? "Nobody matches your search." : "No people yet.");
}

async function drawTeam() {
  const operator = me.admin;
  $("teamTitle").textContent = operator ? org(teamCompany()) : "Team";
  $("teamSub").textContent = `People who can sign in for ${operator ? "this" : "your"} company, and what they may do.`;
  $("openInvite").textContent = $("personTitle").textContent = operator ? "Invite person" : "Invite colleague";
  $("teamBack").hidden = !operator;
  $("teamBack").lastElementChild.textContent = org(teamCompany());
  teamList = await (await api(teamURL())).json();
  const active = teamList.filter(m => m.enabled);
  $("teamKpis").replaceChildren(
    kpi("People", String(active.length), `${plural(active.filter(m => m.admin).length, "admin")}${teamList.length > active.length ? ` · ${teamList.length - active.length} removed` : ""}`),
    kpi("Can run jobs", String(active.filter(m => m.consumer).length), `${active.filter(m => m.provider).length} can share hardware`),
    kpi("Invitations open", String(active.filter(m => m.pending).length), "Invited, not signed in yet"));
  drawMembers();
}

$("memberSearch").oninput = drawMembers;
$("openInvite").onclick = () => { $("memberForm").reset(); $("memberError").textContent = ""; $("invitePerson").showModal(); };
$("memberForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  $("memberError").textContent = "";
  try {
    const made = await (await api(teamURL(), { method: "POST", body: JSON.stringify({ first_name: f.first_name.value, last_name: f.last_name.value, email: f.email.value, consumer: f.consumer.checked, provider: f.provider.checked, admin: f.admin.checked }) })).json();
    $("invitePerson").close();
    showSecret($("secretNote"), made);
    await drawTeam();
  } catch (err) { $("memberError").textContent = err.message; }
};

let companyTab = "all";
function drawAdminCompanies(suspend) {
  const off = companyList.filter(c => c.suspended).length;
  tabs($("companyTabs"), [["all", `All ${companyList.length}`], ["active", `Active ${companyList.length - off}`], ["suspended", `Suspended ${off}`]], companyTab,
    t => { companyTab = t; drawAdminCompanies(suspend); });
  const shown = companyList.filter(c => matches("companySearch", c.name, org(c.name)) && (companyTab === "all" || c.suspended === (companyTab === "suspended")));
  const people = c => { location.hash = "#/team/" + encodeURIComponent(c.name); };
  rows($("companies"), shown, c => {
    const who = identityCell(org(c.name), c.name), name = who.querySelector("strong"), link = el("a", org(c.name));
    link.href = "#/team/" + encodeURIComponent(c.name);
    name.replaceChildren(link);
    return [who, badges([chip(c.suspended ? "Suspended" : "Active", c.suspended ? "red" : "green")]),
      el("td", c.machines.toLocaleString(), "right num"), el("td", c.jobs.toLocaleString(), "right num"),
      dots(org(c.name), () => [["Manage people", () => people(c)], ...(market.profiles ?? []).filter(p => p.name === c.name).map(p => ["Edit profile…", () => editProfile(p)]),
        c.suspended ? ["Reactivate company", () => suspend(c, false)] : ["Suspend company", () => suspend(c, true), { danger: true }]])];
  }, companyList.length ? "No company matches." : "No companies yet. Add the first one with the button above.");
}

async function drawAdmin() {
  const [asked, companies] = await Promise.all(["/v1/admin/signups", "/v1/admin/companies"].map(async p => (await api(p)).json()));
  companyList = companies;
  const decide = (s, approve) => run(async () => {
    if (!approve && !await ask({ title: `Reject ${org(s.company)}?`, text: `${s.email} is told by email that the registration was not approved.`, ok: "Reject", danger: true })) return;
    const made = await (await api("/v1/admin/signups/" + s.id, { method: "POST", body: JSON.stringify({ approve }) })).json();
    if (approve) showSecret($("adminNote"), made);
    await drawAdmin();
  });
  const suspend = (c, on) => run(async () => {
    if (on && !await ask({ title: `Suspend ${org(c.name)}?`, text: "Its people and access keys are refused, unfinished jobs are cancelled and its machines take no work. Nothing is deleted.", ok: "Suspend", danger: true })) return;
    await api("/v1/admin/companies/" + encodeURIComponent(c.name), { method: "POST", body: JSON.stringify({ suspended: on }) });
    await drawAdmin();
  });
  const waiting = asked ?? [], off = companies.filter(c => c.suspended).length;
  $("signupCount").textContent = waiting.length;
  $("signupCount").hidden = $("signupTable").hidden = !waiting.length;
  $("signupNone").hidden = !!waiting.length;
  $("adminKpis").replaceChildren(
    kpi("Waiting for approval", String(waiting.length), waiting.length ? "Check each email before approving" : "Nothing to review"),
    kpi("Companies", String(companies.length), `${companies.length - off} active · ${off} suspended`),
    kpi("Machines", String(sum(companies, "machines")), "Connected by companies"),
    kpi("Jobs", String(sum(companies, "jobs")), "Run by companies, all time"));
  rows($("signups"), waiting, s => [identityCell(org(s.company), s.company + (s.invited_by ? ` · invited by ${org(s.invited_by)}` : "")), identityCell(`${s.first_name} ${s.last_name}`, s.email),
    badges([s.consumer && chip("Run jobs"), s.provider && chip("Share hardware")].filter(Boolean)), el("td", when(s.created_at), "muted"),
    (() => {
      const both = el("div", "", "row-actions");
      both.append(button("Reject", () => decide(s, false), "ghost danger"), button("Approve", () => decide(s, true), ""));
      return cell(both, "right");
    })()], "No requests waiting.");
  $("companySearch").oninput = () => drawAdminCompanies(suspend);
  await drawIncidents();
  drawAdminCompanies(suspend);
}

// ---- problems shown on the public status page ----
async function drawIncidents() {
  const list = (await (await api("/v1/status")).json()).incidents ?? [];
  const save = (i, more) => run(async () => { await api("/v1/admin/incidents", { method: "POST", body: JSON.stringify({ id: i.id, title: i.title, text: i.text, resolved: !!i.resolved_at, ...more }) }); await drawIncidents(); });
  rows($("incidents"), list, i => {
    const what = el("td", i.title, "name");
    what.append(el("span", i.text, "sub wide"));
    return [what, badges([chip(i.resolved_at ? "Solved" : "Open", i.resolved_at ? "green" : "amber")]), el("td", when(i.started_at), "muted"),
      actions(button("Edit", () => { const f = $("incidentForm").elements; f.id.value = i.id; f.title.value = i.title; f.text.value = i.text; f.solved.checked = !!i.resolved_at; f.title.focus(); }),
        i.resolved_at ? button("Delete", () => run(async () => { if (await ask({ title: "Delete this entry?", text: "It disappears from the public status page.", ok: "Delete", danger: true })) { await api("/v1/admin/incidents/" + i.id, { method: "DELETE" }); await drawIncidents(); } }), "ghost danger") : button("Mark as solved", () => save(i, { resolved: true }), ""))];
  }, "No problems in the last 90 days.");
}
$("incidentForm").onreset = () => { $("incidentForm").elements.id.value = ""; $("incidentError").textContent = ""; };
$("incidentForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    await api("/v1/admin/incidents", { method: "POST", body: JSON.stringify({ id: +f.id.value || 0, title: f.title.value, text: f.text.value, resolved: f.solved.checked }) });
    e.target.reset();
    await drawIncidents();
  } catch (err) { $("incidentError").textContent = err.message; }
};

$("openAddCompany").onclick = () => { $("addCompanyForm").reset(); $("addCompanyMessage").textContent = $("companyPreview").textContent = ""; $("addCompany").showModal(); };
const slugOf = name => name.trim().toLowerCase().replace(/\s+/g, "-");
$("addCompanyForm").elements.company.oninput = e => { $("companyPreview").textContent = e.target.value.trim() ? `Shown as ${org(slugOf(e.target.value))}` : ""; };
$("addCompanyForm").onsubmit = async e => {
  e.preventDefault();
  const form = e.target, f = form.elements;
  const body = { company: slugOf(f.company.value), first_name: f.first_name.value, last_name: f.last_name.value, email: f.email.value, consumer: f.consumer.checked, provider: f.provider.checked };
  try {
    const made = await (await api("/v1/admin/companies", { method: "POST", body: JSON.stringify(body) })).json();
    $("addCompany").close();
    showSecret($("adminNote"), made);
    $("adminNote").scrollIntoView({ block: "nearest" });
    await drawAdmin();
  } catch (err) { $("addCompanyMessage").textContent = err.message; }
};

// The registration form, also for a company that a provider invited: then the link's
// secret is sent along, and the email address is the invited one.
let joinToken = "";
function openSignup(invited) {
  const f = $("signupForm").elements;
  $("signupForm").reset();
  $("signupForm").classList.remove("done");
  $("signupMessage").textContent = "";
  $("signupTitle").textContent = invited ? `${invited.from} invites your company` : "Register your company";
  $("signupText").textContent = invited ? `They want to share their machines with you. Register your company here. The operator approves it and then you can sign in. ${invited.from} is told your company's name. Already on ComputeMesh? Then do not register again: sign in, and give ${invited.from} your short name.`
    : "We review each request. You then get a password to sign in with.";
  f.email.readOnly = !!invited;
  $("joinDecline").hidden = !invited;
  $("signupSend").hidden = false;
  if (invited) for (const name of ["company", "first_name", "last_name", "email"]) f[name].value = invited[name];
  $("signup").showModal();
}
const joinDone = text => { $("signupForm").classList.add("done"); $("signupMessage").textContent = text[0].toUpperCase() + text.slice(1); $("signupSend").hidden = $("joinDecline").hidden = true; };
async function openInvitation() {
  const [, page, token] = location.hash.split("/");
  if (page !== "join" || !token || $("signup").open) return;
  joinToken = token;
  const res = await fetch("/v1/invitation", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ token }) });
  const got = res.ok ? await res.json() : null;
  openSignup(got ?? { from: "A company", company: "", first_name: "", last_name: "", email: "" });
  if (!got) {
    $("signupTitle").textContent = "This invitation does not work";
    $("signupText").textContent = "";
    joinDone(await res.text());
  } else if (got.registered) joinDone("Your company is registered. We contact you when it is approved.");
}
addEventListener("hashchange", () => openInvitation().catch(report));
$("signup").onclose = () => { if (joinToken) { joinToken = ""; location.hash = ""; } };
$("joinDecline").onclick = async () => {
  const res = await fetch("/v1/invitation", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ token: joinToken, decline: true }) });
  joinDone(res.ok ? "You declined. Your name and address are deleted, and the company is told." : await res.text());
};
$("register").onclick = () => openSignup();
$("signupForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  const body = { company: slugOf(f.company.value), first_name: f.first_name.value, last_name: f.last_name.value, email: f.email.value, consumer: f.consumer.checked, provider: f.provider.checked, website: f.website.value, invitation: joinToken };
  const res = await fetch("/v1/signup", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!res.ok) $("signupMessage").textContent = await res.text();
  else if (joinToken) joinDone("Thank you. We contact you when your company is approved.");
  else { e.target.reset(); $("signupMessage").textContent = "Thank you. We will contact you when your company is approved."; }
};

function route() {
  const [, page = "overview", id] = location.hash.split("/");
  if (page === "jobs" && +id && me.consumer) return { page: "job", id: +id };
  const allowed = ["overview", "notifications", me.consumer && "jobs", me.consumer && !me.key_role && "ssh", me.provider && "hardware", me.pricing && "billing", canTeam() && "team", canAdmin() && "admin", (me.company || me.admin) && "market", me.company && !me.admin && "partners", canCI() && "ci", (me.consumer || me.provider) && "ai", me.consumer && "storage", "settings"];
  return { page: allowed.includes(page) ? page : "overview" };
}

function draw() {
  if (!key) return;
  if (location.hash === "#/market/partners") return location.replace("#/partners"); // its address in old emails
  const { page, id } = route();
  for (const p of ["overview", "notifications", "jobs", "job", "hardware", "billing", "market", "partners", "ci", "ai", "team", "admin", "storage", "ssh", "settings"]) $("page-" + p).hidden = p !== page;
  document.querySelectorAll("nav a").forEach(a =>
    a.ariaCurrent = a.dataset.page === (page === "job" ? "jobs" : page === "team" && me.admin ? "admin" : page) ? "page" : "false");
  if (page === "overview") drawOverview();
  if (page === "jobs") drawJobs();
  if (page === "hardware") drawHardware();
  if (page === "billing") run(drawBilling);
  if (page === "market") drawMarket();
  if (page === "partners") drawPartners();
  if (page === "market" && shownPage !== location.hash && me.consumer) run(async () => {
    if (me.company) watches = await (await api("/v1/watches")).json() ?? [];
    await loadTrials();
    drawMarket();
  });
  if (page === "ci") run(drawCI);
  if (page === "ai") run(drawKeys);
  if (page === "settings") drawSettings();
  else settingsShown = false;
  if (page !== "team") $("secretNote").hidden = true;
  if (page !== "admin") $("adminNote").hidden = true;
  // Loaded on arrival, not on every refresh, so nothing typed is lost.
  if (page === "team" && shownPage !== location.hash) run(drawTeam);
  if (page === "partners" && shownPage !== location.hash) run(loadInvites);
  if (page === "admin" && shownPage !== location.hash) run(drawAdmin);
  if (page === "storage" && shownPage !== location.hash) run(loadStorage);
  if (page === "ssh" && shownPage !== location.hash) run(loadSSHKeys);
  shownPage = location.hash;
  if (page === "job") run(() => drawJob(id));
}
addEventListener("hashchange", () => {
  closeMenu(); $("banner").textContent = ""; $("pNote").hidden = true; draw();
  if (me.consumer && route().page === "jobs") run(loadJobs);
  if (me.consumer && lookedAt() && lookedAt() !== offersOf) run(refresh);
});

// The marketplace changes seldom: unless it is on the screen, the regular
// refresh loads it every 15 seconds.
let marketAt = 0;
async function refresh(regular = false) {
  if (!key) return;
  const looked = lookedAt();
  me = await (await api("/v1/me")).json();
  const [newest, list, shared] = await Promise.all([me.consumer ? "/v1/jobs" : null, "/v1/nodes", me.consumer ? "/v1/capacity" + (looked ? "?company=" + looked : "") : null]
    .map(async p => {
      if (!p) return [];
      const r = await api(p);
      if (p === "/v1/jobs") jobCounts = JSON.parse(r.headers.get("X-Counts") || "{}");
      return r.json();
    }));
  nodes = (list ?? []).map(onePrice);
  if ((me.company || me.admin) && !(regular && Date.now() - marketAt < 15000 && !["market", "partners"].includes(route().page))) {
    marketAt = Date.now();
    market = await (await api("/v1/market")).json();
    chosenNames.clear();
    for (const [name, p] of [[me.account, market.profile], ...(market.companies ?? []).map(c => [c.name, c.profile]), ...(market.incoming ?? []).map(c => [c.company, c.profile]), ...(market.profiles ?? []).map(c => [c.name, c.profile])])
      if (p?.name) chosenNames.set(name, p.name);
  }
  if (me.pricing) bill = await (await api("/v1/billing")).json();
  watches = me.consumer && me.company && route().page === "market" ? await (await api("/v1/watches")).json() ?? [] : watches;
  if (route().page === "market") await loadTrials();
  bookings = me.pricing && me.company ? await (await api("/v1/bookings")).json() ?? [] : [];
  if ($("hardware").open) watchConnect();
  if ($("share").open) drawShare();
  allJobs = newest ?? [];
  if (me.consumer && route().page === "jobs") await loadJobs();
  offers = (shared ?? []).map(onePrice);
  offersOf = looked;
  if ($("booking").open) drawDeal();
  inbox = await (await api("/v1/notices")).json();
  drawNotices();
  drawEndings();
  $("app").hidden = false;
  $("login").hidden = true;
  $("who").textContent = displayName();
  $("whoSub").textContent = [me.company && org(me.account), roleName()].filter(Boolean).join("\n");
  $("initials").textContent = initials();
  // Show each person only what their role allows. The API enforces the same.
  document.querySelector('nav a[data-page="jobs"]').hidden = !me.consumer;
  document.querySelector('nav a[data-page="storage"]').hidden = !me.consumer;
  document.querySelector('nav a[data-page="ssh"]').hidden = !me.consumer || !!me.key_role;
  document.querySelector('nav a[data-page="hardware"]').hidden = !me.provider;
  document.querySelectorAll("[data-deploy]").forEach(b => b.hidden = !me.consumer);
  $("recentCard").hidden = !me.consumer;
  document.querySelectorAll(".consumer").forEach(e => e.hidden = !me.consumer);
  document.querySelectorAll(".provider").forEach(e => e.hidden = !me.provider);
  $("invite").hidden = !me.admin;
  document.querySelector('nav a[data-page="ci"]').hidden = !canCI();
  document.querySelector('nav a[data-page="ai"]').hidden = !(me.consumer || me.provider);
  document.querySelector('nav a[data-page="market"]').hidden = !(me.company || me.admin);
  document.querySelector('nav a[data-page="partners"]').hidden = !me.company || me.admin;
  $("publicBox").hidden = !me.community;
  $("networkBox").hidden = !canManage();
  document.querySelector('nav a[data-page="billing"]').hidden = !me.pricing;
  // The operator reaches a company's team from Administration.
  document.querySelector('nav a[data-page="team"]').hidden = !(canTeam() && !me.admin);
  document.querySelector('nav a[data-page="admin"]').hidden = !canAdmin();
  $("nJobs").textContent = total(jobCounts);
  // What waits for this person's answer, counted like unread messages, on the
  // page where it is answered.
  const badgeOn = (id, n, what) => {
    $(id).textContent = n > 99 ? "99+" : n;
    $(id).hidden = !n;
    $(id).title = plural(n, what) + " waiting for your answer";
    return n;
  };
  const waiting = badgeOn("nRequests", me.company_admin ? (market.incoming ?? []).filter(r => !r.accepted).length + invitations().length : 0, "partnership request")
    + badgeOn("nPartners", toAnswer() + !!(me.company_admin && market.profile_new?.operator), "offer or profile change")
    + badgeOn("nReviews", me.admin ? (market.reviews ?? []).filter(r => !r.approved).length + (market.profiles ?? []).filter(c => c.change && !c.change.operator).length + (market.logos ?? []).length + (market.certificates ?? []).length : 0, "profile, logo or certificate");
  // Requests of ours that were accepted since this browser last showed them.
  const partners = (market.companies ?? []).filter(c => c.status === "partner").map(c => c.name);
  const seenKey = "partners:" + me.account, stored = JSON.parse(localStorage.getItem(seenKey) || "null");
  const looking = route().page === "partners" || route().page === "market";
  if (!stored || looking) localStorage.setItem(seenKey, JSON.stringify(partners));
  const news = stored && !looking ? partners.filter(p => !stored.includes(p)) : [];
  badgeOn("nNews", news.length, "");
  $("nNews").title = news.map(org).join(", ") + " accepted your request";
  const unseen = waiting + news.length + (inbox.notices ?? []).filter(n => !n.read).length;
  document.title = (unseen ? `(${unseen}) ` : "") + "ComputeMesh";
  $("nNodes").textContent = nodes.length;
  // An open menu keeps its place; redraw on the next tick.
  if ($("menu").hidden) draw();
}

$("keyForm").onsubmit = e => {
  e.preventDefault();
  key = $("key").value.trim();
  sessionStorage.setItem("key", key);
  $("key").value = "";
  refresh().catch(err => $("loginError").textContent = err.message);
};
let typing;
$("search").oninput = () => { clearTimeout(typing); typing = setTimeout(() => { at.jobs = 1; reloadJobs(); }, 250); };
const signInButtons = document.querySelectorAll(".signin");
signInButtons.forEach(b => b.onclick = () => signIn().catch(e => $("loginError").textContent = e.message));
function leave() {
  const s = session();
  if (s) $("app").hidden = true; // the sign-in service reloads the page
  signOut();
  // End the Keycloak session too, or the next click signs straight back in.
  if (s) location.assign(oidc("logout") + "?" + new URLSearchParams({ id_token_hint: s.id, post_logout_redirect_uri: appURL() }));
}
$("signout").onclick = leave;
$("password").onclick = () => run(() => signIn({ kc_action: "UPDATE_PASSWORD" }));
$("profile").onclick = () => openMenu($("profile"), [
  ["Settings", () => { location.hash = "#/settings"; }],
  ...(session() ? [["Change password", () => signIn({ kc_action: "UPDATE_PASSWORD" })]] : []),
  null,
  ["Sign out", leave],
]);
$("ovAdd").onclick = () => $("addNode").click();
document.querySelectorAll("[data-deploy]").forEach(b => b.onclick = () => run(() => openDeploy()));
document.querySelectorAll("[data-close]").forEach(b => b.onclick = () => b.closest("dialog").close());

let types = [];
const hasBucket = () => !$("bucketBox").hidden;
// Fills the form for a GPU template, and empties it again for a plain container.
let filled = false;
function fillRecipe() {
  const f = $("submitForm").elements, r = RECIPES[f.type.value];
  if (!r && !filled) return;
  filled = !!r;
  f.image.value = r?.image ?? "";
  f.command.value = r?.command ?? "echo hello | tee /out/result";
  f.env.value = (r?.env ?? []).join("\n");
  [f.cpu.value, f.mem.value, f.disk.value, f.timeout.value] = r?.size ?? [1, 512, 1024, 3600];
  f.gpu.value = r ? 1 : 0;
  pick("size", r ? "" : "1,512");
}
function pickType() {
  const f = $("submitForm").elements;
  const t = types.find(t => t.id === f.type.value);
  const recipe = RECIPES[f.type.value];
  $("custom").hidden = !!t || !f.goal.value;
  $("recipeBox").hidden = !recipe;
  if (recipe) $("recipeHelp").replaceChildren(...[...recipe.help, "The first run on a machine downloads the image, which counts towards the time limit.", ...recipe.model && !hasBucket() ? ["This needs connected storage for the model. Connect it on the Storage page."] : []].map(t => el("li", t)));
  f.image.required = f.command.required = !t && !!f.goal.value;
  $("sqlBox").hidden = t?.id !== "sql";
  f.sql.required = t?.id === "sql";
  f.file.accept = t ? t.accept : "";
  $("fileLabel").textContent = cloneFrom ? `New input file (leave empty to reuse job #${cloneFrom}'s)` :
    recipe ? recipe.file : t?.port ? "A file to start with (optional)" : t ? "Input file" : "Input file (optional, read by the job as /in/input)";
}
let yamlMode = false;
function setYaml(on) {
  const f = $("submitForm").elements;
  yamlMode = on;
  $("yamlBox").hidden = !on;
  $("formBox").hidden = $("sizeBox").hidden = on;
  $("runStep").textContent = on ? "3" : "4";
  $("nameStep").textContent = on ? "4" : "5";
  $("asYaml").textContent = on ? "Back to form" : "Edit as YAML";
  setTimeout(checkFit);
  // Hidden fields must not block submission.
  if (on) {
    f.image.required = f.command.required = f.file.required = f.sql.required = false;
    $("fileLabel").textContent = cloneFrom ? `New input file (leave empty to reuse job #${cloneFrom}'s)` : "Input file (optional)";
  } else pickType();
}
const formValues = f => ({
  name: f.name.value.trim(), image: f.image.value.trim(), command: ["sh", "-c", f.command.value],
  env: f.env.value.split("\n").filter(l => l.includes("=")), timeout_s: +f.timeout.value,
  cpu: +f.cpu.value, mem_mb: +f.mem.value, disk_mb: +f.disk.value, gpus: +f.gpu.value });

function toYaml(j) {
  const q = JSON.stringify;
  const env = (j.env ?? []).map(l => `            - {name: ${q(l.slice(0, l.indexOf("=")))}, value: ${q(l.slice(l.indexOf("=") + 1))}}`);
  return `apiVersion: batch/v1
kind: Job
metadata:
  name: ${q(j.name || "my-job")}
spec:
  activeDeadlineSeconds: ${j.timeout_s}
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: main
          image: ${q(j.image)}
          command: ${q(j.command ?? [])}
${env.length ? "          env:\n" + env.join("\n") + "\n" : ""}          resources:
            limits:
              cpu: "${j.cpu}"
              memory: ${j.mem_mb}Mi
              ephemeral-storage: ${j.disk_mb}Mi
${j.gpus ? `              nvidia.com/gpu: "${j.gpus}"\n` : ""}`;
}

$("asYaml").onclick = () => {
  if (!yamlMode) $("submitForm").elements.yaml.value = toYaml(formValues($("submitForm").elements));
  setYaml(!yamlMode);
};

// What keeps a job off a partner's machine although it fits, as terms_breach on
// the server decides it. later: it starts by itself when that is over.
function hindrance(m, f) {
  if (m.maintenance && left(m.maintenance.to) > 0 && left(m.maintenance.from) <= 6e5) return { later: true, text: `This machine has maintenance until ${when(m.maintenance.to)}.` };
  if (m.mine || m.booking_id) return null;
  const taken = (m.booked ?? []).find(p => left(p.from) <= 0 && left(p.to) > 0);
  if (taken) return { later: true, text: `Another company has booked this machine until ${when(taken.to)}.` };
  const t = (market.companies ?? []).find(c => c.id === m.owner)?.agreement;
  if (!t || !m.partner) return null;
  const never = text => ({ later: false, text: `The provider's conditions do not allow this job: ${text}.` });
  if (t.vm_only && m.standard) return never("only machines with virtual machine isolation, and this one has none");
  if (t.countries?.length && !t.countries.includes(m.country)) return never(`only machines in ${t.countries.join(", ")}, and this one ${m.country ? "is in " + m.country : "states no country"}`);
  if (t.max_price && (m.full_price ?? m.price) > t.max_price) return never(`only machines priced up to ${hourly(t.max_price)}`);
  if (t.max_minutes && +f.timeout.value > t.max_minutes * 60) return { ...never(`a time limit of at most ${plural(t.max_minutes, "minute")}`), fix: [`Use ${plural(t.max_minutes, "minute")}`, () => { f.timeout.value = t.max_minutes * 60; }] };
  const now = new Date(), hour = now.getUTCHours(), from = t.from || 0, to = t.to || 0;
  if (t.days?.length && !t.days.includes(now.getUTCDay())) return { later: true, text: `The provider's conditions let jobs start only on ${dayNames(t.days)} (UTC).` };
  if (from !== to && !(from < to ? hour >= from && hour < to : hour >= from || hour < to)) return { later: true, text: `The provider's conditions let jobs start only from ${fullHour(from)} to ${fullHour(to)} UTC.` };
  return null;
}

// Speaks up before Deploy only when there is something to do or to wait for,
// and always with the next step.
function readiness(f) {
  if (!f.goal.value) return { tone: "todo", text: "First choose what you want to do." };
  const chosen = +f.node.value, networked = f.network.checked;
  const own = deployable().filter(takesForms).map(n => ({ ...n, ssh: offersSSH(n), web: offersWeb(n), mine: true, standard: !n.isolated && n.sandboxed, offline: !n.online || n.paused }));
  const spot = f.plan.value === "spot";
  let list = [...own, ...(networked ? [] : offers.filter(o => takesForms(o) && !o.ends_at && (o.partner || f.public.checked)))];
  if (chosen) list = list.filter(m => m.id === chosen);
  // A ready-made type may need more memory than the size chosen.
  const type = types.find(t => t.id === f.type.value), least = type?.mem_mb ?? 0, gpus = Math.max(+f.gpu.value, type?.gpus ?? 0);
  const mem = Math.max(+f.mem.value, least);
  const fits = m => m.cpu >= +f.cpu.value && m.mem_mb >= mem && m.disk_mb >= +f.disk.value && m.gpus >= gpus;
  const safe = m => m.mine || !m.standard || f.isolation.value === "standard";
  const there = m => inPlace(m, f.country.value);
  const market = ["Find a machine", () => { $("submit").close(); location.hash = "#/market"; }];
  if (!spot && list.length && list.every(m => m.spot_only && !m.mine)) return { tone: "todo", text: chosen ? "This machine takes Spot jobs only." : "The machines you can use take Spot jobs only.",
    fix: ["Use Spot", () => { pick("plan", "spot"); drawCardsAgain(); }] };
  list = list.filter(m => spot || m.mine || !m.spot_only);
  // A pod can only run where SSH is offered.
  if (f.sshkey.value.trim()) {
    const reachable = list.filter(m => m.ssh);
    if (list.length && !reachable.length) return { tone: "todo", text: chosen ? "This machine does not offer SSH." : "No machine you can use offers SSH.",
      fix: chosen ? ["Use any machine", () => pick("node", "0")] : null };
    list = reachable;
  }
  if (+f.webport.value) {
    const reachable = list.filter(m => m.web);
    if (list.length && !reachable.length) return { tone: "todo", text: chosen ? "This machine does not offer web apps." : "No machine you can use offers web apps.",
      fix: chosen ? ["Use any machine", () => pick("node", "0")] : null };
    list = reachable;
  }
  // Who may connect: some machines ask for it, and it needs an up-to-date agent.
  const podded = !!f.sshkey.value.trim() || +f.webport.value > 0, limited = !!addresses(f.allowips.value).length;
  if (podded && list.length) {
    const willing = list.filter(m => limited ? m.firewall : !m.require_allow);
    if (!willing.length) return limited ? { tone: "todo", text: "The agent on this machine is too old to limit who connects. It updates itself between jobs." }
      : { tone: "todo", text: "Say which addresses may connect: the machine's provider requires it.", fix: ["Only my address", useMyAddress] };
    list = willing;
  }
  if (!list.length && chosen && !networked) return { tone: "todo", text: "This machine is not available any more: it is offline, was taken back, or is no longer shared with you.",
    fix: ["Use any machine", () => { drawMachineCards(); pick("node", "0"); }] };
  if (!list.length) return { tone: "todo", text: networked ? "Network access needs a machine of your own." : "You have no machine to run this on yet.",
    fix: networked ? null : market };
  if (gpus && !list.some(m => m.gpus >= gpus)) return { tone: "todo", text: chosen ? "This needs a GPU, and this machine offers none." : "This needs a GPU, and no machine you can use offers one.",
    fix: chosen ? ["Use any machine", () => pick("node", "0")] : market };
  const sized = list.filter(fits);
  if (!sized.length) {
    // The biggest machine that could still run this task if the job asked for less.
    const best = list.filter(m => m.mem_mb >= Math.max(least, 16) && m.gpus >= gpus).sort((a, b) => b.mem_mb - a.mem_mb)[0];
    if (!best) return { tone: "todo", text: least > 0 ? `${type.name} needs ${amount(least)} of memory, more than your machines offer.` : "Your machines cannot run this.", fix: market };
    const cpu = Math.min(+f.cpu.value, best.cpu), mb = Math.min(+f.mem.value, best.mem_mb), disk = Math.min(+f.disk.value, best.disk_mb);
    return { tone: "todo", text: "This size is bigger than your machines.",
      fix: [`Use ${cpu} CPU, ${amount(Math.max(mb, least))}`, () => { pick("size", ""); f.cpu.value = cpu; f.mem.value = mb; f.disk.value = disk; }] };
  }
  const protectedEnough = sized.filter(safe);
  if (!protectedEnough.length) return { tone: "todo", text: "The machine for this uses Standard protection (a sandbox, not a virtual machine).",
    fix: ["Allow Standard", () => { f.isolation.value = "standard"; }] };
  const placed = protectedEnough.filter(there);
  if (!placed.length) return { tone: "todo", text: `No machine ${f.country.value === "EU" ? "in the EU" : "in " + countryName(f.country.value)} can run this.`, fix: ["Run anywhere", () => { f.country.value = ""; }] };
  const limit = +f.maxlat.value;
  const near = placed.filter(m => !limit || (msOf(m) > 0 && msOf(m) <= limit));
  if (!near.length) return { tone: "todo", text: `No machine is measured within ${limit} ms.`, fix: ["Allow any latency", () => { f.maxlat.value = "0"; }] };
  const stops = near.map(m => hindrance(m, f)), open = near.filter((m, i) => !stops[i]);
  if (!open.length) {
    const wait = stops.find(s => s.later), stop = wait ?? stops[0], any = chosen && ["Use any machine", () => pick("node", "0")];
    return wait ? { tone: "wait", text: `${near.length > 1 ? "No machine can start this now. For one of them: " : ""}${stop.text} The job waits until then.`, fix: any || null }
      : { tone: "todo", text: stop.text, fix: stop.fix ?? (any || market) };
  }
  const online = open.filter(m => !m.offline);
  if (!online.length) return { tone: "wait", text: "It will start when a machine comes online." };
  if (!online.some(m => !m.busy)) return { tone: "wait", text: "It will start when a machine is free." };
  return { tone: "", text: "" };
}
// Addresses as people type them: separated by commas, spaces or new lines.
const addresses = text => text.split(/[\s,;]+/).filter(Boolean);
const myAddress = async () => (await (await api("/v1/address")).json()).ip;
const addTo = (field, ip) => { if (!addresses(field.value).includes(ip)) field.value = [...addresses(field.value), ip].join(", "); };
async function useMyAddress() {
  try {
    addTo($("submitForm").elements.allowips, await myAddress());
    $("submitError").textContent = "";
    checkFit();
  } catch (e) { $("submitError").textContent = e.message; }
}
$("myAddress").onclick = useMyAddress;
function checkFit() {
  const f = $("submitForm").elements;
  $("networkNote").hidden = $("alwaysBox").hidden = !f.network.checked;
  if (!f.network.checked) f.always.checked = false;
  $("allowBox").hidden = !f.sshkey.value.trim() && !+f.webport.value;
  const noFile = fileSource(f);
  let r = yamlMode ? { tone: "", text: "" } : readiness(f);
  if (!yamlMode && noFile && r.tone !== "todo") r = { tone: "todo", text: "Choose the file from your storage, or give a link to it." };
  $("fit").textContent = r.text;
  $("fit").className = r.tone ? "status is-" + r.tone : "status";
  $("fitFix").hidden = !r.fix;
  if (r.fix) {
    $("fitFix").textContent = r.fix[0];
    $("fitFix").onclick = () => { r.fix[1](); checkFit(); };
  }
  // A job no machine could take would only sit there.
  $("deployButton").disabled = r.tone === "todo";
  $("maxPriceBox").hidden = !me.pricing;
  const booked = chosenBooking();
  $("bookedBox").hidden = !booked;
  $("giveWay").hidden = me.on_demand || !!booked;
  if (booked) $("bookedText").textContent = `You have booked this machine until ${when(booked.ends_at)}. This job costs nothing more.`;
  if (booked && teamOf(+f.node.value) > 1 && !f.team.checked) $("bookedText").textContent += ` ${teamOf(+f.node.value)} of your machines can work on one job together: choose it below.`;
  const group = booked?.group_id ? bookings.filter(b => b.group_id === booked.group_id && b.active).length : 0;
  $("bookedAny").hidden = group < 2 || !!f.volume.value.trim() || !!f.sshkey.value.trim() || !!+f.webport.value;
  const most = teamOf(+f.node.value);
  $("teamBox").hidden = most < 2 || yamlMode && !f.node.value || f.network.checked || !!f.folder.value || !!f.volume.value.trim() || !!+f.endpoint.value;
  if ($("teamBox").hidden) f.team.checked = false;
  $("teamMore").hidden = f.nodes.disabled = !f.team.checked; // a hidden field must not stop the form
  f.nodes.max = most;
  $("teamMost").textContent = `of ${most}`;
  if (f.team.checked) $("bookedAny").hidden = true;
  $("bookedAnyText").textContent = `Run on whichever of my ${group} booked machines is free`;
  markRows(f);
  summarise();
}
// Cards older than NVIDIA's Ampere, such as the T4, cannot train in bfloat16.
// GPU templates fill in the custom container form with the framework's own image.
// A job has no network and may write only to /out, so caches go to /out/work.
const work = ["HOME=/out/work", "TMPDIR=/out/work", "HF_HUB_OFFLINE=1"], unpackModel = 'mkdir -p "$HOME/model" && tar -xf "$MODEL" -C "$HOME/model"', tidy = '; code=$?; rm -rf "$HOME"; exit $code';
const RECIPES = {
  "gpu-pytorch": { title: "PyTorch script", text: "Your .py file, 1 GPU", image: "pytorch/pytorch@sha256:1262abc856a428933c0477b4be87079173a0b087b7691c47fcb396b7b5775c56",
    command: 'mkdir -p "$HOME" && python /in/input > /out/result' + tidy, env: work, size: [4, 8192, 10240, 3600], file: "Python script",
    help: ["Your file is a Python script. What it prints is the result.", "The image holds PyTorch 2.14 with CUDA 12.6 (4 GB to download, 12 GB on the disk)."] },
  "gpu-vllm": { title: "Prompts with vLLM", text: "Your model, many prompts", image: "vllm/vllm-openai@sha256:690e6f539ad5745f0637f6eb0aff180733778e80c3a15fbed66952b131456aa2",
    command: unpackModel + ' && vllm run-batch -i /in/input -o /out/result --model "$HOME/model" --served-model-name my-model' + tidy, env: [...work, "VLLM_NO_USAGE_STATS=1"], size: [4, 12000, 20480, 7200], file: "Prompts, one JSON per line", model: true,
    help: ["Input: one request per line, in the format of OpenAI's batch files, with \"model\": \"my-model\".", "Model file: pack your model's folder with tar -cf my-model.tar -C my-model . and put it in your connected storage.", "The image holds vLLM 0.36 (10 GB to download, 37 GB on the disk)."] },
  "gpu-finetune": { title: "Fine-tune a model", text: "Your model and examples (LoRA)", image: "huggingface/trl@sha256:723c275295b826a198c30adfd881fffa4bb5e263756e0d2b0fcefe23a5c2d7a6",
    command: unpackModel + ' && mkdir -p "$HOME/data" && cp /in/input "$HOME/data/train.jsonl" && { python -c "import sys, torch; sys.exit(torch.cuda.get_device_capability()[0] < 8)" && kind="--dtype auto" || kind="--dtype float16 --bf16 False --fp16 True"; } && trl sft --model_name_or_path "$HOME/model" --dataset_name "$HOME/data" $kind --use_peft --num_train_epochs 1 --per_device_train_batch_size 1 --save_strategy no --output_dir "$HOME/adapter" && tar -czf /out/result -C "$HOME/adapter" .' + tidy,
    env: [...work, "USE_HUB_KERNELS=NO"], size: [4, 12000, 20480, 14400], file: "Training examples, one JSON per line", model: true,
    help: ["Input: one example per line, such as {\"messages\": [{\"role\": \"user\", \"content\": \"…\"}, {\"role\": \"assistant\", \"content\": \"…\"}]}.", "Model file: pack your model's folder with tar -cf my-model.tar -C my-model . and put it in your connected storage.", "Result: a .tar.gz with the trained LoRA adapter. The image holds TRL 1.21 (8 GB to download, 26 GB on the disk)."] },
};
const TEMPLATES = { // id: [title, what you get]
  "pdf-text": ["Extract text from PDF", "PDF in, plain text out"],
  "ocr": ["Read text from image", "Scanned page or photo, English"],
  "classify": ["Classify text", "Sort lines into your own labels"],
  "embeddings": ["Create embeddings", "Vectors for search and RAG"],
  "search": ["Search by meaning", "Question on line 1, texts below"],
  "haystack": ["Prepare documents for Haystack", "Zip of PDF, Word or text in, passages with embeddings out"],
  "duplicates": ["Find similar lines", "Same meaning, different words"],
  "redact": ["Hide personal data", "Emails, phones, cards, IBANs"],
  "ocr-zip": ["Read many images", "Zip of scans in, zip of text out"],
  "pdf-pages": ["PDF to images", "One PNG per page, zipped"],
  "resize-zip": ["Resize images", "Zip in, smaller JPGs out"],
  "audio-mp3": ["Extract audio", "MP3 from video or audio"],
  "evaluate": ["Compare model outputs", "Score answers against expected"],
  "sql": ["Run SQL on files", "CSV, Parquet, JSON or a zip"],
  "csv-to-jsonl": ["Clean CSV data", "Deduplicated JSON Lines"],
  "video-720p": ["Convert video", "720p MP4"],
  "notebook": ["Notebook", "JupyterLab in your browser"],
  "python": ["Run Python script", ".py or .zip"],
  "gpu-speech-to-text": ["Speech to text", "Audio in, transcript out"],
  "gpu-generate": ["Answer prompts", "Qwen 2.5 (0.5B), a small open model"],
  "gpu-video-720p": ["Convert video on GPU", "720p MP4"],
};

// What people come for, and the tasks that do it. "" is a container of their own.
const GOALS = {
  ask: ["Ask a language model", "Answers to many prompts", ["gpu-generate", "gpu-vllm"]],
  speech: ["Turn speech into text", "Audio in, transcript out", ["gpu-speech-to-text"]],
  train: ["Train or fine-tune a model", "With your own examples or script", ["gpu-finetune", "gpu-pytorch"]],
  agent: ["Run an AI agent", "Always on, on your own machine", []],
  text: ["Search and sort text", "Embeddings, labels, duplicates", ["embeddings", "search", "classify", "duplicates", "evaluate"]],
  read: ["Read documents", "Text from PDFs and scans", ["pdf-text", "ocr", "ocr-zip", "pdf-pages", "haystack"]],
  media: ["Convert images, audio, video", "Resize, extract, compress", ["resize-zip", "audio-mp3", "video-720p", "gpu-video-720p"]],
  data: ["Work with data", "SQL, cleaning, hiding personal data", ["sql", "csv-to-jsonl", "redact"]],
  code: ["Run my own code", "Script, notebook or container", ["python", "notebook", ""]],
};

function pick(name, value) {
  for (const r of $("submitForm").querySelectorAll(`input[name=${name}]`)) r.checked = r.value === value;
}

function card(name, value, title, text, note = "") {
  const label = el("label", "", "choice"), input = document.createElement("input");
  input.type = "radio"; input.name = name; input.value = value;
  label.append(input, el("strong", title), el("span", text));
  if (note) label.append(el("em", note, "not"));
  return label;
}

// The tasks this server offers for a goal.
function tasksOf(goal) {
  // A web app is reached through the server, so it is off when data may not pass.
  const usable = types.filter(t => !(me.signal_only && t.port)).map(t => t.id);
  const other = goal === "code" ? usable.filter(id => !TEMPLATES[id]) : [];
  return [...(GOALS[goal]?.[2] ?? []).filter(id => !id || RECIPES[id] || usable.includes(id)), ...other];
}

function drawTemplates() {
  // An agent needs the network, which only an admin may allow.
  const goals = Object.keys(GOALS).filter(g => g === "agent" ? canManage() : tasksOf(g).length);
  $("goalCards").replaceChildren(...goals.map(g => card("goal", g, ...GOALS[g].slice(0, 2))));
  $("typeCards").replaceChildren(...goals.flatMap(g => tasksOf(g).map(id => {
    const t = types.find(t => t.id === id), r = RECIPES[id];
    const c = card("type", id, ...(r ? [r.title, r.text] : TEMPLATES[id] ?? (t ? [t.name, ""] : ["Custom container", "Your image and command"])), r || t?.gpus ? "Needs a GPU" : "");
    c.dataset.goal = g;
    return c;
  })));
}

// Shows the tasks of the chosen goal; before that there is nothing to fill in.
function showGoal() {
  const goal = $("submitForm").elements.goal.value;
  for (const c of $("typeCards").children) c.hidden = c.dataset.goal !== goal;
  $("taskBox").hidden = !tasksOf(goal).length;
  $("agentNote").hidden = goal !== "agent";
  $("offlineNote").hidden = goal === "agent";
}
function pickGoal() {
  const f = $("submitForm").elements, agent = f.goal.value === "agent";
  if (agent || f.network.checked) f.network.checked = f.always.checked = agent;
  if (agent) $("more").open = true;
  pick("type", tasksOf(f.goal.value)[0] ?? "");
  showGoal();
  $(agent ? "agentNote" : "taskBox").scrollIntoView({ block: "nearest" });
}
// A size that is enough for the task.
function sizeForType() {
  const f = $("submitForm").elements, need = types.find(t => t.id === f.type.value)?.mem_mb ?? 0;
  if (RECIPES[f.type.value]) return;
  const enough = ["1,512", "2,1536", "4,8192"].find(s => +s.split(",")[1] >= need);
  pick("size", enough ?? "");
  [f.cpu.value, f.mem.value] = enough ? enough.split(",") : [4, need];
}

// One plain sentence saying what pressing Deploy will do.
function summarise() {
  const f = $("submitForm").elements;
  const what = yamlMode ? "your YAML job" : (TEMPLATES[f.type.value]?.[0] ?? RECIPES[f.type.value]?.title ?? (f.goal.value === "agent" ? "your agent" : "a custom container"));
  const where = +f.node.value > 0 ? "the chosen machine" : "the first free machine";
  const size = yamlMode ? "" : ` · ${f.cpu.value} CPU, ${Math.max(+f.mem.value, types.find(t => t.id === f.type.value)?.mem_mb ?? 0)} MB`;
  // The most this can cost; only the time used is charged, rounded up by the operator's rules.
  let max = 0;
  const own = nodes.some(n => n.id === +f.node.value);
  if (me.pricing && !me.admin && !yamlMode && !own && !f.network.checked) {
    const asked = Math.round((+f.maxprice.value || 0) * 1e6), chosen = chosenOffer();
    const rate = chosen?.booking_id ? 0 : chosen ? (f.plan.value === "spot" && chosen.spot_price) || chosen.price : asked || Math.max(0, ...offers.filter(o => o.partner).map(o => o.price));
    max = rate * billedSeconds(+f.timeout.value) / 3600 * (groupSize() || 1);
  }
  $("summary").textContent = !yamlMode && !f.goal.value ? "" : `Run ${what.replace(/^Run /, "")} ${groupSize() ? `on ${plural(groupSize(), "file")}` : `on ${where}`}${size}` + (max ? ` · at most ${money(max)}` : chosenBooking() ? " · covered by your booking" : f.network.checked ? " · free on your own machines" : "");
  $("billingNote").hidden = !me.pricing;
  $("billingNote").textContent = me.pricing ? billingRules() : "";
}
const billedSeconds1 = () => me.pricing ? billedSeconds(1) : 0;
const groupSize = () => +($("submitForm").elements.folder.selectedOptions[0]?.dataset.files ?? 0);
// A file can come from three places; one is enough.
function fileSource(f) {
  const t = types.find(t => t.id === f.type.value), n = groupSize();
  const given = f.object.value || n || f.inputurl.value.trim();
  f.file.required = !yamlMode && !!t && !t.port && !cloneFrom && !given && !$("dropBox").hidden;
  $("groupNote").hidden = !n;
  $("groupNote").textContent = `${plural(n, "job")}, one for each file, on every machine that is free. Faster machines do more of them.${billedSeconds1() > 1 ? ` On other companies' machines each job is charged for at least ${minutes(billedSeconds1())}, so put very small files together first.` : ""}`;
  f.outobject.placeholder = n ? "results/" : "results/output.txt";
  $("outLabel").textContent = n ? "Folder for the results (optional)" : "Save the result as (optional)";
  return t && !t.port && !cloneFrom && !given && $("dropBox").hidden;
}
$("submitForm").addEventListener("change", e => {
  const f = $("submitForm").elements;
  if (e.target.name === "folder" && e.target.value) f.object.value = "";
  if (e.target.name === "object" && e.target.value) f.folder.value = "";
  if (e.target.name === "goal") pickGoal();
  if (["goal", "type"].includes(e.target.name)) { fillRecipe(); sizeForType(); pickType(); }
  if (e.target.name === "size" && e.target.value) [f.cpu.value, f.mem.value] = e.target.value.split(",");
  if (e.target.name === "size" && !e.target.value) $("advanced").open = true;
  // A gVisor machine takes only Standard jobs; say so rather than leave the job waiting.
  if (e.target.name === "node" && chosenOffer()?.standard) f.isolation.value = "standard";
  if (e.target.name === "node" && chosenOffer()?.spot_only) pick("plan", "spot");
  if (e.target.name === "plan" && chosenOffer()?.spot_only && e.target.value !== "spot") pick("node", "0");
  if (e.target.name === "plan") drawCardsAgain();
  if (e.target.name === "team" && f.team.checked) f.nodes.value = Math.max(2, teamOf(+f.node.value));
  if (e.target.name === "isolation" && chosenOffer()?.standard && e.target.value !== "standard") pick("node", "0");
  if (["node", "size", "type", "goal"].includes(e.target.name) && !RECIPES[f.type.value]) fitSize();
  checkFit();
});
$("submitForm").addEventListener("input", () => summarise());
$("submitForm").elements.country.addEventListener("change", checkFit);
// A wrong value inside a closed section must not block Deploy silently.
$("submitForm").addEventListener("invalid", e => {
  for (const d of [$("advanced"), $("more")]) if (d.contains(e.target)) d.open = true;
}, true);
$("deployButton").addEventListener("click", () => { $("submitError").textContent = ""; });
// A browser refuses a form without a word if the wrong field is not on the
// screen. Say it next to the button, in every form.
document.addEventListener("invalid", e => {
  const out = e.target.form?.querySelector(".error[role=alert]");
  if (!out || out.dataset.wrong || (e.target.offsetParent && e.target.form !== $("submitForm"))) return;
  const label = [...e.target.closest("label")?.childNodes ?? []].find(n => n.nodeType === 3 && n.textContent.trim())?.textContent.trim();
  out.textContent = `Please check "${label || e.target.closest("label")?.innerText.split("\n")[0] || e.target.ariaLabel || e.target.name}": ${e.target.validationMessage}`;
  out.dataset.wrong = "1"; // only the first of several
  setTimeout(() => delete out.dataset.wrong);
}, true);
$("submitForm").elements.network.onchange = () => checkFit();
$("submitForm").elements.allowips.oninput = $("submitForm").elements.sshkey.oninput = $("submitForm").elements.webport.oninput = () => checkFit();
$("submitForm").elements.maxlat.addEventListener("change", checkFit);
$("submitForm").elements.inputurl.oninput = () => checkFit();
["cpu", "mem", "disk", "gpu"].forEach(n => $("submitForm").elements[n].oninput = () => {
  if (n === "cpu" || n === "mem") pick("size", "");
  checkFit();
});
const offerLevel = o => o.confidential ? "Confidential (AMD SEV-SNP)" : o.standard ? "Standard (gVisor)" : o.batch_only ? "Isolated (Firecracker)" : "Isolated (VM)";
// One row per machine, so latency, size and price can be compared before choosing.
function pickRow(m, title, from, best) {
  const label = el("label", "", "pick"), input = document.createElement("input"), who = el("span", "", "who");
  input.type = "radio"; input.name = "node"; input.value = m?.id ?? 0;
  const face = el("span", "", "face");
  if (m) face.append(avatar(m.mine ? me.account : m.company, "avatar small"));
  label.append(input, face, who);
  if (!m) {
    who.append(el("strong", title), el("span", from, "sub"));
    label.append(el("span", "Recommended", "badge succeeded"));
    return label;
  }
  label.dataset.id = m.id;
  who.append(el("strong", title), el("span", [from, whereText(m), m.standard ? "Standard" : m.isolated === false && m.mine ? "No isolation" : "Isolated", offered(m.ssh, m.web)].filter(Boolean).join(" · "), "sub"), ...(m.green ? [leaf()] : []), ...(m.confidential_hw ? [hardwareLabel(m)] : []), ...groupLine(m), el("span", shortHealth(m), "sub" + (m.check && !m.check.ok ? " failed" : "")), el("span", "", "why"));
  const size = el("span", "", "size");
  size.append(el("strong", `${m.cpu} CPU · ${amount(m.mem_mb)}`), el("span", m.gpus ? `${m.gpus} GPU · ${m.arch}` : m.arch, "sub"));
  const distance = el("span", "", "distance");
  distance.append(m.offline ? el("span", "–", "muted") : meter(m, best));
  const price = el("span", "", "price");
  const spot = $("submitForm").elements.plan.value === "spot", cost = (spot && m.spot_price) || m.price;
  price.append(el("strong", m.booking_id ? "Booked" : m.mine ? "Free" : cost ? price2(cost) : "–"), el("span", m.booking_id ? "already paid" : m.mine ? "yours" : m.spot_only && me.on_demand ? "per hour, Spot only" : "per hour", "sub"));
  label.append(size, distance, price);
  return label;
}

const candidates = () => [
  ...deployable().filter(takesForms).map(n => ({ ...n, ssh: offersSSH(n), web: offersWeb(n), mine: true, from: "Your machine", title: `${short(n.owner)} #${n.id}`, standard: !n.isolated && n.sandboxed, offline: !n.online || n.paused })),
  ...offers.filter(o => o.partner && takesForms(o) && !o.ends_at).map(o => ({ ...o, from: org(o.company), title: `Machine #${o.id}` }))];

function drawMachineCards() {
  // Offline machines go last.
  const list = candidates().sort((a, b) => !!a.offline - !!b.offline || byDelay(a, b)), quickest = fastest(list.filter(m => !m.offline));
  whereOptions($("submitForm").elements.country, list);
  $("machineCards").replaceChildren(pickRow(null, "Automatic", "The first free machine that fits"),
    ...besideGroup(list, m => m).map(m => pickRow(m, m.title, m.from, m.id === quickest)));
}

// Says on each row what stands between the machine and this job, and which one suits it best.
function markRows(f) {
  const type = types.find(t => t.id === f.type.value), mem = Math.max(+f.mem.value, type?.mem_mb ?? 0), gpus = Math.max(+f.gpu.value, type?.gpus ?? 0), limit = +f.maxlat.value;
  const cost = m => m.mine || m.booking_id ? 0 : (f.plan.value === "spot" && m.spot_price) || m.price, most = (+f.maxprice.value || 0) * 1e6;
  const good = [];
  for (const m of candidates()) {
    const row = $("machineCards").querySelector(`[data-id="${m.id}"]`);
    if (!row) continue;
    const why = gpus > m.gpus && !m.gpus ? "No GPU"
      : m.cpu < +f.cpu.value || m.mem_mb < mem || m.disk_mb < +f.disk.value || m.gpus < gpus ? "Too small for this job"
      : !m.mine && m.standard && f.isolation.value !== "standard" ? "Needs Standard protection"
      : !m.mine && m.spot_only && f.plan.value !== "spot" ? "Takes Spot jobs only"
      : !inPlace(m, f.country.value) ? "Another location"
      : limit && !(msOf(m) > 0 && msOf(m) <= limit) ? "Over your latency limit"
      : !m.mine && f.network.checked ? "No network access on partner machines"
      : f.sshkey.value.trim() && !m.ssh ? "Does not offer SSH"
      : +f.webport.value && !m.web ? "Does not offer web apps"
      : hindrance(m, f)?.text ?? "";
    row.classList.toggle("unfit", !!why);
    row.classList.remove("suits");
    row.querySelector(".why").textContent = why || (m.offline ? "Offline now" : m.busy ? "Busy now" : "");
    if (!why && !m.offline && !m.busy && !(f.sshkey.value.trim() && !m.ssh) && !(+f.webport.value && !m.web) && !(most && cost(m) > most)) good.push([m, row]);
  }
  if (yamlMode || !f.goal.value || !good.length) return;
  const [m, row] = good.sort(([a], [b]) => cost(a) - cost(b) || byDelay(a, b))[0];
  row.classList.add("suits");
  row.querySelector(".why").textContent = "Suits this job" + (m.mine ? ", and is yours" : m.booking_id ? ", and is already paid" : me.pricing ? ", at the lowest price" : "");
}

const chosenBooking = () => { const o = chosenOffer(); return o?.booking_id ? bookings.find(b => b.id === o.booking_id) : null; };
// How many machines a job on this one could use together: those of its private
// network that are the company's own, or booked by it now.
function teamOf(id) {
  const own = nodes.some(n => n.id === id), list = own ? nodes : offers.filter(o => o.booking_id), net = list.find(m => m.id === id)?.connected;
  return net?.jobs ? list.filter(m => m.connected?.jobs && m.connected.group === net.group).length : 0;
}
const chosenOffer = () => offers.find(o => o.id && o.id === +$("submitForm").elements.node.value);

function fitSize() {
  const f = $("submitForm").elements, m = chosenOffer() ?? nodes.find(n => n.id === +f.node.value);
  if (!m || (+f.cpu.value <= m.cpu && +f.mem.value <= m.mem_mb)) return;
  f.cpu.value = Math.min(+f.cpu.value, m.cpu);
  f.mem.value = Math.min(+f.mem.value, m.mem_mb);
  pick("size", "");
  $("advanced").open = true;
}

// With data kept off the server, offer only what the server will accept.
function signalForm() {
  if (!me.signal_only) return;
  const f = $("submitForm").elements;
  $("dropBox").hidden = $("runOptions").hidden = true;
  $("signalNote").hidden = $("keepLogs").hidden = false;
  $("storageBox").open = true;
  $("storageBox").querySelector("summary").textContent = "Or give signed links";
  $("deploySub").textContent = "Say what you want to do and deploy. Add your storage if the job reads or writes files.";
  $("fileStep").textContent = "Your data (optional)";
  $("outLabel").textContent = "Save the result as (optional)";
  f.outobject.placeholder = "results/output.txt";
}

async function openDeploy(from = 0, node = 0, file = "") {
  cloneFrom = me.signal_only ? 0 : from; // a copied input would pass through the server
  $("submitForm").reset();
  filled = false;
  $("submitError").textContent = "";
    types = await (await api("/v1/job-types")).json();
    await loadLatency(true).catch(() => {});
    drawTemplates();
    signalForm();
    pick("type", "");
    showGoal();
    $("advanced").open = false;
    $("more").open = false;
    setYaml(false);
    drawMachineCards();
    pick("node", String(node));
    if (chosenOffer()?.standard) $("submitForm").elements.isolation.value = "standard";
    if (chosenOffer()?.spot_only || !me.on_demand) pick("plan", "spot");
    fitSize();
  checkFit();
  $("sshNew").hidden = true;
  fillSSH();
  run(async () => { const before = sshKeys.length; await loadSSHKeys(); if (sshKeys.length !== before && !$("submitForm").elements.sshpick.value) fillSSH(); });
  $("webBox").hidden = !me.web_apps;
  $("planField").hidden = !me.on_demand;
  $("submit").showModal();
  document.querySelector("#submit .body").scrollTop = 0;
  const chosen = $("machineCards").querySelector("input:checked")?.closest("label");
  $("machineCards").scrollTop = chosen ? chosen.offsetTop - $("machineCards").offsetTop - 60 : 0;
  run(async () => {
    await fillBucket();
    checkFit();
    if (file) $("submitForm").elements[/\.(gguf|safetensors)$/.test(file) ? "model" : "object"].value = file;
    checkFit();
  });
}
$("submitForm").onsubmit = async e => {
  e.preventDefault();
  const f = e.target.elements;
  try {
    // From this browser the server only knows its own part of the way.
    const from = source(), limit = +f.maxlat.value, booked = chosenBooking();
    // The server ends the job a little before the booking, whatever is asked here.
    const runFor = booked && f.bookedtime.checked && !yamlMode ? Math.max(60, Math.ceil((new Date(booked.ends_at) - Date.now()) / 1000)) : +f.timeout.value;
    const extra = { nodes: f.team.checked ? Math.floor(+f.nodes.value) || 0 : 0, any_in_group: !!booked && !$("bookedAny").hidden && f.bookedany.checked, keep_logs: f.keeplogs.checked, interruptible: f.plan.value === "spot", volume: f.volume.value.trim(), ssh_key: f.sshkey.value.trim(), allow_ips: $("allowBox").hidden ? [] : addresses(f.allowips.value), web_port: me.web_apps ? +f.webport.value || 0 : 0, gpu_mem_mb: Math.round((+f.gpumem.value || 0) * 1024), latency_target: limit ? from : 0, max_latency: limit ? (from ? limit : Math.max(1, limit - myPing)) : 0, input_url: f.inputurl.value.trim(), output_url: f.outputurl.value.trim(),
      split: !me.signal_only && +f.split.value > 1 ? +f.split.value : 0, verify: f.verify.checked,
      model_object: f.model.value, keep_model: !!f.model.value && f.keepmodel.checked, endpoint: +f.endpoint.value || 0, input_folder: f.folder.value, output_folder: f.folder.value ? f.outobject.value.trim() : "", input_object: f.object.value, output_object: f.folder.value ? "" : f.object.value || f.outobject.value ? f.outobject.value.trim() : "" };
    const file = f.file.files[0];
    if (file && file.size > 100 * 1024 * 1024) throw new Error("Input must be 100 MB or smaller.");
    const input = !file ? "" : await new Promise((done, fail) => {
      const r = new FileReader();
      r.onload = () => done(r.result.split(",")[1] ?? "");
      r.onerror = () => fail(r.error);
      r.readAsDataURL(file);
    });
    await api("/v1/jobs", { method: "POST", body: JSON.stringify(yamlMode ? { ...extra, network: f.network.checked, always: f.always.checked, from: cloneFrom, yaml: f.yaml.value, input, node_id: +f.node.value, name: f.name.value, public: f.public.checked, allow_standard: f.isolation.value === "standard", country: f.country.value, green: f.green.checked, max_price: Math.round((+f.maxprice.value || 0) * 1e6) } : { network: f.network.checked, always: f.always.checked, max_price: Math.round((+f.maxprice.value || 0) * 1e6), public: f.public.checked, allow_standard: f.isolation.value === "standard", country: f.country.value, green: f.green.checked, ...extra,
      from: cloneFrom, node_id: +f.node.value, name: f.name.value,
      type: RECIPES[f.type.value] ? "" : f.type.value, image: f.image.value.trim(), command: !f.command.value.trim() && me.web_apps && +f.webport.value ? [] : ["sh", "-c", f.sshkey.value.trim() && !f.command.value.trim() ? `sleep ${runFor}` : f.command.value], input,
      cpu: +f.cpu.value, mem_mb: +f.mem.value, env: [...(f.type.value === "sql" ? ["SQL=" + f.sql.value, "FORMAT=" + f.sqlformat.value] : []), ...f.env.value.split("\n").filter(l => l.trim())], disk_mb: +f.disk.value, gpus: +f.gpu.value, timeout_s: runFor,
      arch: nodes[0]?.arch ?? "amd64" }) });
    const key = f.sshkey.value.trim();
    // The job runs either way; a key that is saved already is no problem.
    if (f.sshpick.value === "new" && key && f.sshsave.checked && !me.key_role) await saveSSHKey(`Key from ${new Date().toLocaleDateString([], { day: "numeric", month: "short", year: "numeric" })}`, key).catch(() => {});
    $("submit").close();
    await refresh();
  } catch (err) { $("submitError").textContent = err.message; }
};

// ---- adding hardware ----
let enrollToken = "", agentFlags = [], knownNodes = new Set();

const machineKinds = {
  firecracker: "A Linux machine with KVM and Docker. Each job boots its own small virtual machine with no network. It runs batch jobs only: no notebooks, model endpoints, ready-made job types, rented clusters or GPUs.",
  k8s: "Run it wherever kubectl is connected to the cluster. An agent is installed inside the cluster and runs each job as a locked-down pod. To share it with partners, the cluster needs a RuntimeClass named gvisor and a network plugin that enforces NetworkPolicy. The agent tests both; without them only your company can use it.",
  machine: "Works on Linux and on a Mac. The machine finds out by itself what it can do and takes the strongest protection: a virtual machine for each job, or else a gVisor sandbox. It shows what it needs to install and asks first. Linux without KVM, such as most cloud servers, needs Docker.",
  container: "Run it on a Linux host with Docker. To share it with partners, install gVisor on the host first (the second command below); without it only your company can use it.",
};

const fullHour = h => `${String(h).padStart(2, "0")}:00`;
// "22-7" is 22:00 to 07:00.
const hoursText = s => { const [from, to] = s.split("-"); return `${fullHour(from)} to ${fullHour(to)}`; };
for (const [name, hour] of [["from", 22], ["to", 7]]) {
  const list = $("hardwareForm").elements[name];
  list.replaceChildren(...Array.from({ length: 24 }, (_, h) => new Option(fullHour(h), h)));
  list.value = hour;
}

function showCommand() {
  const f = $("hardwareForm").elements, kind = f.kind.value;
  const limits = [], own = f.amount.value === "own", all = f.amount.value === "all";
  if (own && +f.cpu.value > 0) limits.push(["cpu", Math.floor(+f.cpu.value)]);
  if (own && +f.mem.value > 0) limits.push(["mem", Math.round(+f.mem.value * 1024)]);
  if (own && +f.disk.value > 0) limits.push(["disk", Math.round(+f.disk.value * 1024)]);
  $("ownLimit").hidden = !own;
  for (const i of [f.cpu, f.mem, f.disk]) i.disabled = !own;
  $("amountNote").textContent = `${own ? "What you leave empty is chosen by itself. A server never offers more than it has. " : "Free disk: half of it, up to 50 GB. "}A graphics card is always offered whole. To change this later, remove the server and add it again.`;
  const limited = f.limited.checked, same = f.from.value === f.to.value;
  $("hoursBox").hidden = !limited;
  f.from.disabled = f.to.disabled = !limited;
  f.to.setCustomValidity(limited && same ? "Choose an end that differs from the start." : "");
  $("hoursNote").textContent = same ? "Choose an end that differs from the start." : `Every day from ${hoursText(`${f.from.value}-${f.to.value}`)}, in the server's own time zone. A job that started before the end runs on until it is done. These servers cannot be booked.`;
  if (limited && !same) limits.push(["schedule", `${f.from.value}-${f.to.value}`]);
  $("needs").textContent = machineKinds[kind];
  $("offerK8s").hidden = kind !== "k8s";
  $("gvisorStep").hidden = true;
  const flags = limits.flatMap(([k, v]) => ["-" + k, v]);
  if (all) flags.push("-all");
  if (f.green.checked) flags.push("-green");
  const noTypes = kind === "k8s" || kind === "firecracker";
  $("jobTypesBox").hidden = noTypes;
  if (!noTypes && f.jobtypes.checked) flags.push("-job-types");
  const install = (...more) => [`curl -fsSL ${location.origin}/install.sh | sh -s --`, location.origin, enrollToken, ...agentFlags, ...more, ...flags].join(" ");
  if (all) limits.push(["all", 1]);
  if (f.green.checked) limits.push(["green", 1]);
  const query = limits.length ? "?" + new URLSearchParams(limits) : "";
  $("command").textContent = !enrollToken ? "Creating your command…" :
    kind === "k8s" ? `kubectl apply -f "${location.origin}/import/${enrollToken}.yaml${query}"` :
    kind === "machine" ? install() :
    kind === "firecracker" ? install("-runtime", "firecracker") :
    // The shared folder has the same path inside and out, so job containers can mount it.
    `mkdir -p "$HOME/.computemesh" && docker run -d --restart unless-stopped --name computemesh-agent --network host ` +
    `-v /var/run/docker.sock:/var/run/docker.sock -v "$HOME/.computemesh:$HOME/.computemesh" -e HOME="$HOME" ` +
    `docker:cli sh -c 'if [ -f "$HOME/.computemesh/agent.json" ]; then exec "$HOME/.computemesh/bin/mesh-agent"; fi; apk add --no-cache curl && ${install("-runtime", '$(docker info -f "{{json .Runtimes}}" | grep -q runsc && echo gvisor || echo docker)')}'`;
  $("copyCommand").disabled = !enrollToken;
  $("endCommand").textContent = enrollToken ? "Cancel this command" : "Make a new command";
  $("winStep").hidden = kind !== "machine" || !enrollToken;
  $("winCommand").textContent = [`& ([scriptblock]::Create((irm ${location.origin}/install.ps1)))`, location.origin, enrollToken, ...agentFlags, ...flags].join(" ");
  $("loopStep").hidden = kind !== "machine" || !enrollToken || !(+f.count.value > 1);
  $("loopCommand").textContent = `for s in server1 server2 server3; do\n  ssh -t "$s" '${install("-yes")}'\ndone`;
  $("gvisorStep").hidden = kind !== "container";
  $("gvisorCommand").textContent = `curl -fsSL ${location.origin}/install.sh | sh -s -- ${location.origin} -gvisor-only`;
}

// Adding servers goes step by step; the last one, price and sharing, has its own window.
let addStep = 0, arrived = 0;
function showAddStep(n, skipped = false) {
  addStep = n;
  $("hardwareForm").querySelectorAll(".body > section").forEach((s, i) => s.hidden = i !== n);
  [...$("addSteps").children].forEach((li, i) => { li.className = i < n && !(skipped && i === 3) ? "past" : ""; li.ariaCurrent = i === n ? "step" : null; li.hidden = i === 3 && !canManage(); });
  if (n === 1 && (!enrollToken || madeFor !== commandBody())) makeCommand();
  $("addBack").hidden = !n;
  $("addNext").hidden = n > 1;
  $("hardwareForm").querySelector(".body").scrollTop = 0;
}
$("addBack").onclick = () => { showAddStep(addStep === 4 ? 2 : addStep - 1); watchConnect(); }; // price and sharing has its own window
$("addNetwork").onclick = () => { showAddStep(4, true); watchConnect(); };

// What the first network check found on the new machines, and what to change.
let networkShown = "";
function drawAddNetwork(fresh) {
  const groups = [...new Set(fresh.map(n => n.group).filter(Boolean))].map(name => ({ name, list: nodes.filter(n => ownMachine(n) && n.group === name) }));
  const now = JSON.stringify([fresh.map(n => [n.id, n.online, isChecking(n), n.reach, n.reach_port, netTrouble(n)]), groups.map(g => g.list.map(n => [n.id, !!n.connected, n.link_asked, n.links.length]))]);
  if (now === networkShown) return;
  networkShown = now;
  $("addNetworks").replaceChildren(...fresh.map(n => {
    const box = el("article", "", "arrival"), top = el("div"), chips = el("div", "", "chips"), list = el("ul", "", "netList"), found = netTrouble(n);
    top.append(el("strong", `${short(n.owner)} #${n.id}`), el("span", n.public_ip || "No public address", "sub"));
    chips.append(netChip(n));
    list.append(...found.map(netRow));
    const again = button("Check again", () => run(async () => { await api(`/v1/nodes/${n.id}/check`, { method: "POST", body: JSON.stringify({ port: n.ssh_port || 22001 }) }); await refresh(); }));
    again.disabled = isChecking(n) || !n.online;
    box.append(top, chips, ...found.length ? [list] : isChecking(n) || !n.reach ? [] : [el("p", "Nothing to change.", "muted")], ...canManage() ? [actionsRow(again, button("SSH and web apps", () => openShare(n.id, "network")))] : []);
    return box;
  }), ...groups.map(({ name, list }) => {
    const box = el("article", "", "arrival"), all = list.every(n => n.connected), asked = list[0].link_asked, goesOn = asked && Date.now() - new Date(asked) < CHECK_TIME && !all;
    const top = el("div"), chips = el("div", "", "chips");
    top.append(el("strong", `Group ${name}`), el("span", `${plural(list.length, "server")} in one private network`, "sub"));
    chips.append(all ? chip("All connected", "green") : goesOn ? chip("Checking…", "blue") : asked ? chip("Not all connected", "red") : chip("Not checked"));
    const check = button("Check private network", () => run(async () => { await api("/v1/groups/check", { method: "POST", body: JSON.stringify({ name }) }); await refresh(); }));
    check.disabled = goesOn || list.length < 2;
    box.append(top, chips, ...asked && !all && !goesOn ? [el("p", "Allow TCP connections between these servers for your private network only. Hardware, Groups shows which do not reach each other.", "muted")] : [], ...canManage() ? [actionsRow(check)] : []);
    return box;
  }));
}

// Follows the new machines from the command until they are ready to share.
let connectShown = "";
function watchConnect() {
  const fresh = nodes.filter(n => ownMachine(n) && !knownNodes.has(n.id)), count = Math.max(+$("hardwareForm").elements.count.value || 1, fresh.length), waiting = count - fresh.length;
  $("connectCount").textContent = fresh.length ? `${fresh.length} of ${plural(count, "server")} connected.` : "Waiting for the first server. This page notices it by itself.";
  const ready = fresh.filter(n => !n.join_code && (n.private || (me.pricing && !n.price))).map(n => n.id);
  if (addStep === 1 && fresh.length > arrived && !waiting) showAddStep(2); // the last one has just come
  arrived = fresh.length;
  $("connectShare").hidden = addStep !== 2 || !ready.length || !canManage();
  $("connectShare").textContent = ready.length === 1 ? "Set price and share" : `Set up all ${ready.length} together`;
  $("connectShare").onclick = () => openSetup(ready);
  $("addNetwork").hidden = addStep !== 2 || !fresh.length;
  if (addStep === 4) drawAddNetwork(fresh);
  const steps = fresh.map(n => {
    const safe = n.isolated || n.sandboxed, net = netTrouble(n);
    return { name: `${short(n.owner)} #${n.id}`, sub: [`${n.cpu} CPU`, amount(n.mem_mb), cardText(n)].filter(Boolean).join(" · "), steps: [
      n.join_code ? ["Waiting for your approval", "amber"] : ["Approved", "green"], safe ? [n.isolated ? "Own VM for each job" : "gVisor sandbox", "green"] : ["Private only", "amber"],
      n.check ? n.check.ok ? ["Tested", "green"] : ["Test failed", "red"] : ["Testing…", "blue"],
      isChecking(n) || !n.reach ? ["Checking network…", "blue"] : net.length ? [`Network: ${net[0].next}`, net.some(l => l.tone === "bad") ? "red" : "amber"] : ["Network OK", "green"]],
      why: [n.check && !n.check.ok && "The test job did not work: " + n.check.error, !safe && "No virtual machine or gVisor found, so it runs only your company's jobs. Supported platforms in the documentation says what is missing."].filter(Boolean), id: n.id, code: n.join_code, from: n.join_from };
  });
  // Redrawn only on a change, so what has the focus keeps it.
  const now = JSON.stringify([steps, waiting]);
  if (now === connectShown) return;
  connectShown = now;
  $("connect").replaceChildren(...steps.map(s => {
    const box = el("article", "", "arrival"), top = el("div"), chips = el("div", "", "chips");
    top.append(el("strong", s.name), el("span", s.sub, "sub"));
    chips.append(...s.steps.map(([text, tone]) => chip(text, tone)));
    const node = nodes.find(n => n.id === s.id);
    box.append(top, chips, ...s.code ? [joinNumber(s.code), el("p", `Is it the same on the server's screen? It joined from ${s.from || "an unknown address"}.`, "muted")] : [], ...s.why.map(w => el("p", w, "muted")), ...s.code ? mayApprove() ? [actionsRow(button("Approve", () => approveNode(node), ""), button("Remove", () => turnAway(node), "ghost danger"))] : [el("p", "Your company admin approves it.", "muted")] : !canManage() ? [] : [button("Open", () => openShare(s.id, "network"))]);
    return box;
  }), ...waiting > 0 ? [el("article", `Waiting for ${waiting} ${fresh.length ? "more" : waiting === 1 ? "server" : "servers"}…`, "arrival waits")] : []);
}

// A new command for the chosen number of servers.
let commandFor = 0, commandToken = "", madeFor = "";
// What the server keeps with the command. Everything else is in the command itself.
const commandBody = () => { const f = $("hardwareForm").elements; return JSON.stringify({ count: Math.min(50, Math.max(1, Math.round(+f.count.value) || 1)), group: f.group.value.trim(), node_type: f.nodetype.value.trim() }); };
// A command that is replaced or no longer wanted stops working.
const cancelToken = token => api("/v1/enroll-tokens/cancel", { method: "POST", body: JSON.stringify({ token }) }).catch(() => {}); // or it is used up already
async function endCommand() {
  const token = commandToken;
  commandToken = enrollToken = "";
  if (token) await cancelToken(token);
}
async function makeCommand() {
  const body = commandBody(), { count } = JSON.parse(body), mine = ++commandFor;
  $("runWhere").textContent = count === 1 ? "Run this command on the server" : `Run the same command on each of the ${count} servers`;
  $("commandLife").textContent = count === 1 ? "Works once, for 1 hour." : `Works for ${count} servers, for 4 hours.`;
  enrollToken = "";
  showCommand();
  watchConnect();
  $("hardwareError").textContent = "";
  try {
    await endCommand();
    const made = await (await api("/v1/enroll-tokens", { method: "POST", body })).json();
    if (mine !== commandFor) return void cancelToken(made.token); // something has changed meanwhile
    madeFor = body;
    commandToken = enrollToken = made.token;
    // With the encrypted agent port on, the machine connects there instead.
    agentFlags = made.agent_url ? ["-server", made.agent_url, "-ca-hash", made.ca_hash] : [];
    showCommand();
  } catch (err) { $("hardwareError").textContent = err.message; }
}
function countBy(n) {
  const f = $("hardwareForm").elements;
  f.count.value = JSON.parse(commandBody()).count;
  f.count.value = Math.min(50, Math.max(1, +f.count.value + n));
  countLimits();
}
const countLimits = () => { const { count } = JSON.parse(commandBody()); $("countLess").disabled = count <= 1; $("countMore").disabled = count >= 50; };
$("countLess").onclick = () => countBy(-1);
$("countMore").onclick = () => countBy(1);

$("addNode").onclick = () => run(async () => {
  const f = $("hardwareForm").elements;
  knownNodes = new Set(nodes.map(n => n.id));
  connectShown = networkShown = "";
  commandToken = enrollToken = ""; // an earlier command may still be running somewhere
  commandFor++;
  arrived = 0;
  f.kind.value = "machine";
  f.amount.value = "all";
  f.limited.checked = false;
  f.count.value = 1;
  f.group.value = f.nodetype.value = "";
  $("groupNames").replaceChildren(...[...new Set(nodes.filter(ownMachine).map(n => n.group).filter(Boolean))].map(g => Object.assign(el("option"), { value: g })));
  $("hardwareError").textContent = "";
  countLimits();
  showCommand();
  $("localOnly").hidden = !["127.0.0.1", "localhost"].includes(location.hostname);
  showAddStep(0);
  $("hardware").showModal();
});
$("hardwareForm").oninput = () => { countLimits(); showCommand(); };
$("hardwareForm").onsubmit = e => { e.preventDefault(); if (addStep < 2) { showAddStep(addStep + 1); watchConnect(); } };
$("endCommand").onclick = () => run(async () => {
  if (!enrollToken) return makeCommand();
  await endCommand();
  showCommand();
  $("command").textContent = "This command no longer works.";
  $("commandLife").textContent = "";
});
$("copyCommand").onclick = () => run(async () => {
  await navigator.clipboard.writeText($("command").textContent);
  $("copyCommand").textContent = "Copied";
  setTimeout(() => $("copyCommand").textContent = "Copy command", 2000);
});
$("invite").onclick = () => { $("inviteForm").reset(); $("newKey").hidden = true; $("inviteError").textContent = ""; $("inviteDialog").showModal(); };
// Do not leave a key in the page after the dialog closes.
$("inviteDialog").onclose = () => $("newKey").textContent = "";


$("inviteForm").onsubmit = async e => {
  e.preventDefault();
  try {
    const res = await api("/v1/accounts", { method: "POST", body: JSON.stringify({ name: e.target.elements.name.value }) });
    $("newKey").textContent = (await res.json()).key + "\n\nCopy this key now. It is not shown again.";
    $("newKey").hidden = false;
  } catch (err) { $("inviteError").textContent = err.message; }
};

async function start() {
  sso = await (await fetch("/v1/auth-config")).json();
  $("register").hidden = !sso.signup;
  $("access").hidden = sso.signup; // by invitation, unless companies can register
  if (sso.issuer) {
    signInButtons.forEach(b => b.hidden = false);
    await finishSignIn();
  } else $("keyBox").hidden = !($("keyBox").open = true); // no Keycloak: the key is the only way in
  if (key) await refresh(); else $("login").hidden = false;
  await openInvitation();
}
const leftWith = sessionStorage.getItem("signedOut");
sessionStorage.removeItem("signedOut");
start().then(() => { if (leftWith) $("loginError").textContent = leftWith; })
  .catch(e => { $("login").hidden = false; $("loginError").textContent = e.message; });
// One at a time, so a slow connection does not pile up requests. A tab in the
// background asks every 30 seconds, and at once when it is opened again.
let refreshing = false, beat = 0;
async function poll() {
  if (refreshing || (document.hidden && ++beat % 10)) return;
  refreshing = true;
  await refresh(true).catch(report);
  refreshing = false;
}
setInterval(poll, 3000);
document.addEventListener("visibilitychange", poll);

// On this computer the documentation is the local preview.
if (["127.0.0.1", "localhost"].includes(location.hostname)) $("docsLink").href = "http://127.0.0.1:5173/";

// YouTube is loaded only when someone asks for the video.
$("watch").onclick = e => {
  e.preventDefault();
  const player = document.createElement("iframe");
  player.src = "https://www.youtube-nocookie.com/embed/YTD93y_TZ0U?autoplay=1";
  player.title = "What is ComputeMesh?";
  player.allow = "autoplay; encrypted-media; picture-in-picture; fullscreen";
  // YouTube refuses to play when it is not told which site it is on.
  player.referrerPolicy = "strict-origin-when-cross-origin";
  $("watch").replaceWith(player);
};

// ---- choices ----
// Puts a list of usual values in front of a field. The field itself stays: it
// holds the value, and shows for "Other…" or a value that is not in the list.
function choices(input, options, other = "Other…") {
  const box = input.closest(".unit") ?? input, list = el("select"), native = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value"), needed = input.required;
  const OTHER = "\u0000", same = (a, b) => a === b || (input.type === "number" && a !== "" && b !== "" && +a === +b);
  list.append(...options.map(([value, label]) => new Option(label, value)), ...other ? [new Option(other, OTHER)] : []);
  const show = own => { box.hidden = !own; input.required = needed && own; list.required = needed && !own; };
  const sync = () => {
    const now = native.get.call(input), hit = options.find(([v]) => same(String(v), now));
    for (const o of list.options) o.disabled = input.type === "number" && o.value !== OTHER && o.value !== "" && ((input.max && +o.value > +input.max) || (input.min && +o.value < +input.min));
    if (!hit && other) list.value = OTHER;
    else list.value = hit ? hit[0] : "";
    show(!hit && !!other);
  };
  Object.defineProperty(input, "value", { configurable: true, get() { return native.get.call(this); }, set(v) { native.set.call(this, v); sync(); } });
  const tell = () => { for (const kind of ["input", "change"]) input.dispatchEvent(new Event(kind, { bubbles: true })); };
  list.addEventListener("input", e => {
    e.stopPropagation();
    if (list.value === OTHER) { show(true); input.focus(); } else { native.set.call(input, list.value); show(false); }
    tell();
  });
  list.addEventListener("change", e => e.stopPropagation());
  list.addEventListener("focus", () => { if (box.hidden) sync(); });
  input.form.addEventListener("reset", () => setTimeout(sync));
  new MutationObserver(() => { list.disabled = input.disabled; }).observe(input, { attributeFilter: ["disabled"] });
  list.disabled = input.disabled;
  // The label then names the list, so the field for an own value needs its name too.
  const name = input.closest("label")?.firstChild.textContent.trim();
  if (name) input.ariaLabel ||= name;
  box.before(list);
  sync();
}
{
  const each = (values, label) => values.map(v => [String(v), label(v)]), field = (form, name) => $(form).elements[name];
  const cpus = (none, most = 64) => [...none ? [["", none]] : [], ...each([1, 2, 4, 8, 16, 32, 64].filter(n => n <= most), n => plural(n, "CPU"))];
  const gb = (none, sizes) => [...none ? [["", none]] : [], ...each(sizes, n => `${n} GB`)];
  const mb = (none, sizes) => [...none ? [["", none]] : [], ...each(sizes, n => n < 1024 ? `${n} MB` : `${n / 1024} GB`)];
  const euros = (none, prices) => [["", none], ...each(prices, p => `€${p.toFixed(2)}`)];
  const hours = n => plural(n, "hour");
  const RAM = [512, 1024, 2048, 4096, 8192, 16384, 32768, 65536, 131072], PRICES = [0.25, 0.5, 1, 2, 3, 5, 10];

  choices(field("submitForm", "cpu"), cpus());
  choices(field("submitForm", "mem"), mb("", RAM));
  choices(field("submitForm", "disk"), mb("", [1024, 2048, 5120, 10240, 20480, 51200, 102400]));
  choices(field("submitForm", "gpu"), [["0", "None"], ...each([1, 2, 4, 8], n => plural(n, "GPU"))]);
  choices(field("submitForm", "gpumem"), gb("Any", [8, 12, 16, 24, 40, 48, 80]));
  choices(field("submitForm", "timeout"), [["900", "15 minutes"], ["1800", "30 minutes"], ...each([1, 2, 4, 8, 12, 24], hours).map(([h, l]) => [String(h * 3600), l])], "Other, in seconds…");
  choices(field("submitForm", "maxprice"), euros("Any price", PRICES));
  choices(field("submitForm", "webport"), [["", "None"], ["8080", "8080"], ["3000", "3000"], ["8000", "8000"], ["8888", "8888 (Jupyter)"], ["7860", "7860 (Gradio)"]]);

  choices(field("rentForm", "cpu"), cpus());
  choices(field("rentForm", "mem"), mb("", RAM.filter(n => n >= 2048)));
  choices(field("rentForm", "hours"), each([1, 2, 4, 8, 12, 24], hours));
  choices(field("ciForm", "cpu"), cpus());
  choices(field("ciForm", "mem"), gb("", [1, 2, 4, 8, 16, 32]));

  choices(field("hardwareForm", "cpu"), cpus("Half"));
  choices(field("hardwareForm", "mem"), [["", "Half"], ...each([2, 4, 8, 16, 32, 64, 128, 256], n => `${n} GB`)]);
  choices(field("hardwareForm", "disk"), [["", "Half, up to 50 GB"], ...each([20, 50, 100, 200, 500, 1000], n => `${n} GB`)]);
  choices(field("shareForm", "maintnote"), [["", "None"], ...each(["New disks", "System updates", "Hardware repair", "Network work", "Power work", "Moving the machine"], t => t)]);

  choices(field("watchForm", "model"), [["", "Any"], ...each(["T4", "L4", "L40S", "A10", "A40", "A100", "H100", "H200", "RTX 3090", "RTX 4090", "RTX 5090", "RTX 6000"], t => t)]);
  choices(field("watchForm", "gpumem"), gb("Any", [8, 12, 16, 24, 40, 48, 80]));
  choices(field("watchForm", "gpus"), [["0", "None needed"], ...each([1, 2, 4, 8], n => plural(n, "GPU"))]);
  choices(field("watchForm", "cpu"), cpus("Any"));
  choices(field("watchForm", "mem"), gb("Any", [8, 16, 32, 64, 128, 256]));
  choices(field("watchForm", "price"), euros("Any price", PRICES));

  choices(field("offerForm", "max_minutes"), [["", "No limit"], ["30", "30 minutes"], ...each([1, 2, 4, 8, 12, 24], hours).map(([h, l]) => [String(h * 60), l])], "Other, in minutes…");
  choices(field("offerForm", "max_price"), euros("No limit", PRICES));
  choices(field("certForm", "kind"), [["", "Choose…"], ...each(["ISO/IEC 27001", "ISO/IEC 27017", "ISO/IEC 27018", "ISO/IEC 27701", "ISO/IEC 22237", "EN 50600", "ISO 50001", "ISO 22301", "BSI C5", "SOC 2 Type II", "PCI DSS"], t => t)]);
  choices(field("lowForm", "amount"), [["", "Never"], ...each([5, 10, 25, 50, 100, 250], n => `€${n}`)]);
  choices(field("bookingForm", "days"), [["1", "1 day"], ["3", "3 days"], ["7", "1 week"], ["14", "2 weeks"], ["30", "30 days"], ["60", "60 days"], ["90", "90 days"], ["180", "180 days"], ["365", "365 days"]], "Other number of days…");
  choices(field("storageForm", "region"), [["", "Choose…"], ["eu-central-1", "eu-central-1 (Frankfurt)"], ["eu-west-1", "eu-west-1 (Ireland)"], ["eu-west-3", "eu-west-3 (Paris)"], ["eu-north-1", "eu-north-1 (Stockholm)"], ["eu-south-1", "eu-south-1 (Milan)"], ["eu-west-2", "eu-west-2 (London)"], ["us-east-1", "us-east-1 (N. Virginia)"], ["us-west-2", "us-west-2 (Oregon)"], ["auto", "auto"]]);
}
