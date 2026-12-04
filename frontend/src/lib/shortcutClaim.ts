/**
 * Who takes a shortcut key: the focused element or the surface's shortcut.
 *
 * A control keeps its keys only while it has keyboard focus, which its focus
 * ring shows. Focus that a pointer press left on a control never keeps a
 * shortcut key: the surface takes the key before the control sees it and
 * moves focus back to the surface.
 */

/** What holds focus, as far as shortcut keys are concerned. */
export type FocusKind =
  /** Nothing: the page body. */
  | "none"
  /** A focusable element that is not a control, such as a region or a stage. */
  | "other"
  /** A text field, which keeps every key. */
  | "text"
  /** A button or link, which uses Space. */
  | "button"
  /** A checkbox or switch, which uses Space. */
  | "toggle"
  /** A slider, tab, radio, option, select, or menu item, which uses Space, the arrows, and typed letters. */
  | "widget";

/** The keys a control may use for itself. */
export type ShortcutKeyClass = "space" | "arrow" | "other";

export type ShortcutFocus = {
  focus: FocusKind;
  /** The focused element got its focus from a pointer press. */
  pointerFocus: boolean;
  /** Focus is inside a layer that owns its keys, such as a modal dialog or a menu. */
  layer: boolean;
};

/**
 * The surface takes the key. With `intercept` it takes it before the focused
 * control sees it, and moves focus off that control.
 */
export type ShortcutClaim = { intercept: boolean };

/** How {@link claimShortcutKey} classes a `KeyboardEvent.key`. */
export function shortcutKeyClass(key: string): ShortcutKeyClass {
  if (key === " ") return "space";
  if (key === "ArrowLeft" || key === "ArrowRight" || key === "ArrowUp" || key === "ArrowDown") return "arrow";
  return "other";
}

function controlKeeps(focus: FocusKind, key: ShortcutKeyClass) {
  if (focus === "button" || focus === "toggle") return key === "space";
  return focus === "widget";
}

function isControl(focus: FocusKind) {
  return focus === "button" || focus === "toggle" || focus === "widget";
}

/**
 * Whether a surface's shortcut takes a key it maps to an action, or leaves
 * it to the focused element: null for a text field, a layer, or a control
 * that uses the key and got its focus from the keyboard.
 */
export function claimShortcutKey(key: ShortcutKeyClass, context: ShortcutFocus): ShortcutClaim | null {
  if (context.focus === "text" || context.layer) return null;
  if (!isControl(context.focus)) return { intercept: false };
  if (context.pointerFocus) return { intercept: true };
  return controlKeeps(context.focus, key) ? null : { intercept: false };
}
