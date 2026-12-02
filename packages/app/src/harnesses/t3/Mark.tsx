// T3 Code's mark: the "T3" app tile (t3code assets/prod/logo.svg, MIT), squared to Stage's grid. Black tile with white
// letters on light backgrounds; flipped to a white tile with black letters on dark ones.
import { ThemedMark } from "../mark.tsx";
import type { MarkProps } from "../types.ts";

const LETTERS =
  "M33.45 93V47.56H15.53V37H64.33V47.56H46.41V93H33.45ZM86.73 93.96C82.83 93.96 78.97 93.45 75.13 92.44C71.29 91.37 68.03 89.88 65.37 87.96L70.41 78.04C72.54 79.59 75.02 80.81 77.85 81.72C80.67 82.63 83.53 83.08 86.41 83.08C89.66 83.08 92.22 82.44 94.09 81.16C95.95 79.88 96.89 78.12 96.89 75.88C96.89 73.75 96.06 72.07 94.41 70.84C92.75 69.61 90.09 69 86.41 69H80.49V60.44L96.09 42.76L97.53 47.4H68.17V37H107.37V45.4L91.85 63.08L85.29 59.32H89.05C95.93 59.32 101.13 60.87 104.65 63.96C108.17 67.05 109.93 71.03 109.93 75.88C109.93 79.03 109.1 81.99 107.45 84.76C105.79 87.48 103.26 89.69 99.85 91.4C96.43 93.11 92.06 93.96 86.73 93.96Z";

function tile(ground: string, ink: string) {
  return (
    <>
      <rect width={128} height={128} fill={ground} />
      <path d={LETTERS} fill={ink} />
    </>
  );
}

export function T3Mark({ size }: MarkProps) {
  return <ThemedMark size={size} viewBox="0 0 128 128" light={tile("#000000", "#ffffff")} dark={tile("#ffffff", "#000000")} />;
}
