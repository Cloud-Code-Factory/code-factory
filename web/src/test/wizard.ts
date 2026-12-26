import { fireEvent, waitFor, within } from "@testing-library/react";
import { expect } from "vitest";

// clickFinish clicks the setup wizard's Finish setup, which waits until the page knows what is suggested for the Mac.
export async function clickFinish(wizard: HTMLElement) {
  const finish = within(wizard).getByRole("button", { name: "Finish setup" });
  await waitFor(() => expect(finish).toBeEnabled());
  fireEvent.click(finish);
}
