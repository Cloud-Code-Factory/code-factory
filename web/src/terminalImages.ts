// Images pasted or dropped into a Claude window, or picked on a touch screen (LiveTerminal.tsx, TouchKeys.tsx).

// IMAGE_TYPES are the kinds Claude Code attaches, and the server takes (internal/server images.go).
export const IMAGE_TYPES = ["image/png", "image/jpeg", "image/gif", "image/webp"];

// imagesIn is the images a paste or a drop carries; none for a paste that is really text. A spreadsheet's cells or a
// document's words come with a picture of themselves, and then the text is what was meant; a copied image file may
// come with its own name as text, and then the image is.
export function imagesIn(data: DataTransfer | null): File[] {
  const images = [...(data?.files ?? [])].filter((f) => IMAGE_TYPES.includes(f.type));
  const text = data?.getData("text/plain").trim() ?? "";
  return text && !images.some((f) => f.name === text) ? [] : images;
}

// pastedPath is what puts path in Claude's prompt as a paste, which Claude Code makes an attached image. Always a
// bracketed paste: typed key by key, it would stay text.
export function pastedPath(path: string): string {
  return `\x1b[200~${path}\x1b[201~`;
}
