// dollars is an amount in US cents as the console shows it: $12.34 (cloud workers' usage and spend cap).
export function dollars(cents: number): string {
  return new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);
}

// thisMonth is a usage this month, in US cents: $18.40 this month.
export const thisMonth = (cents: number): string => `${dollars(cents)} this month`;
