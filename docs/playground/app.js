const byId = id => document.getElementById(id);
const editor = byId("source");
const colors = byId("colors");
const listing = byId("teal");
const table = document.querySelector("table");
const picker = byId("picker");
const drafts = new Map();
const links = new Map();
const originalBounds = new Map();
let examples, id, result, worker, ready, delay, watchdog;
let serial = 0;
let program = "Approval";

function element(tag, text) {
  const node = document.createElement(tag);
  node.textContent = text;
  return node;
}

function title(name) {
  return name === "amm" ? "AMM" : name.charAt(0).toUpperCase() + name.slice(1);
}

// The fragment selects the contract. Skipping navigation must preserve it.
document.querySelector(".skip").addEventListener("click", event => {
  event.preventDefault();
  byId("main-content").focus({preventScroll:true});
  window.scrollTo(0, 0);
});

function menu() {
  for (const tier of ["beginner", "intermediate", "advanced"]) {
    byId("examples").append(element("h2", title(tier)));
    const group = document.createElement("optgroup");
    group.label = title(tier);
    picker.append(group);
    for (const key of Object.keys(examples)) {
      if (!key.startsWith(tier + "/")) continue;
      const label = title(key.split("/")[1]);
      const link = element("a", label);
      link.href = "#" + key;
      links.set(key, link);
      byId("examples").append(link);
      group.append(new Option(label, key));
    }
  }
  editor.disabled = picker.disabled = byId("compile").disabled = byId("copy-source").disabled = false;
  picker.onchange = () => { location.hash = picker.value; };
  window.onhashchange = selectExample;
  selectExample();
}

function selectExample() {
  const hash = location.hash.slice(1);
  id = links.has(hash) ? hash : "beginner/counter";
  picker.value = id;
  for (const [key, link] of links) {
    if (key === id) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  const name = id.split("/")[1];
  byId("tier").textContent = title(id.split("/")[0]) + " · Golden example";
  byId("title").textContent = title(name);
  byId("filename").textContent = name + ".go";
  const summary = examples[id].Source.split("\n")[0].replace(/^\/\/ Package \w+ /, "");
  if (id === "beginner/counter") {
    byId("description").replaceChildren("Change ", element("code","count++"), " to ",
      element("code","count += expected"), " and compare the static bound.");
  } else {
    byId("description").textContent = title(summary);
  }
  editor.value = drafts.get(id) ?? examples[id].Source;
  editor.scrollTop = editor.scrollLeft = 0;
  program = "Approval";
  requestBuild(0);
}

function clearOutput(message, error = "") {
  result = null;
  byId("status").textContent = message;
  byId("size").textContent = byId("origin").textContent = "";
  byId("copy").disabled = true;
  byId("copy").textContent = "Copy";
  listing.classList.toggle("error", !!error);
  listing.textContent = error;
  if (message === "Compilation failed") {
    editor.setAttribute("aria-invalid", "true");
    editor.setAttribute("aria-errormessage", "teal");
    byId("feedback").textContent = error;
  } else {
    editor.removeAttribute("aria-invalid");
    editor.removeAttribute("aria-errormessage");
    byId("feedback").textContent = "";
  }
  table.hidden = true;
  byId("rows").replaceChildren();
  byId("note").textContent = error ? "Fix the error and compile to see costs." : "Waiting for compilation…";
}

function requestBuild(wait) {
  const changed = editor.value !== examples[id].Source;
  if (changed) drafts.set(id, editor.value);
  else drafts.delete(id);
  links.get(id).classList.toggle("edited", changed);
  byId("draft").textContent = changed ? "Edited" : "Original";
  byId("reset").disabled = !changed;
  byId("copy-source").textContent = "Copy";
  if (colors.textContent !== editor.value) editor.parentElement.classList.remove("colored");
  byId("numbers").textContent = editor.value.split("\n").map((_, i) => i + 1).join("\n");
  editor.onscroll();
  clearTimeout(delay);
  ++serial;
  clearOutput("Compiling…");
  showProgram();
  delay = setTimeout(() => {
    if (!worker) start();
    else if (ready) send();
  }, wait);
}

function send() {
  ready = false;
  watchdog = setTimeout(() => stop("Compilation timed out. Try a smaller edit."), 15000);
  worker.postMessage({ serial, id, source: editor.value });
}

function stop(reason) {
  clearTimeout(watchdog);
  worker?.terminate();
  worker = null;
  clearOutput("Compiler stopped", reason);
  if (!examples) {
    byId("description").textContent = "Open this file in a current browser with WebAssembly and web workers enabled.";
    byId("note").textContent = "Reload the page to try again.";
  }
}

function start() {
  try {
    const url = URL.createObjectURL(new Blob([workerSource], { type: "text/javascript" }));
    worker = new Worker(url);
    URL.revokeObjectURL(url);
    worker.onerror = event => stop(event.message || "Unable to start the compiler.");
    worker.onmessage = ({ data }) => {
      clearTimeout(watchdog);
      if (data.failure) return stop(data.failure);
      ready = true;
      if (data.catalog) {
        if (examples) return send();
        examples = data.catalog;
        return menu();
      }
      // Only the most recent source can populate either panel.
      if (data.serial !== serial) {
        clearTimeout(delay);
        return send();
      }
      paintSource(data.result.Highlight);
      if (data.result.Error) return clearOutput("Compilation failed", data.result.Error);
      result = data.result;
      byId("status").textContent = "Compiled · AVM " + result.Manifest.avm;
      showProgram();
      showCosts();
    };
    watchdog = setTimeout(() => stop("Compiler startup timed out."), 30000);
    worker.postMessage({ wasm });
  } catch (error) {
    stop(String(error));
  }
}

function showProgram() {
  for (const name of ["Approval", "Clear"]) {
    byId(name.toLowerCase()).setAttribute("aria-pressed", String(program === name));
  }
  if (!result) return;
  listing.replaceChildren();
  listing.scrollTop = listing.scrollLeft = 0;
  for (const line of result[program].trimEnd().split("\n")) {
    const row = element("span", "");
    const opcode = line.split(" ", 1)[0];
    row.append(element("b", opcode), line.slice(opcode.length));
    listing.append(row);
  }
  const key = program.toLowerCase();
  const manifest = result.Manifest;
  byId("size").textContent = manifest.bytes[key] + " bytes · " + bound(manifest.resources[key]?.cost);
  byId("copy").disabled = false;
  byId("copy").textContent = "Copy";
}

function bound(cost) {
  return Number.isSafeInteger(cost) ? "≤ " + cost + " units" : "Unknown bound";
}

function showCosts() {
  const profile = drafts.has(id) ? null : examples[id].Profile;
  const routes = result.Manifest.routes ?? [];
  if (profile) {
    originalBounds.set(id, new Map(routes.map(route => [route.signature, route.resources?.cost])));
  }
  byId("origin").textContent = profile ? "Original · Signed scenarios" : "Edited · Static bounds only";
  for (const route of routes) {
    const name = route.signature?.split("(")[0] || "Bare call";
    const method = element("td", name);
    method.title = route.signature ?? name;
    const cost = route.resources?.cost;
    const limit = element("td", bound(cost));
    if (cost?.unknown) limit.title = cost.unknown;
    const original = originalBounds.get(id)?.get(route.signature);
    if (!profile && Number.isSafeInteger(original) && Number.isSafeInteger(cost)) {
      const difference = cost - original;
      if (difference) limit.append(" (" + (difference > 0 ? "+" : "") + difference + ")");
    }
    const row = document.createElement("tr");
    row.append(method, limit);
    const m = profile?.[name];
    const used = element("td", "—");
    if (m) {
      const meter = document.createElement("progress");
      meter.max = m.Budget;
      meter.value = m.Units;
      meter.setAttribute("aria-label", name + " budget used");
      used.replaceChildren(meter, m.Units + " / " + m.Budget);
    }
    row.append(used, element("td", m ? m.Fee + " µALGO" : "—"));
    byId("rows").append(row);
  }
  table.hidden = !routes.length;
  byId("note").textContent = (routes.length ? "" : "No method routes. See the program bound above. ") +
    (profile ? "Bounds exclude child apps. Ledger measurements include them and depend on the inputs and state."
      : "Changes in parentheses compare bounds with the original method. No ledger measurements for edits. Bounds exclude child apps.");
}

// The textarea always owns editing, selection and undo. Only show the color
// layer when it exactly matches the current buffer, never a delayed revision.
function paintSource(parts) {
  const content = document.createDocumentFragment();
  for (const {Kind, Text} of parts || []) {
    if (!Kind) { content.append(Text); continue; }
    const token = element("span", Text);
    token.className = Kind;
    content.append(token);
  }
  colors.replaceChildren(content);
  editor.parentElement.classList.toggle("colored", !!parts && colors.textContent === editor.value);
  editor.onscroll();
}

editor.onscroll = () => {
  byId("numbers").scrollTop = editor.scrollTop;
  colors.scrollTop = editor.scrollTop;
  colors.scrollLeft = editor.scrollLeft;
};
const narrow = matchMedia("(max-width: 49rem)");
function wrapSource(wrap) {
  const firstLine = editor.scrollTop === 0;
  editor.wrap = wrap ? "soft" : "off";
  editor.closest(".editor").classList.toggle("wrapped", wrap);
  byId("wrap").setAttribute("aria-pressed", String(wrap));
  if (firstLine) editor.scrollTop = 0;
  editor.onscroll();
}
wrapSource(narrow.matches);
narrow.addEventListener("change", event => wrapSource(event.matches));
byId("wrap").onclick = () => wrapSource(editor.wrap === "off");
editor.oninput = () => requestBuild(400);
editor.onkeydown = event => {
  if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
    event.preventDefault();
    requestBuild(0);
  }
};
byId("reset").onclick = () => {
  editor.value = examples[id].Source;
  requestBuild(0);
};
byId("compile").onclick = () => requestBuild(0);
byId("approval").onclick = () => { program = "Approval"; showProgram(); };
byId("clear").onclick = () => { program = "Clear"; showProgram(); };
async function copy(button, text, from) {
  try {
    await navigator.clipboard.writeText(text);
    if ((from === editor ? editor.value : result?.[program]) === text) button.textContent = "Copied";
  } catch {
    if (from === editor) {
      editor.focus();
      editor.select();
    } else {
      const range = document.createRange();
      range.selectNodeContents(from);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
    }
    button.textContent = "Selected";
  }
  const subject = from === editor ? "Source" : "TEAL";
  if (button.textContent !== "Copy") byId("feedback").textContent = subject + " " + button.textContent.toLowerCase();
  clearTimeout(button.copyTimer);
  button.copyTimer = setTimeout(() => {button.textContent = "Copy";}, 2000);
}
byId("copy").onclick = () => copy(byId("copy"), result[program], listing);
byId("copy-source").onclick = () => copy(byId("copy-source"), editor.value, editor);
if (/Mac|iPhone|iPad/.test(navigator.platform)) byId("shortcut").textContent = "⌘ ↵";
for (const button of document.querySelectorAll("[data-panel]")) {
  button.onclick = () => {
    const panel = document.querySelector(".panel." + button.dataset.panel);
    panel.focus({preventScroll:true});
    panel.scrollIntoView({block:"start"});
  };
}
byId("help").onclick = () => document.querySelector("dialog").showModal();
start();
