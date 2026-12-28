/** Detects active IME composition so Enter/Escape do not cut off Chinese input. */
export function isIMEComposing(e: {
  isComposing?: boolean;
  keyCode?: number;
  nativeEvent?: { isComposing?: boolean; keyCode?: number };
}): boolean {
  return Boolean(
    e.isComposing ||
      e.keyCode === 229 ||
      e.nativeEvent?.isComposing ||
      e.nativeEvent?.keyCode === 229
  );
}

/** Prevents premature form submission when pressing Enter during active IME composition. */
export function preventIMEFormSubmit(e: {
  key: string;
  isComposing?: boolean;
  keyCode?: number;
  nativeEvent?: { isComposing?: boolean; keyCode?: number };
  preventDefault: () => void;
}): void {
  if (e.key === "Enter" && isIMEComposing(e)) {
    e.preventDefault();
  }
}
