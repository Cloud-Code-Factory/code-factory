// What the page keeps outside its components, such as which sections are open and the All / Mine switches: notify redraws
// every component that reads any of it with useSyncExternalStore(subscribe, …).
const listeners = new Set<() => void>();

export function subscribe(changed: () => void): () => void {
  listeners.add(changed);
  return () => listeners.delete(changed);
}

export function notify() {
  for (const changed of [...listeners]) changed();
}
