/** Rows per page of a paged task or tree list. */
export const PAGE_SIZE = 50;

/** Every loaded page's rows in order; a row seen on an earlier page is kept there (it moved while pages loaded). */
export function pageRows<T extends { id: number }>(pages: readonly (readonly T[])[]): T[] {
  const seen = new Set<number>();
  const out: T[] = [];
  for (const page of pages) {
    for (const row of page) {
      if (seen.has(row.id)) continue;
      seen.add(row.id);
      out.push(row);
    }
  }
  return out;
}

/** Panel meta for a paged list: "50 of 669" while rows remain unloaded, else the count. */
export function pageCount(loaded: number, total: number): string {
  return loaded < total ? `${loaded} of ${total}` : String(loaded);
}
