// Copying text, on every OS and browser.
//
// navigator.clipboard only exists in a "secure context": https, or localhost.
// Rackward is mostly opened as http://<LAN address>, where it's undefined, so
// there the old way is used: select a hidden text box and ask the browser to
// copy. That works over plain http on Windows, macOS, Linux, iOS and Android.

/** Put text on the clipboard. false: the browser refused, so ask the person to copy it by hand. */
export async function copyText(text: string): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      /* refused (permissions, an embedded view): try the old way */
    }
  }
  return legacyCopy(text);
}

function legacyCopy(text: string): boolean {
  const had = document.activeElement as HTMLElement | null;
  // Inside a modal dialog nothing outside it can take the focus.
  const host = had?.closest("dialog") ?? document.body;
  const selection = document.getSelection();
  const kept = selection && selection.rangeCount > 0 ? selection.getRangeAt(0) : null;

  const box = document.createElement("textarea");
  box.value = text;
  box.setAttribute("readonly", ""); // no on-screen keyboard on phones
  box.setAttribute("aria-hidden", "true");
  // Off to nowhere, but still rendered (hidden elements can't be copied from); 16px stops iOS zooming.
  box.style.cssText = "position:fixed;top:0;left:0;width:1px;height:1px;padding:0;border:0;opacity:0;font-size:16px";
  host.appendChild(box);

  // Hand the clipboard the exact text, whatever the browser would take from the selection.
  const give = (e: ClipboardEvent) => {
    e.clipboardData?.setData("text/plain", text);
    e.preventDefault();
  };

  let ok = false;
  try {
    box.focus({ preventScroll: true });
    box.select();
    box.setSelectionRange(0, text.length); // iOS ignores select()
    document.addEventListener("copy", give);
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  } finally {
    document.removeEventListener("copy", give);
    box.remove();
    if (selection) {
      selection.removeAllRanges();
      if (kept) selection.addRange(kept);
    }
    had?.focus?.({ preventScroll: true });
  }
  return ok;
}

/** Select an element's text, so Ctrl+C / ⌘C copies it when the browser won't let a button do it. */
export function selectText(el: Element) {
  const selection = document.getSelection();
  if (!selection) return;
  const range = document.createRange();
  range.selectNodeContents(el);
  selection.removeAllRanges();
  selection.addRange(range);
}

/** The copy shortcut on this computer. */
export const copyKeys = /^(Mac|iP)/.test(navigator.platform) ? "⌘C" : "Ctrl+C"; // MacIntel and Apple's handhelds
