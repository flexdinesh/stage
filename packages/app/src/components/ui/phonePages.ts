import { createContext } from "react";

/** True inside the app shell, where a page off the tabs is a stacked sheet below 1024px. */
export const PhonePagesContext = createContext(false);
