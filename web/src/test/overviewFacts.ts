// facts is the text of an Overview row's line of short facts, separators included.
export const facts = (row: HTMLElement): string | null | undefined => row.querySelector(".overview-facts")?.textContent;
