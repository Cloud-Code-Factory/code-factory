// Images pasted or dropped into a Claude window, or picked on a touch screen (LiveTerminal.tsx, TouchKeys.tsx).

// IMAGE_TYPES are the kinds Claude Code attaches, and the server takes (internal/server images.go).
export const IMAGE_TYPES = ["image/png", "image/jpeg", "image/gif", "image/webp"];

// NOT_AN_IMAGE is why a file of another kind isn't added.
export const NOT_AN_IMAGE = "only PNG, JPEG, GIF and WebP work";

export const isImage = (f: File) => IMAGE_TYPES.includes(f.type);

// filesPasted is the files a paste carries; none for a paste that is really text. A spreadsheet's cells or a document's
// words come with a picture of themselves, and then the text is what was meant; copied image files may come with their
// names as text, one a line, and then the images are. A drop has no such doubt: its files are what was dragged,
// whatever text comes with them (an image dragged from a web page brings its address).
export function filesPasted(data: DataTransfer | null): File[] {
  const files = [...(data?.files ?? [])];
  const text = data?.getData("text/plain").trim() ?? "";
  if (!text) return files;
  const named = text.split(/\r?\n|\r/).every((line) => files.some((f) => f.name === line.trim()));
  return named && files.some(isImage) ? files : [];
}

// pastedPath is what puts path in Claude's prompt as a paste, which Claude Code makes an attached image. Always a
// bracketed paste: typed key by key, it would stay text.
export function pastedPath(path: string): string {
  return `\x1b[200~${path}\x1b[201~`;
}
