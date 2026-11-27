// Injected into every documentation page served by docview.
//
// The page lives on its own origin, different from the app that frames it, so
// the two cannot reach into each other: everything goes through postMessage, to
// the app's origin only, and only messages from the app are acted on.
(function () {
  // Keep in sync with appOrigin in handler.go (a test checks that they match).
  var APP_ORIGIN = "http://wails.localhost";
  var root = document.documentElement;

  function toApp(message) {
    try {
      parent.postMessage(message, APP_ORIGIN);
    } catch (e) {}
  }

  // --- configuration from the app --------------------------------------------

  // "dark" inverts the page with a CSS filter. "native" leaves it to Chromium's
  // own dark mode. "light" shows the page as authored, and asks Chromium not to
  // darken it either ("only light" is the documented opt-out).
  function applyTheme(theme) {
    var value = theme === "dark" || theme === "native" ? theme : "light";
    root.setAttribute("data-dv-theme", value);
    root.style.colorScheme = value === "light" ? "only light" : "";
  }

  // Text zoom: the app owns the level, the page only applies it (CSS zoom).
  function applyZoom(percent) {
    var n = Number(percent);
    if (n >= 25 && n <= 500) root.style.zoom = String(n / 100);
  }

  // Font overrides. The app has already validated the names (letters, digits,
  // spaces, dots, underscores, hyphens); the characters that could end a CSS
  // string or a rule are stripped again here regardless. The element lists in
  // reader.css are deliberately short: forcing every element would break icon
  // fonts.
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

  // Until the app has said which theme to use the page stays hidden (see
  // reader.css), so a dark page never flashes white. The timer is the way out if
  // the app never answers, for example when the page is opened on its own.
  function markReady() {
    root.setAttribute("data-dv-ready", "");
  }
  setTimeout(markReady, 500);

  function applyConfig(config) {
    applyTheme(config.theme);
    applyZoom(config.zoom);
    applyFont("body", config.fontBody);
    applyFont("code", config.fontCode);
    markReady();
  }

  // --- find in page ----------------------------------------------------------

  function countMatches(text) {
    if (!text) return 0;
    var haystack = (document.body ? document.body.innerText : "").toLowerCase();
    var needle = text.toLowerCase();
    var count = 0;
    for (var i = haystack.indexOf(needle); i >= 0; i = haystack.indexOf(needle, i + needle.length)) count++;
    return count;
  }

  function find(text, step, backwards) {
    toApp({ type: "find-result", count: countMatches(text) });
    if (step && text) window.find(text, false, backwards, true);
  }

  // --- outline ---------------------------------------------------------------

  var headings = [];

  function reportOutline() {
    var items = [];
    headings = [];
    Array.prototype.forEach.call(document.querySelectorAll("h1, h2, h3"), function (h) {
      if (items.length >= 80) return;
      var text = (h.textContent || "").replace(/[¶#]\s*$/, "").trim();
      if (!text) return;
      items.push({ text: text, level: Number(h.tagName.charAt(1)) });
      headings.push(h);
    });
    toApp({ type: "outline", items: items });
  }

  // --- messages from the app -------------------------------------------------

  window.addEventListener("message", function (ev) {
    if (ev.origin !== APP_ORIGIN || ev.source !== parent || !ev.data) return;
    var data = ev.data;
    switch (data.type) {
      case "config":
        applyConfig(data);
        break;
      case "history":
        if (data.delta === -1 || data.delta === 1) history.go(data.delta);
        break;
      case "find":
        find(String(data.text || ""), !!data.step, !!data.backwards);
        break;
      case "find-clear":
        if (window.getSelection) window.getSelection().removeAllRanges();
        break;
      case "outline-scroll":
        if (headings[data.index]) headings[data.index].scrollIntoView({ behavior: "smooth", block: "start" });
        break;
    }
  });

  // --- messages to the app ---------------------------------------------------

  // Ask for the configuration as early as possible.
  toApp({ type: "hello" });

  // Report location and title so the app can label tabs and the navigator.
  function report() {
    toApp({ type: "nav", path: location.pathname + location.hash, title: document.title });
  }
  window.addEventListener("load", function () {
    report();
    reportOutline();
  });
  window.addEventListener("hashchange", report);

  // Links to other sites open outside the reader, never inside it.
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest && ev.target.closest("a[href]");
    if (!a) return;
    var url = new URL(a.href, location.href);
    if (url.origin !== location.origin && /^https?:$/.test(url.protocol)) {
      ev.preventDefault();
      toApp({ type: "external", href: url.href });
    }
  });

  // Ctrl + wheel zooms; the app turns wheel movement into zoom steps.
  document.addEventListener(
    "wheel",
    function (ev) {
      if (!(ev.ctrlKey || ev.metaKey)) return;
      ev.preventDefault();
      toApp({ type: "zoomwheel", deltaY: ev.deltaY });
    },
    { passive: false }
  );

  // Keep the shortcuts working while the documentation has focus.
  var ctrlKeys = ["k", "w", "t", "f", ","];
  var zoomKeys = { "+": "zoomin", "=": "zoomin", Add: "zoomin", "-": "zoomout", _: "zoomout", Subtract: "zoomout", "0": "zoomreset" };
  document.addEventListener("keydown", function (ev) {
    if ((ev.ctrlKey || ev.metaKey) && ctrlKeys.indexOf(ev.key.toLowerCase()) >= 0) {
      ev.preventDefault();
      toApp({ type: "key", key: ev.key.toLowerCase() });
    } else if ((ev.ctrlKey || ev.metaKey) && zoomKeys[ev.key]) {
      ev.preventDefault();
      toApp({ type: "key", key: zoomKeys[ev.key] });
    } else if (ev.altKey && (ev.key === "ArrowLeft" || ev.key === "ArrowRight")) {
      ev.preventDefault();
      toApp({ type: "key", key: ev.key === "ArrowLeft" ? "back" : "forward" });
    } else if (ev.key === "Escape") {
      toApp({ type: "key", key: "escape" });
    }
  });
})();
