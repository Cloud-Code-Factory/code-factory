// SlowMac is the console's one banner while the Mac is slow (the state's macSlow). remote: this page is on another
// device, whose reader mustn't take "this Mac" for it.
export function SlowMac({ remote }: { remote: boolean }) {
  return (
    <p role="status" className="slow-mac">
      {remote ? "The Mac" : "This Mac"} is slow. Running jobs carry on.
    </p>
  );
}
