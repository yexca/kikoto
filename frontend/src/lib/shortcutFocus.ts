import type { FocusKind, ShortcutFocus } from "./shortcutClaim";

/*
 * The DOM side of shortcut keys: which input gave each element its focus,
 * and what kind of element holds it. `claimShortcutKey` decides from both.
 */

// Keys that move focus on purpose. Escape and Enter are not among them: a
// layer they close returns focus to its trigger, which keeps the origin of
// the press that opened the layer.
const navigationKeys = new Set([
  "Tab",
  "ArrowUp",
  "ArrowDown",
  "ArrowLeft",
  "ArrowRight",
  "Home",
  "End",
  "PageUp",
  "PageDown",
]);

const pointerFocused = new WeakSet<Element>();
let lastInputPointer = false;
let windowLeft = false;
let tracking = false;

/**
 * Starts recording, for every focused element, whether a pointer press or
 * the keyboard moved focus there. Focus that returns with the window keeps
 * the origin it had. Call once, before the app renders.
 */
export function trackFocusOrigin() {
  if (tracking || typeof window === "undefined") return;
  tracking = true;
  window.addEventListener(
    "pointerdown",
    () => {
      lastInputPointer = true;
      windowLeft = false;
    },
    true,
  );
  window.addEventListener(
    "keydown",
    (event) => {
      if (navigationKeys.has(event.key)) lastInputPointer = false;
      windowLeft = false;
    },
    true,
  );
  window.addEventListener("blur", (event) => {
    if (event.target === window) windowLeft = true;
  });
  window.addEventListener(
    "focusin",
    (event) => {
      if (!(event.target instanceof Element)) return;
      if (windowLeft) {
        windowLeft = false;
        return;
      }
      if (lastInputPointer) pointerFocused.add(event.target);
      else pointerFocused.delete(event.target);
    },
    true,
  );
}

const textSelector =
  "textarea, input:not([type=button],[type=submit],[type=reset],[type=checkbox],[type=radio],[type=range],[type=color],[type=file],[type=image]), [contenteditable=''], [contenteditable='true'], [role=textbox], [role=searchbox]";
const widgetSelector =
  "select, input[type=radio], input[type=range], [role=slider], [role=menuitem], [role=menuitemradio], [role=menuitemcheckbox], [role=option], [role=tab], [role=radio], [role=combobox], [role=listbox], [role=treeitem]";
const toggleSelector = "input[type=checkbox], [role=switch], [role=checkbox]";
const buttonSelector = "button, input, a[href], summary, [role=button], [role=link]";
const controlSelector = `${widgetSelector}, ${toggleSelector}, ${buttonSelector}`;

/** What kind of element `target` is, or belongs to, for shortcut keys. */
export function focusKind(target: EventTarget | null): FocusKind {
  if (!(target instanceof Element) || target === document.body || target === document.documentElement) return "none";
  if ((target instanceof HTMLElement && target.isContentEditable) || target.closest(textSelector)) return "text";
  const control = target.closest(controlSelector);
  if (!control) return "other";
  if (control.matches(widgetSelector)) return "widget";
  return control.matches(toggleSelector) ? "toggle" : "button";
}

/** The focus facts `claimShortcutKey` decides from, for a key event's target. */
export function shortcutFocus(target: EventTarget | null, layer: boolean): ShortcutFocus {
  return { focus: focusKind(target), pointerFocus: target instanceof Element && pointerFocused.has(target), layer };
}

/** Whether a key event is one a shortcut may answer: no Ctrl, Alt, or Meta, and no text composition. */
export function isShortcutKeyEvent(event: KeyboardEvent) {
  return !event.ctrlKey && !event.altKey && !event.metaKey && !event.isComposing && event.keyCode !== 229;
}
