"use strict";
const $ = id => document.getElementById(id);
const el = (tag, text = "", className = "") => { const e = document.createElement(tag); e.textContent = text; e.className = className; return e; };
const time = t => new Date(t).toLocaleString("en", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
const date = d => new Date(d).toLocaleDateString("en", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
// Never "100%" for a day that missed a minute.
const percent = n => `${Math.floor(n * 100) / 100}%`;
document.documentElement.dataset.theme = localStorage.getItem("theme") || (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");

function say(tone, text, sub) {
  $("now").className = "card statusNow " + tone;
  $("nowText").textContent = text;
  $("nowSub").textContent = sub;
}

async function load() {
  let s;
  try {
    const res = await fetch("/v1/status");
    if (!res.ok) throw new Error();
    s = await res.json();
  } catch { return say("fails", "ComputeMesh does not answer properly", "Jobs that already run go on. This page tries again every minute."); }
  const problems = s.incidents ?? [], open = problems.filter(p => !p.resolved_at), days = s.days ?? [];
  say(open.length ? "fails" : "works", open.length ? "There is a problem" : "ComputeMesh works", open.length ? open.map(p => p.title).join(", ") : `Checked ${time(Date.now())}`);
  $("history").hidden = !days.length;
  const bar = d => { const i = el("i", "", !d ? "none" : d.up >= 99.5 ? "" : d.up >= 90 ? "some" : "down"); if (d) i.title = `${date(d.day)}: ${percent(d.up)}`; return i; };
  $("days").replaceChildren(...Array(Math.max(0, 90 - days.length)).fill(0).map(() => bar()), ...days.map(bar));
  $("daysText").textContent = days.length ? `Working ${percent(days.reduce((t, d) => t + d.up, 0) / days.length)} of the time since ${date(days[0].day)}. Green: 99.5% of the day or more. Amber: 90% or more. Red: less.` : "";
  $("daysTable").replaceChildren(...days.toReversed().map(d => { const tr = el("tr"); tr.append(el("td", date(d.day)), el("td", percent(d.up))); return tr; }));
  if (problems.length) $("problems").replaceChildren(...problems.map(p => {
    const a = el("article");
    a.append(el("strong", p.title), el("p", p.text), el("span", p.resolved_at ? `${time(p.started_at)} – ${time(p.resolved_at)} · solved` : `Since ${time(p.started_at)} · we are working on it`, "muted"));
    return a;
  }));
  else $("problems").replaceChildren(el("p", "None in the last 90 days.", "muted"));
}
load();
setInterval(load, 60000);
