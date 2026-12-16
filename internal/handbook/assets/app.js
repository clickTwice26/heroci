// Copy buttons on code blocks, and search as you type. No dependencies.
"use strict";

for (const pre of document.querySelectorAll("main pre")) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = "Copy";
  button.addEventListener("click", async () => {
    await navigator.clipboard.writeText(pre.querySelector("code")?.innerText ?? pre.innerText);
    button.textContent = "Copied";
    setTimeout(() => { button.textContent = "Copy"; }, 1500);
  });
  pre.append(button);
}

const input = document.getElementById("search");
const list = document.getElementById("results");
let pending;
input?.addEventListener("input", () => {
  clearTimeout(pending);
  pending = setTimeout(async () => {
    const q = input.value.trim();
    list.replaceChildren();
    if (q.length < 2) return;
    const response = await fetch("/api/search?limit=8&q=" + encodeURIComponent(q));
    for (const r of await response.json()) {
      const item = document.createElement("li");
      const link = document.createElement("a");
      link.href = "/docs/" + r.slug + (r.anchor ? "#" + r.anchor : "");
      link.textContent = r.heading || r.title; // textContent: never HTML
      const note = document.createElement("small");
      note.textContent = r.snippet;
      item.append(link, note);
      list.append(item);
    }
  }, 150);
});
