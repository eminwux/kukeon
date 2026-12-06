/*
 * The billboard of the kukeon.io landing page (#1989).
 *
 * docs/site/index.md holds the billboard and every word on it, and
 * docs/site/assets/stylesheets/landing.css draws it. overrides/home.html loads
 * this file, and xterm.js before it, on the landing page only. This file adds
 * no words of its own: it reads the ads and the command from the page.
 *
 * It does two things, and the page is whole without either:
 * - It turns the face through the ads, as a tri-vision billboard does.
 *   Without it the face shows the first ad.
 * - It opens a terminal (xterm.js) on the face and types the install command
 *   into it. Without it, or without xterm.js, the command is plain text.
 *
 * Under `prefers-reduced-motion: reduce` nothing moves by itself: the ads
 * change only from the controls, with no turning, and the command is written
 * at once with a cursor that doesn't blink.
 */
(function () {
  "use strict";

  var board = document.querySelector(".kk-billboard");
  if (!board) {
    return;
  }

  var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  /* ---------------------------------------------------------------- Ads */

  var SLATS = 8; // landing.css: .kk-billboard__sheet is 800% wide
  var TURN = 260; // ms, one slat's quarter turn (landing.css)
  var STAGGER = 45; // ms between one slat and the next (landing.css)
  var EVERY = 6000; // ms each ad stays up

  function text(node) {
    return node.textContent.replace(/\s+/g, " ").trim();
  }

  function carousel() {
    var list = board.querySelector(".kk-billboard__ads");
    var controls = board.querySelector(".kk-billboard__controls");
    var ads = list ? Array.prototype.slice.call(list.children) : [];
    if (ads.length < 2 || !controls) {
      return;
    }

    var shown = 0;
    var turning = false;
    var paused = reduce;
    var keyboardInside = false;

    // The slats: eight strips, each holding the whole ad.
    var slot = document.createElement("div");
    slot.className = "kk-billboard__slot";
    slot.setAttribute("aria-hidden", "true");
    var sheets = [];
    for (var i = 0; i < SLATS; i++) {
      var slat = document.createElement("div");
      slat.className = "kk-billboard__slat";
      slat.style.setProperty("--kk-slat", String(i));
      var sheet = document.createElement("div");
      slat.appendChild(sheet);
      slot.appendChild(slat);
      sheets.push(sheet);
    }
    list.parentNode.insertBefore(slot, list);

    // One dot for each ad.
    var dotsBox = controls.querySelector(".kk-billboard__dots");
    var dots = ads.map(function (ad, index) {
      var dot = document.createElement("button");
      dot.type = "button";
      dot.className = "kk-billboard__dot";
      dot.setAttribute("aria-label", "Show billboard " + (index + 1) + " of " + ads.length + ": " + text(ad));
      dot.addEventListener("click", function () {
        show(index);
      });
      dotsBox.appendChild(dot);
      return dot;
    });

    function paint(index) {
      var ad = ads[index];
      shown = index;
      sheets.forEach(function (sheet) {
        sheet.className = "kk-billboard__sheet " + ad.className;
        sheet.innerHTML = ad.innerHTML;
      });
      board.setAttribute("data-face", ad.getAttribute("data-face") || "yellow");
      ads.forEach(function (other, at) {
        other.hidden = at !== index;
      });
      dots.forEach(function (dot, at) {
        dot.setAttribute("aria-current", at === index ? "true" : "false");
      });
    }

    function show(index) {
      var next = ((index % ads.length) + ads.length) % ads.length;
      if (next === shown || turning) {
        return;
      }
      if (reduce) {
        paint(next);
        return;
      }
      // Every slat turns edge-on, the ad and the paint change while none of
      // it shows, and the slats turn back.
      turning = true;
      slot.classList.add("is-turning");
      window.setTimeout(function () {
        paint(next);
        slot.classList.remove("is-turning");
        turning = false;
      }, TURN + (SLATS - 1) * STAGGER);
    }

    // A screen reader hears an ad change only while the ads are paused.
    function announce() {
      list.setAttribute("aria-live", paused ? "polite" : "off");
    }

    var toggle = controls.querySelector('[data-kk-do="toggle"]');

    function setPaused(value) {
      paused = value;
      board.classList.toggle("is-paused", paused);
      toggle.setAttribute("aria-label", paused ? "Play billboards" : "Pause billboards");
      announce();
    }

    controls.querySelector('[data-kk-do="prev"]').addEventListener("click", function () {
      show(shown - 1);
    });
    controls.querySelector('[data-kk-do="next"]').addEventListener("click", function () {
      show(shown + 1);
    });
    toggle.addEventListener("click", function () {
      setPaused(!paused);
      // Play resumes the turning even with keyboard focus still on the
      // toggle, as the APG carousel pattern asks: otherwise the button reads
      // "Pause billboards" while nothing moves until focus leaves.
      if (!paused) {
        keyboardInside = false;
      }
    });

    // The ads keep turning under a resting pointer: the billboard fills the
    // hero, so most pointers rest on it. They wait while a keyboard user is
    // inside it, and in a tab nobody is looking at.
    board.addEventListener("focusin", function (event) {
      try {
        keyboardInside = event.target.matches(":focus-visible");
      } catch (error) {
        keyboardInside = true;
      }
    });
    board.addEventListener("focusout", function () {
      keyboardInside = false;
    });

    list.setAttribute("aria-atomic", "true");
    board.classList.add("is-live");
    paint(0);
    controls.hidden = false;

    if (reduce) {
      // Nothing advances by itself, so there is nothing to pause or play.
      toggle.hidden = true;
      announce();
      return;
    }
    setPaused(false);
    window.setInterval(function () {
      if (!paused && !keyboardInside && !document.hidden) {
        show(shown + 1);
      }
    }, EVERY);
  }

  /* ----------------------------------------------------------- Terminal */

  var BLINKS = 4; // then the cursor stays lit
  var BLINK = 550; // ms, half of one blink

  function rgb(color) {
    // "#b1a6ff" -> "177;166;255", for an SGR true-colour sequence.
    var hex = /^#([0-9a-f]{6})$/i.exec(color.trim());
    if (!hex) {
      return null;
    }
    var value = parseInt(hex[1], 16);
    return [(value >> 16) & 255, (value >> 8) & 255, value & 255].join(";");
  }

  function terminal() {
    var screen = board.querySelector(".kk-billboard__screen");
    var host = board.querySelector(".kk-billboard__term");
    var code = screen && screen.querySelector(".kk-install__cmd");
    var copy = board.querySelector("[data-clipboard-text]");
    if (typeof window.Terminal !== "function" || !host || !code || !copy) {
      return;
    }
    var command = copy.getAttribute("data-clipboard-text");

    // The terminal takes its font and colours from the text it replaces, so
    // landing.css stays the one place that sets them.
    var codeStyle = window.getComputedStyle(code);
    var screenStyle = window.getComputedStyle(screen);
    var accent = rgb(window.getComputedStyle(board).getPropertyValue("--kk-accent"));

    var probe = document.createElement("span");
    probe.textContent = "MMMMMMMMMM";
    probe.style.cssText = "position:absolute;visibility:hidden;white-space:pre";
    probe.style.fontFamily = codeStyle.fontFamily;

    function fit() {
      var fontSize = parseFloat(window.getComputedStyle(code).fontSize) || 15;
      probe.style.fontSize = fontSize + "px";
      screen.appendChild(probe);
      var cell = probe.getBoundingClientRect().width / 10 || fontSize * 0.6;
      screen.removeChild(probe);
      var room = screen.clientWidth - parseFloat(screenStyle.paddingLeft) - parseFloat(screenStyle.paddingRight);
      var cols = Math.max(12, Math.floor(room / cell));
      // The prompt, the command and the cell the cursor ends on.
      var rows = Math.ceil((2 + command.length + 1) / cols);
      return { fontSize: fontSize, cols: cols, rows: rows };
    }

    var term;
    var size = fit();
    try {
      term = new window.Terminal({
        cols: size.cols,
        rows: size.rows,
        fontSize: size.fontSize,
        fontFamily: codeStyle.fontFamily,
        lineHeight: 1.3,
        scrollback: 0,
        disableStdin: true,
        cursorInactiveStyle: "none",
        theme: {
          background: screenStyle.backgroundColor,
          foreground: screenStyle.color,
        },
      });
      board.classList.add("is-typed");
      term.open(host);
    } catch (error) {
      board.classList.remove("is-typed");
      return;
    }

    // A picture of a terminal: nothing in it takes focus or the pointer.
    host.inert = true;
    if (term.textarea) {
      term.textarea.tabIndex = -1;
    }

    // xterm.js draws its cursor only once the terminal has had the focus, and
    // this one never does. So the cursor is a cell this script paints: a
    // space in reverse video, one cell after the last character typed.
    var prompt = accent ? "\x1b[38;2;" + accent + "m$\x1b[0m " : "$ ";
    var typed = reduce ? command.length : 0;
    var lit = true;

    function draw() {
      var at = 2 + typed; // the prompt is two cells
      var row = Math.floor(at / term.cols) + 1;
      var col = (at % term.cols) + 1;
      term.write(
        "\x1b[?25l\x1b[H\x1b[2J" +
          prompt +
          command.slice(0, typed) +
          "\x1b[" + row + ";" + col + "H" +
          (lit ? "\x1b[7m \x1b[0m" : " ")
      );
    }

    window.addEventListener("resize", function () {
      var next = fit();
      if (next.cols !== term.cols || next.rows !== term.rows || next.fontSize !== term.options.fontSize) {
        term.options.fontSize = next.fontSize;
        term.resize(next.cols, next.rows);
        draw();
      }
    });

    draw();
    if (reduce) {
      return;
    }

    function blink(left) {
      if (!left) {
        return;
      }
      window.setTimeout(function () {
        lit = false;
        draw();
        window.setTimeout(function () {
          lit = true;
          draw();
          blink(left - 1);
        }, BLINK);
      }, BLINK);
    }

    function type() {
      typed += 1;
      draw();
      if (typed === command.length) {
        blink(BLINKS);
        return;
      }
      // A beat after a space, as a hand pauses between words.
      window.setTimeout(type, command.charAt(typed - 1) === " " ? 120 : 40 + Math.random() * 50);
    }
    window.setTimeout(type, 700);
  }

  carousel();
  terminal();
})();
