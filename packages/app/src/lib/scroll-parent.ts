/** Nearest ancestor that scrolls vertically (a drawer body), else the document. */
export function scrollParent(node: HTMLElement): Element | null {
  for (let p = node.parentElement; p !== null; p = p.parentElement) {
    const { overflowY } = getComputedStyle(p);
    if ((overflowY === "auto" || overflowY === "scroll") && p.scrollHeight > p.clientHeight) return p;
  }
  return document.scrollingElement;
}
