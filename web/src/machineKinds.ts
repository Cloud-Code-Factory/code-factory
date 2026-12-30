import type { Machine } from "./api";

export type MachineKind = Machine["kind"];

// MACHINE_KINDS are the kinds of machine (who runs each), by the names the console gives them, in the order it lists them.
// short is the name in a line that has no room (orderLine).
export const MACHINE_KINDS: { kind: MachineKind; name: string; short: string }[] = [
  { kind: "mac", name: "The Mac", short: "The Mac" },
  { kind: "my-workers", name: "My workers", short: "My workers" },
  { kind: "cloud-workers", name: "Cloud workers", short: "Cloud" },
];

export const kindNamed = (kind: MachineKind) => MACHINE_KINDS.find((k) => k.kind === kind)!;

// orderLine is an order of kinds as the card's button shows it: "My workers → Cloud → The Mac".
export const orderLine = (kinds: MachineKind[]) => kinds.map((k) => kindNamed(k).short).join(" → ");

// orderSaid is the same as a screen reader says it: "My workers, then Cloud workers, then The Mac".
export const orderSaid = (kinds: MachineKind[]) => kinds.map((k) => kindNamed(k).name).join(", then ");
