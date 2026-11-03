// Injected into every documentation page served by docview.
// The page is same-origin with the app shell and talks to it via postMessage.
(function () {
  var root = document.documentElement;

  function applyTheme(theme) {
    root.setAttribute("data-dv-theme", theme === "dark" ? "dark" : "light");
  }

  try {
    applyTheme(parent.document.documentElement.getAttribute("data-theme"));
  } catch (e) {}

  window.addEventListener("message", function (ev) {
    if (ev.data && ev.data.type === "theme") applyTheme(ev.data.theme);
  });

  // Report location and title so the shell can label tabs and the outline.
  function report() {
    parent.postMessage({ type: "nav", path: location.pathname + location.hash, title: document.title }, "*");
  }
  window.addEventListener("load", report);
  window.addEventListener("hashchange", report);

  // Links to other sites open in the system browser, never inside the reader.
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest && ev.target.closest("a[href]");
    if (!a) return;
    var url = new URL(a.href, location.href);
    if (url.origin !== location.origin && /^https?:$/.test(url.protocol)) {
      ev.preventDefault();
      parent.postMessage({ type: "external", href: url.href }, "*");
    }
  });

  // Keep the shortcuts working while the documentation has focus.
  document.addEventListener("keydown", function (ev) {
    if ((ev.ctrlKey || ev.metaKey) && ["k", "w", "t"].indexOf(ev.key.toLowerCase()) >= 0) {
      ev.preventDefault();
      parent.postMessage({ type: "key", key: ev.key.toLowerCase() }, "*");
    }
  });
})();
