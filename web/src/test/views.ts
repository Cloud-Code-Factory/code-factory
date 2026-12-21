import { fireEvent, screen, within } from "@testing-library/react";

// The side panel's views: showView presses a rail button unless its view already shows, and returns the view.
export async function showView(name: "Repos" | "Terminals"): Promise<HTMLElement> {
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
