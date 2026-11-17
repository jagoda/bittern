// Layout assertions for one loaded page. ADR 0025 makes page-level horizontal
// overflow a failure, a control outside the viewport a failure, and a control
// below the provisional touch-size floor a failure or a warning.
//
// Controls are scrolled to the middle of the viewport before measuring, so a
// control that needs an ordinary vertical scroll is not treated as unreachable.
// A control that cannot be brought fully into view, or whose centre is covered
// by another element, is a failure.

const CONTROL_SELECTOR = [
  "a[href]",
  "button",
  "input:not([type='hidden'])",
  "select",
  "textarea",
  "[tabindex]:not([tabindex='-1'])",
  "[contenteditable='true']",
  "[contenteditable='']",
].join(", ");

const MINIMUM_SIZE = 24;
const WARNING_SIZE = 44;

async function inspectControls(page) {
  return page.evaluate(
    ({ selector }) => {
      const describe = (element) => {
        const tag = element.tagName.toLowerCase();
        const id = element.id ? `#${element.id}` : "";
        const name = element.getAttribute("name");
        const namePart = name ? `[name='${name}']` : "";
        const label =
          (element.getAttribute("aria-label") || element.innerText || element.value || "")
            .trim()
            .replace(/\s+/g, " ")
            .slice(0, 48);
        return `${tag}${id}${namePart}${label ? ` "${label}"` : ""}`;
      };
      const viewportWidth = window.innerWidth;
      const viewportHeight = window.innerHeight;
      const scrollWidth = document.documentElement.scrollWidth;
      const controls = [];
      for (const element of document.querySelectorAll(selector)) {
        if (element.disabled || element.closest("[inert]")) {
          continue;
        }
        const style = getComputedStyle(element);
        if (
          style.display === "none" ||
          style.visibility === "hidden" ||
          style.visibility === "collapse" ||
          element.getClientRects().length === 0
        ) {
          continue;
        }

        const inside = (rect) =>
          rect.left >= -1 &&
          rect.top >= -1 &&
          rect.right <= viewportWidth + 1 &&
          rect.bottom <= viewportHeight + 1;

        element.scrollIntoView({
          block: "center",
          inline: "center",
          behavior: "instant",
        });
        let rect = element.getBoundingClientRect();
        const initiallyInside = inside(rect);

        let focusable = true;
        try {
          element.focus({ preventScroll: true });
          focusable = document.activeElement === element;
        } catch {
          focusable = false;
        }
        // A skip link is deliberately off-screen until it receives focus. Use
        // its focused box when focus brings it into view; an off-screen control
        // that does not appear on focus still fails below.
        const focusedRect = element.getBoundingClientRect();
        if (!initiallyInside && inside(focusedRect)) {
          rect = focusedRect;
        }
        const centreX = rect.left + rect.width / 2;
        const centreY = rect.top + rect.height / 2;
        const topmost = document.elementFromPoint(centreX, centreY);

        controls.push({
          description: describe(element),
          width: rect.width,
          height: rect.height,
          left: rect.left,
          top: rect.top,
          right: rect.right,
          bottom: rect.bottom,
          inside: inside(rect),
          topmost: topmost === element || element.contains(topmost),
          topmostDescription: topmost ? describe(topmost) : "nothing",
          focusable,
        });
        if (document.activeElement === element) {
          element.blur();
        }
      }
      window.scrollTo({ top: 0, left: 0, behavior: "instant" });
      return {
        scrollWidth,
        viewportWidth,
        viewportHeight,
        controls,
      };
    },
    { selector: CONTROL_SELECTOR },
  );
}

export async function checkLayout(page) {
  const layout = await inspectControls(page);
  const failures = [];
  const warnings = [];

  if (layout.scrollWidth > layout.viewportWidth + 1) {
    failures.push(
      `page scrollWidth ${layout.scrollWidth} exceeds viewport width ` +
        `${layout.viewportWidth} by ${layout.scrollWidth - layout.viewportWidth}px`,
    );
  }

  for (const control of layout.controls) {
    const size = `${Math.round(control.width)}x${Math.round(control.height)}`;
    if (!control.inside) {
      failures.push(
        `${control.description} is outside the viewport after scrolling to it ` +
          `(box ${Math.round(control.left)},${Math.round(control.top)} to ` +
          `${Math.round(control.right)},${Math.round(control.bottom)} in ` +
          `${layout.viewportWidth}x${layout.viewportHeight})`,
      );
    }
    if (!control.topmost) {
      failures.push(
        `${control.description} centre is covered by ${control.topmostDescription}`,
      );
    }
    if (!control.focusable) {
      failures.push(`${control.description} cannot be focused`);
    }
    if (control.width < MINIMUM_SIZE || control.height < MINIMUM_SIZE) {
      failures.push(
        `${control.description} is ${size}, below the ${MINIMUM_SIZE}x${MINIMUM_SIZE} minimum`,
      );
    } else if (control.width < WARNING_SIZE || control.height < WARNING_SIZE) {
      warnings.push(
        `${control.description} is ${size}, below the ${WARNING_SIZE}x${WARNING_SIZE} warning`,
      );
    }
  }

  return { failures, warnings, controlCount: layout.controls.length };
}
