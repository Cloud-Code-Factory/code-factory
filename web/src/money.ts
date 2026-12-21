// dollars is an amount in US cents as the console shows it: $12.34 (cloud workers' usage and spend cap).
export function dollars(cents: number): string {
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);
}
