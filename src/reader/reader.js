// Injected into every documentation page served by docview.
// The page is same-origin with the app shell and talks to it via postMessage.
(function () {
  var root = document.documentElement;

  // "dark" inverts the page with a CSS filter. "native" leaves it to Chromium's
  // own dark mode (experimental). "light" shows the page as authored, and asks
  // Chromium not to darken it either ("only light" is the documented opt-out).
  function applyTheme(theme) {
    var value = theme === "dark" || theme === "native" ? theme : "light";
    root.setAttribute("data-dv-theme", value);
    root.style.colorScheme = value === "light" ? "only light" : "";
  }

  // The shell decides per docset whether to invert colors and records the
  // result on the iframe element, so the first paint is already right.
  try {
    var fromFrame = window.frameElement && window.frameElement.getAttribute("data-dv-theme");
    applyTheme(fromFrame || parent.document.documentElement.getAttribute("data-theme"));
  } catch (e) {}

  // Text zoom: the shell owns the level, the page only applies it (CSS zoom).
  function applyZoom(percent) {
    var n = Number(percent);
    if (n >= 25 && n <= 500) root.style.zoom = String(n / 100);
  }

  try {
    var zoomFromFrame = window.frameElement && window.frameElement.getAttribute("data-dv-zoom");
    if (zoomFromFrame) applyZoom(zoomFromFrame);
  } catch (e) {}

  // Font overrides from Settings. The app has already validated the names
  // (letters, digits, spaces, dots, underscores, hyphens); the characters that
  // could end a CSS string or a rule are stripped again here regardless. The
  // element lists in reader.css are deliberately short: forcing every element
  // would break icon fonts.
  function applyFont(slot, name) {
    var attr = "data-dv-font-" + slot;
    var clean = String(name || "").replace(/["'\\;{}<>]/g, "");
    if (!clean) {
      root.removeAttribute(attr);
      root.style.removeProperty("--dv-font-" + slot);
      return;
    }
    root.setAttribute(attr, "");
    root.style.setProperty("--dv-font-" + slot, '"' + clean + '", ' + (slot === "code" ? "monospace" : "sans-serif"));
  }

  try {
    var frame = window.frameElement;
    if (frame) {
      applyFont("body", frame.getAttribute("data-dv-font-body"));
      applyFont("code", frame.getAttribute("data-dv-font-code"));
    }
  } catch (e) {}

  window.addEventListener("message", function (ev) {
    if (!ev.data) return;
    if (ev.data.type === "theme") applyTheme(ev.data.theme);
    else if (ev.data.type === "zoom") applyZoom(ev.data.zoom);
    else if (ev.data.type === "fonts") {
      applyFont("body", ev.data.body);
      applyFont("code", ev.data.code);
    }
  });

  // Ctrl + wheel zooms; the shell turns wheel movement into zoom steps.
  document.addEventListener(
    "wheel",
    function (ev) {
      if (!(ev.ctrlKey || ev.metaKey)) return;
      ev.preventDefault();
      parent.postMessage({ type: "zoomwheel", deltaY: ev.deltaY }, "*");
    },
    { passive: false }
  );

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
  var ctrlKeys = ["k", "w", "t", "f", ","];
  var zoomKeys = { "+": "zoomin", "=": "zoomin", Add: "zoomin", "-": "zoomout", _: "zoomout", Subtract: "zoomout", "0": "zoomreset" };
  document.addEventListener("keydown", function (ev) {
    if ((ev.ctrlKey || ev.metaKey) && ctrlKeys.indexOf(ev.key.toLowerCase()) >= 0) {
      ev.preventDefault();
      parent.postMessage({ type: "key", key: ev.key.toLowerCase() }, "*");
    } else if ((ev.ctrlKey || ev.metaKey) && zoomKeys[ev.key]) {
      ev.preventDefault();
      parent.postMessage({ type: "key", key: zoomKeys[ev.key] }, "*");
    } else if (ev.altKey && (ev.key === "ArrowLeft" || ev.key === "ArrowRight")) {
      ev.preventDefault();
      parent.postMessage({ type: "key", key: ev.key === "ArrowLeft" ? "back" : "forward" }, "*");
    } else if (ev.key === "Escape") {
      parent.postMessage({ type: "key", key: "escape" }, "*");
    }
  });
})();
