import type { KeyboardEvent as ReactKeyboardEvent } from "react";

/**
 * Whether an input method is handling the key, as when Enter picks a candidate. Safari ends the composition before
 * that Enter arrives, so only its key code of 229 still says so.
 */
export function isImeKey(event: ReactKeyboardEvent) {
  return event.nativeEvent.isComposing || event.keyCode === 229;
}

/** Enter pressed on its own; a field that acts on Enter checks this and not the key's name. */
export function isEnterKey(event: ReactKeyboardEvent) {
  return event.key === "Enter" && !isImeKey(event);
}

export function dismissKeyboardOnEnter(event: ReactKeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) {
  if (!isEnterKey(event)) return;
  event.preventDefault();
  event.currentTarget.blur();
}
