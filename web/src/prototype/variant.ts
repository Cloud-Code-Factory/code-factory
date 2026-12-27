// PROTOTYPE, throwaway. Three placements of Needs you that never move the page, switchable with ?variant= on the
// console itself: A a line in the Tile/Cascade row, B a chip in the header, C a card over the windows. "today" is main's.
import { useSyncExternalStore } from "react";

export const VARIANTS = { today: "Today's banner", A: "Line in the Tile row", B: "Header chip", C: "Floating card" };
export type Variant = keyof typeof VARIANTS;

const read = (): Variant => {
  const v = new URLSearchParams(window.location.search).get("variant") ?? "";
  return v in VARIANTS ? (v as Variant) : "A";
};
const subs = new Set<() => void>();
export function setVariant(v: Variant) {
  const u = new URL(window.location.href);
  u.searchParams.set("variant", v);
  window.history.replaceState(window.history.state, "", u);
  subs.forEach((f) => f());
}
export const useVariant = () =>
  useSyncExternalStore((f) => (subs.add(f), () => void subs.delete(f)), read);
