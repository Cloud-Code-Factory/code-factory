// SlowMac is the console's one banner while the Mac is slow (the state's macSlow). remote: this page is on another
// device, whose reader mustn't take "this Mac" for it. auto: Auto would start jobs on the Mac, were it not slow.
export function SlowMac({ remote, auto }: { remote: boolean; auto: boolean }) {
  return (
    <p role="status" className="slow-mac">
      {remote ? "The Mac" : "This Mac"} is slow. Running jobs carry on; Code Factory checks them less often.
      {auto && ` Auto starts nothing new ${remote ? "there" : "here"}.`}
    </p>
  );
}
