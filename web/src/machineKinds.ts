import type { Machine } from "./api";

export type MachineKind = Machine["kind"];

// MACHINE_KINDS are the kinds of machine (who runs each), by the names the console gives them, in the order it lists them.
export const MACHINE_KINDS: { kind: MachineKind; name: string }[] = [
  { kind: "mac", name: "The Mac" },
  { kind: "my-workers", name: "My workers" },
  { kind: "cloud-workers", name: "Cloud workers" },
];
