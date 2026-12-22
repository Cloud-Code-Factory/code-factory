import { useState } from "react";

// TunnelIngress is the entry for cloudflared's config, ready to copy, while the Internet level is on behind a tunnel with
// the certificate Code Factory makes. entry is the server's (RemoteAccess.tunnelIngress), which only the Mac's console
// gets.
export function TunnelIngress({ entry }: { entry: string }) {
  const [copied, setCopied] = useState<{ entry: string; ok: boolean } | null>(null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(entry);
      setCopied({ entry, ok: true });
    } catch {
      setCopied({ entry, ok: false });
    }
  };
  return (
    <div role="group" aria-label="Tunnel config" className="tunnel-ingress">
      <p>
        <b>Tunnel config:</b> for cloudflared, put this under <code>ingress</code> in its config, before the last rule, then
        restart the tunnel. It stays the same when the certificate is renewed.
      </p>
      <pre>{entry}</pre>
      <button type="button" onClick={copy}>
        Copy
      </button>{" "}
      {copied?.entry === entry && <span role="status">{copied.ok ? "Copied" : "Couldn't copy: select the text instead"}</span>}
    </div>
  );
}
