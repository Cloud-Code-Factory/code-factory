// Home's Copy button: puts the install command on the clipboard and says so, on the button and to a screen reader.
export const COPIED_MS = 2500;

export function copyButton(root: HTMLElement): void {
  const button = root.querySelector<HTMLElement>("button[data-copy]")!;
  const label = root.querySelector<HTMLElement>("[data-copy-label]")!;
  const status = root.querySelector<HTMLElement>("[role=status]")!;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function say(onButton: string, toScreenReader: string): void {
    label.textContent = onButton;
    status.textContent = toScreenReader;
  }

  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(button.dataset.copy!);
      say("Copied", "Install command copied");
    } catch {
      // The browser won't let the page write to the clipboard: select the command, for the visitor to copy.
      document.getSelection()?.selectAllChildren(root.querySelector("code")!);
      say("Press ⌘C", "The install command is selected. Press Command C to copy it.");
    }
    clearTimeout(timer);
    timer = setTimeout(() => say("Copy", ""), COPIED_MS);
  });
}
