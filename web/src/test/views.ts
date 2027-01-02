import { fireEvent, screen, within } from "@testing-library/react";

// The side panel's views: showView presses a rail button unless its view already shows, and returns the view.
export async function showView(name: "Overview" | "Repos" | "Terminals"): Promise<HTMLElement> {
  const rail = await screen.findByRole("navigation", { name: "Side panel views" });
  const button = within(rail).getByRole("button", { name });
  if (button.getAttribute("aria-pressed") !== "true") fireEvent.click(button);
  return screen.getByRole("region", { name });
}

// jobRows shows the Terminals view and returns every job's row in it, repo by repo, once there is one.
export async function jobRows(): Promise<HTMLElement[]> {
  const view = await showView("Terminals");
  const lists = await within(view).findAllByRole("list", { name: "Jobs" });
  return lists.flatMap((l) => [...l.children].filter((c): c is HTMLElement => c instanceof HTMLElement && c.tagName === "LI"));
}

// jobRow is the one job row whose text names the job.
export async function jobRow(name: string): Promise<HTMLElement> {
  const rows = (await jobRows()).filter((r) => r.textContent?.includes(name));
  if (rows.length !== 1) throw new Error(`${rows.length} job rows name ${name}`);
  return rows[0]!;
}

// needsYouChip is the header's Needs you chip, once something waits: while nothing does it is hidden, and has no name to find.
export const needsYouChip = (): Promise<HTMLElement> => screen.findByRole("button", { name: /^\d+ needs? you$/ });

// needsYouList opens the chip's list, unless it is open, and returns it.
export async function needsYouList(): Promise<HTMLElement> {
  const chip = await needsYouChip();
  if (chip.getAttribute("aria-expanded") !== "true") fireEvent.click(chip);
  return screen.getByRole("region", { name: "Needs you" });
}
