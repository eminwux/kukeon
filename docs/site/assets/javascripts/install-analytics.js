(function () {
  "use strict";

  var installerURL = /(?:^|[\s"'=])https:\/\/kukeon\.io\/install\.sh(?=$|[\s"'|;&])/;

  // Material keeps gtag local and queues commands as Arguments objects.
  function gtag() {
    window.dataLayer.push(arguments);
  }

  // Queue the click before GitHub opens in another tab. Only GitHub knows
  // whether the visitor goes on to star the repository.
  function trackStarClick(event) {
    var link = event.target.closest("a[data-kk-github-star]");
    if (link && Array.isArray(window.dataLayer)) {
      gtag("event", "github_star_click", {
        repository: "eminwux/kukeon",
        link_url: link.href,
        cta_location: "hero"
      });
    }
  }
  document.addEventListener("click", trackStarClick, true);
  document.addEventListener("auxclick", function (event) {
    if (event.button === 1) {
      trackStarClick(event);
    }
  }, true);

  // Material creates code copy buttons at runtime. Read the same source
  // the button copies, and send only a fixed label to the analytics queue.
  document.addEventListener("click", function (event) {
    var button = event.target.closest("button[data-clipboard-text], button[data-clipboard-target]");
    if (!button || !Array.isArray(window.dataLayer)) {
      return;
    }

    var command = button.getAttribute("data-clipboard-text");
    if (command === null) {
      var target = document.querySelector(button.getAttribute("data-clipboard-target"));
      command = target && target.textContent;
    }
    if (!command || !installerURL.test(command)) {
      return;
    }

    var location = "docs";
    if (button.matches(".kk-install__copy")) {
      location = "hero";
    } else if (button.closest(".kk-start")) {
      location = "quick_start";
    }

    gtag("event", "copy_install_command", { location: location });
  }, true);
})();
