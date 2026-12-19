// On-screen keyboard for the kiosk sign-in and setup surfaces. It works with
// mouse and touch, never masks a control behind hover, leaves hardware
// keyboards alone, and types into the focused form field. The normal web
// login page does not include this panel or script.
(function () {
  "use strict";

  var panel = document.querySelector("[data-kiosk-keyboard-panel]");
  if (!panel) return;

  var form = document.querySelector("form[data-kiosk-form]") || panel.closest("form");
  var inputs = function () {
    if (!form) return [];
    return Array.prototype.slice.call(
      form.querySelectorAll(
        'input:not([type="hidden"]):not([type="submit"]):not([type="button"]):not([type="checkbox"]):not([type="radio"]):not([disabled]), textarea:not([disabled])'
      )
    );
  };

  var activeInput = null;
  var shift = false;
  var caps = false;
  var symbols = false;
  var hint = panel.querySelector("[data-kiosk-keyboard-hint]");

  function isTypingInput(element) {
    return Boolean(element && inputs().indexOf(element) !== -1);
  }

  function inputLabel(input) {
    if (!input) return "the selected field";
    var label = null;
    if (input.id) {
      label = document.querySelector('label[for="' + CSS.escape(input.id) + '"]');
    }
    if (!label && input.closest("label")) {
      label = input.closest("label");
    }
    var text = label ? label.textContent.trim() : "";
    if (!text) text = input.getAttribute("aria-label") || input.name || "field";
    return text.replace(/\s+/g, " ").trim();
  }

  function updateHint() {
    if (!hint) return;
    if (activeInput) {
      hint.textContent =
        "Typing into " + inputLabel(activeInput) + ". Tap a field, then use the keys. A hardware keyboard still works.";
    } else {
      hint.textContent = "Tap a field, then use the keys. A hardware keyboard still works.";
    }
  }

  function chooseInput() {
    var list = inputs();
    if (activeInput && list.indexOf(activeInput) !== -1) return activeInput;
    activeInput =
      list.find(function (input) {
        return input.type === "password" && !input.value;
      }) ||
      list.find(function (input) {
        return input.type === "password";
      }) ||
      list.find(function (input) {
        return !input.value;
      }) ||
      list[0] ||
      null;
    if (activeInput) activeInput.focus();
    updateHint();
    return activeInput;
  }

  function dispatchInput(input) {
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function insertText(text) {
    var input = chooseInput();
    if (!input) return;
    var start =
      typeof input.selectionStart === "number" ? input.selectionStart : input.value.length;
    var end = typeof input.selectionEnd === "number" ? input.selectionEnd : start;
    if (typeof input.setRangeText === "function") {
      input.setRangeText(text, start, end, "end");
    } else {
      input.value = input.value.slice(0, start) + text + input.value.slice(end);
    }
    dispatchInput(input);
  }

  function backspace() {
    var input = chooseInput();
    if (!input) return;
    var start =
      typeof input.selectionStart === "number" ? input.selectionStart : input.value.length;
    var end = typeof input.selectionEnd === "number" ? input.selectionEnd : start;
    if (start === end && start > 0) {
      start -= 1;
    }
    if (end > start) {
      if (typeof input.setRangeText === "function") {
        input.setRangeText("", start, end, "end");
      } else {
        input.value = input.value.slice(0, start) + input.value.slice(end);
      }
      dispatchInput(input);
    }
  }

  function focusNextInput() {
    var list = inputs();
    if (!list.length) return;
    var current = list.indexOf(document.activeElement);
    var next = current === -1 ? 0 : (current + 1) % list.length;
    activeInput = list[next];
    activeInput.focus();
    updateHint();
  }

  function submitForm() {
    var target = form || (activeInput && activeInput.form);
    if (!target) return;
    if (typeof target.requestSubmit === "function") {
      target.requestSubmit();
      return;
    }
    var submit = target.querySelector('button[type="submit"], input[type="submit"]');
    if (submit) submit.click();
  }

  function letterKeys() {
    return Array.prototype.slice.call(panel.querySelectorAll("[data-kiosk-key]")).filter(function (button) {
      var value = button.getAttribute("data-kiosk-key") || "";
      return value.length === 1 && value >= "a" && value <= "z";
    });
  }

  function refreshState() {
    var uppercase = caps !== shift;
    letterKeys().forEach(function (button) {
      var value = button.getAttribute("data-kiosk-key");
      button.textContent = uppercase ? value.toUpperCase() : value;
    });
    Array.prototype.forEach.call(panel.querySelectorAll('[data-kiosk-action="shift"]'), function (button) {
      button.setAttribute("aria-pressed", shift ? "true" : "false");
    });
    Array.prototype.forEach.call(panel.querySelectorAll('[data-kiosk-action="caps"]'), function (button) {
      button.setAttribute("aria-pressed", caps ? "true" : "false");
    });
    Array.prototype.forEach.call(panel.querySelectorAll("[data-kiosk-layer]"), function (layer) {
      var name = layer.getAttribute("data-kiosk-layer");
      layer.hidden = name !== (symbols ? "symbols" : "letters");
    });
    Array.prototype.forEach.call(panel.querySelectorAll('[data-kiosk-action="symbols"]'), function (button) {
      button.setAttribute("aria-pressed", symbols ? "true" : "false");
    });
    Array.prototype.forEach.call(panel.querySelectorAll('[data-kiosk-action="letters"]'), function (button) {
      button.setAttribute("aria-pressed", symbols ? "false" : "true");
    });
  }

  function press(button) {
    var action = button.getAttribute("data-kiosk-action");
    if (action) {
      switch (action) {
        case "shift":
          shift = !shift;
          refreshState();
          return;
        case "caps":
          caps = !caps;
          refreshState();
          return;
        case "symbols":
          symbols = true;
          refreshState();
          return;
        case "letters":
          symbols = false;
          refreshState();
          return;
        case "backspace":
          backspace();
          return;
        case "space":
          insertText(" ");
          return;
        case "tab":
          focusNextInput();
          return;
        case "enter":
          submitForm();
          return;
        default:
          return;
      }
    }
    var key = button.getAttribute("data-kiosk-key");
    if (key === null) return;
    if (key >= "a" && key <= "z") {
      var uppercase = caps !== shift;
      insertText(uppercase ? key.toUpperCase() : key);
      if (shift) {
        shift = false;
        refreshState();
      }
      return;
    }
    insertText(key);
  }

  panel.addEventListener("mousedown", function (event) {
    // Keep the caret and focus in the field while pressing an on-screen key.
    if (event.target.closest("[data-kiosk-key], [data-kiosk-action]")) {
      event.preventDefault();
    }
  });

  panel.addEventListener("click", function (event) {
    var button = event.target.closest("[data-kiosk-key], [data-kiosk-action]");
    if (!button) return;
    press(button);
  });

  document.addEventListener("focusin", function (event) {
    if (isTypingInput(event.target)) {
      activeInput = event.target;
      updateHint();
    }
  });

  refreshState();
  updateHint();
})();
