import { useId, useLayoutEffect, useState, type RefObject } from "react";
import { Input } from "./ui.tsx";

// Read only on an explicit decision. Keep the value out of React state,
// forms, drafts and mutation variables. Clear even on failed validation.
export function takeValue(field: HTMLInputElement | null) {
  if (!field) return;
  const value = field.value;
  field.value = "";
  if (value && !/[\0\r\n]/.test(value) && new TextEncoder().encode(value).length <= 4096) return value;
  field.focus();
  field.setCustomValidity("Enter one line of 1 to 4096 bytes.");
  field.reportValidity();
}

export function PrivateInput({ input, label, focus = false }: {
  input: RefObject<HTMLInputElement | null>;
  label: string;
  focus?: boolean;
}) {
  const hint = useId();
  const [invalid, setInvalid] = useState(false);
  useLayoutEffect(() => {
    const node = input.current;
    const clear = () => { if (node) node.value = ""; };
    window.addEventListener("pagehide", clear);
    return () => {
      clear();
      window.removeEventListener("pagehide", clear);
    };
  }, [input]);
  return (
    <label className="flex min-w-0 flex-col gap-1.5 text-small">
      <span className="font-medium">{label}</span>
      <Input ref={input} type="password" autoComplete="off" autoCapitalize="none" spellCheck={false}
        data-autofocus={focus ? "" : undefined} aria-invalid={invalid} aria-describedby={invalid ? hint : undefined}
        onInvalid={(event) => { event.preventDefault(); setInvalid(true); }}
        onInput={(event) => { event.currentTarget.setCustomValidity(""); setInvalid(false); }}
        onPaste={(event) => {
          if (/[\0\r\n]/.test(event.clipboardData.getData("text"))) {
            event.preventDefault();
            event.currentTarget.value = "";
            setInvalid(true);
          }
        }} />
      {invalid ? <span id={hint} role="alert" className="text-bad">Enter one line of 1 to 4096 bytes.</span> : null}
    </label>
  );
}
