package gouri

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/choism4/gouri/pkg/ipc"
)

// VerifyCommandName is the internal IPC command invoked by the injected
// `gouri verify` probe script once the page finishes loading and checks DOM/media health.
const VerifyCommandName = "__gouri_verify_report"

// VerifyReport is the structured payload sent from the WebView to the Go runtime
// during `gouri verify` autonomous self-verification.
type VerifyReport struct {
	OK            bool     `json:"ok"`
	URL           string   `json:"url"`
	DOMTitle      string   `json:"domTitle"`
	ReadyState    string   `json:"readyState"`
	JSErrors      []string `json:"jsErrors,omitempty"`
	ConsoleErrors []string `json:"consoleErrors,omitempty"`
	BrokenImages  []string `json:"brokenImages,omitempty"`
	BrokenMedia   []string `json:"brokenMedia,omitempty"`
	ImagesChecked int      `json:"imagesChecked"`
	MediaChecked  int      `json:"mediaChecked"`
	ElapsedMs     float64  `json:"elapsedMs"`
}

func (a *App) registerVerifyHandler() {
	ipc.HandleValue(a.router, VerifyCommandName, func(_ context.Context, rep VerifyReport) map[string]any {
		passed := rep.OK &&
			len(rep.JSErrors) == 0 &&
			len(rep.BrokenImages) == 0 &&
			len(rep.BrokenMedia) == 0

		eventName := "verify.pass"
		var reasons []string
		if len(rep.JSErrors) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d uncaught JS error(s)", len(rep.JSErrors)))
		}
		if len(rep.BrokenImages) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d broken <img> element(s)", len(rep.BrokenImages)))
		}
		if len(rep.BrokenMedia) > 0 {
			reasons = append(reasons, fmt.Sprintf("%d broken <video>/<audio> element(s)", len(rep.BrokenMedia)))
		}
		if !rep.OK && len(reasons) == 0 {
			reasons = append(reasons, "frontend reported ok=false")
		}
		if !passed {
			eventName = "verify.fail"
		}

		out := map[string]any{
			"event":         eventName,
			"ok":            passed,
			"url":           rep.URL,
			"domTitle":      rep.DOMTitle,
			"readyState":    rep.ReadyState,
			"imagesChecked": rep.ImagesChecked,
			"mediaChecked":  rep.MediaChecked,
			"elapsedMs":     rep.ElapsedMs,
		}
		if len(rep.JSErrors) > 0 {
			out["jsErrors"] = rep.JSErrors
		}
		if len(rep.ConsoleErrors) > 0 {
			out["consoleErrors"] = rep.ConsoleErrors
		}
		if len(rep.BrokenImages) > 0 {
			out["brokenImages"] = rep.BrokenImages
		}
		if len(rep.BrokenMedia) > 0 {
			out["brokenMedia"] = rep.BrokenMedia
		}
		if len(reasons) > 0 {
			out["reason"] = strings.Join(reasons, "; ")
		}

		a.verifyOnce.Do(func() {
			a.verifyPass.Store(passed)
			if !passed {
				a.verifyErr = strings.Join(reasons, "; ")
			}
			a.verifyDone.Store(true)
			fmt.Fprintln(os.Stderr, marshalJSONLine(out))
			a.Quit()
		})

		return map[string]any{"recorded": true, "passed": passed}
	})
}

func verifyInitScript() string {
	return `(function () {
  "use strict";
  if (window.__GOURI_VERIFY_INSTALLED__) return;
  window.__GOURI_VERIFY_INSTALLED__ = true;

  var started = (typeof performance !== "undefined" && performance.now) ? performance.now() : Date.now();
  var jsErrors = [];
  var consoleErrors = [];

  window.addEventListener("error", function (ev) {
    var msg = (ev && ev.message) ? String(ev.message) : "uncaught error";
    jsErrors.push(msg);
  });
  window.addEventListener("unhandledrejection", function (ev) {
    var reason = ev && ev.reason ? (ev.reason.message || String(ev.reason)) : "unhandled rejection";
    jsErrors.push("unhandledrejection: " + reason);
  });

  if (typeof console !== "undefined" && typeof console.error === "function") {
    var origErr = console.error;
    console.error = function () {
      try {
        var parts = [];
        for (var i = 0; i < arguments.length; i++) parts.push(String(arguments[i]));
        consoleErrors.push(parts.join(" "));
      } catch (_) {}
      return origErr.apply(this, arguments);
    };
  }

  function collectAndSend() {
    var imgs = document.querySelectorAll("img");
    var brokenImages = [];
    for (var i = 0; i < imgs.length; i++) {
      var img = imgs[i];
      if (!img.complete || img.naturalWidth === 0) {
        brokenImages.push(img.getAttribute("src") || ("img#" + i));
      }
    }
    var media = document.querySelectorAll("video, audio");
    var brokenMedia = [];
    for (var j = 0; j < media.length; j++) {
      var el = media[j];
      if (el.error || (el.getAttribute("src") && el.readyState < 2)) {
        brokenMedia.push(el.getAttribute("src") || (el.tagName.toLowerCase() + "#" + j));
      }
    }
    var now = (typeof performance !== "undefined" && performance.now) ? performance.now() : Date.now();
    var report = {
      ok: jsErrors.length === 0 && brokenImages.length === 0 && brokenMedia.length === 0,
      url: String(window.location && window.location.href || ""),
      domTitle: String(document.title || ""),
      readyState: String(document.readyState || ""),
      jsErrors: jsErrors,
      consoleErrors: consoleErrors,
      brokenImages: brokenImages,
      brokenMedia: brokenMedia,
      imagesChecked: imgs.length,
      mediaChecked: media.length,
      elapsedMs: Math.round((now - started) * 100) / 100
    };
    if (window.__GOURI_INVOKE__) {
      window.__GOURI_INVOKE__("` + VerifyCommandName + `", report).catch(function () {});
    }
  }

  function schedule() {
    setTimeout(collectAndSend, 150);
  }
  if (document.readyState === "complete") {
    schedule();
  } else {
    window.addEventListener("load", schedule, { once: true });
  }
})();`
}
