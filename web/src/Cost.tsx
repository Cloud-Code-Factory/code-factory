// Cost is the small label beside something in Settings that says whether it is free or paid, never a price.
export function Cost({ children }: { children: string }) {
  return <span className="cost">{children}</span>;
}
