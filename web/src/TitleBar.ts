import { createContext } from "react";

// TitleBar is where in its window's title bar (WindowFrame) a terminal puts its own button, or null outside a window.
// The terminal alone knows its connection, so it draws the button there itself (LiveTerminal.tsx).
export const TitleBar = createContext<HTMLElement | null>(null);
