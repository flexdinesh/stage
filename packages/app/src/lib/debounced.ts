import { useEffect, useState } from "react";

/** `value` once it has stayed the same for `ms`. */
export function useDebounced<T extends string | null>(value: T, ms: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return debounced;
}
