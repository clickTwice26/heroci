// Keeps #live up to date and follows the log. No dependencies. Server text
// is only ever added as text or as HTML the server itself escaped.
"use strict";

const offline = document.getElementById("offline");

// refresh replaces #live with a newer copy of the same page.
async function refresh() {
  const live = document.getElementById("live");
  if (!live?.dataset.refresh) return; // nothing will change any more
  if (!document.hidden) {
    try {
      const response = await fetch(location.href);
      if (!response.ok) throw new Error(response.statusText);
      const page = new DOMParser().parseFromString(await response.text(), "text/html");
      const next = page.getElementById("live");
      const open = live.querySelector("details")?.open;
      if (open) next.querySelector("details").open = true;
      live.replaceWith(next);
      offline.hidden = true;
    } catch {
      offline.hidden = false;
    }
  }
  schedule();
}

function schedule() {
  const seconds = Number(document.getElementById("live")?.dataset.refresh);
  if (seconds) setTimeout(refresh, seconds * 1000);
}

// A browser gets slow with a very long log: keep its end.
const maxLog = 2_000_000;

async function follow(log) {
  const response = await fetch(log.dataset.url);
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    const atEnd = log.scrollTop + log.clientHeight >= log.scrollHeight - 20;
    log.append(value);
    size += value.length;
    while (size > maxLog && log.childNodes.length > 1) {
      size -= log.firstChild.length;
      log.firstChild.remove();
    }
    if (atEnd) log.scrollTop = log.scrollHeight;
  }
  if (!log.hasChildNodes()) log.textContent = "This run has no log.";
}

schedule();
const log = document.getElementById("log");
if (log) follow(log).catch(() => { log.append("\n[the connection was lost; reload the page]\n"); });
