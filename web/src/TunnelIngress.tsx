import { CopyButton } from "./CopyButton";

// TunnelIngress is the entry for cloudflared's config, ready to copy, for the Internet level behind a tunnel with the
// certificate Code Factory makes. template is the server's (RemoteAccess.tunnelIngress), which only the Mac's console
// gets; the hostname and the port on the Mac go in as they are typed. saved: the level is on with them, so the
// certificate the entry names is there.
export function TunnelIngress({ template, hostname, port, saved }: { template: string; hostname: string; port: number; saved: boolean }) {
  const named = /^[A-Za-z0-9.-]+$/.test(hostname);
  const entry = template.replaceAll("{hostname}", () => hostname).replaceAll("{port}", () => String(port));
  return (
    <div role="group" aria-label="Tunnel config" className="tunnel-ingress">
      {!named ? (
        <p>Type the hostname to get the tunnel's config.</p>
      ) : (
        <>
          <p>
            <b>Tunnel config:</b> {!saved && "Save and confirm first, which makes the certificate. Then "}
            {saved ? "Put" : "put"} this under <code>ingress</code> in cloudflared's config, before the last rule, and restart the tunnel.
          </p>
          <pre>{entry}</pre>
          <div className="copy-row">
            <CopyButton text={entry} />
          </div>
        </>
      )}
    </div>
  );
}
