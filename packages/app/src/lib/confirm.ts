/**
 * A confirm written as one text ("Disconnect Codex? Tasks and history stay.") as a dialog's title and body. The leading
 * question is the title; text that does not open with one keeps `fallback` as its title and stays whole.
 */
export function confirmParts(text: string, fallback: string): { title: string; body: string } {
  const end = text.search(/\?(\s|$)/);
  const question = text.slice(0, end + 1);
  if (end < 0 || /[.!]\s/.test(question)) return { title: fallback, body: text };
  return { title: question, body: text.slice(end + 1).trim() };
}
