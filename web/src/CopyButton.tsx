import { useState } from "react";

// CopyButton copies text, and says beside it whether that worked, until text changes.
export function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState<{ text: string; ok: boolean } | null>(null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied({ text, ok: true });
    } catch {
      setCopied({ text, ok: false });
    }
  };
  return (
    <>
      <button type="button" onClick={copy}>
        Copy
      </button>
      {copied?.text === text && <span role="status">{copied.ok ? "Copied" : "Couldn't copy: select the text instead"}</span>}
    </>
  );
}
