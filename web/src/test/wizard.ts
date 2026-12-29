import { fireEvent, waitFor, within } from "@testing-library/react";
import { expect } from "vitest";

// clickFinish clicks the setup wizard's Finish setup, which waits until the page knows what is suggested for the Mac.
export async function clickFinish(wizard: HTMLElement) {
  const finish = within(wizard).getByRole("button", { name: "Finish setup" });
  await waitFor(() => expect(finish).toBeEnabled());
  fireEvent.click(finish);
}

// typeFolder gives the setup wizard's first repo by a folder the user has already, which is ticked first.
export function typeFolder(wizard: HTMLElement, folder: string) {
  const own = within(wizard).getByRole("checkbox", { name: "Use a folder I already have" });
  if (!(own as HTMLInputElement).checked) fireEvent.click(own);
  fireEvent.change(within(wizard).getByLabelText("Folder"), { target: { value: folder } });
}

// typeName gives the setup wizard's first repo by its GitHub name.
export function typeName(wizard: HTMLElement, name: string) {
  fireEvent.change(within(wizard).getByLabelText("GitHub name"), { target: { value: name } });
}
