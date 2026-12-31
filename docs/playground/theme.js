// The standalone playground has no React runtime for the shared ThemeProvider.
// Apply the same preference before first paint, even when opened as a local file.
(() => {
  const key = "tealgo.theme";
  const system = matchMedia("(prefers-color-scheme: dark)");
  let choice;
  try { choice = localStorage.getItem(key); } catch { /* Storage may be disabled. */ }

  function apply() {
    const dark = choice === "dark" || (choice !== "light" && system.matches);
    document.documentElement.classList.toggle("dark", dark);
    const button = document.getElementById("theme");
    if (button) {
      button.setAttribute("aria-pressed", String(dark));
      button.title = dark ? "Switch to light mode" : "Switch to dark mode";
    }
  }
  apply();
  system.addEventListener("change", apply);
  window.addEventListener("storage", event => {
    if (event.key === key || event.key === null) {
      choice = event.newValue;
      apply();
    }
  });
  document.addEventListener("DOMContentLoaded", () => {
    const button = document.getElementById("theme");
    apply();
    button.hidden = false;

    // Avoid a tab stop on every short snippet. Observe both the table and
    // its viewport as the compiler replaces rows and fonts finish loading.
    const observer = new ResizeObserver(entries => {
      for (const {target} of entries) {
        const view = target.matches("table") ? target.parentElement : target;
        if (view.scrollWidth > view.clientWidth) view.tabIndex = 0;
        else view.removeAttribute("tabindex");
        if (view.classList.contains("table-scroll")) {
          const hint = view.previousElementSibling;
          hint.hidden = !view.hasAttribute("tabindex");
        }
      }
    });
    for (const view of document.querySelectorAll(".table-scroll, .snippet pre")) {
      if (view.classList.contains("table-scroll")) {
        const hint = document.createElement("div");
        hint.className = "table-hint";
        hint.textContent = "Scroll sideways to see all columns.";
        hint.hidden = true;
        view.before(hint);
        observer.observe(view.querySelector("table"));
      }
      observer.observe(view);
    }
    button.addEventListener("click", () => {
      choice = button.getAttribute("aria-pressed") === "true" ? "light" : "dark";
      apply();
      try { localStorage.setItem(key, choice); } catch { /* Keep this tab usable. */ }
    });
  });
})();
