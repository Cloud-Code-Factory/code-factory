// The Internet level's enroll and sign-in pages (internal/server passkeys.go): WebAuthn in the browser, its options
// and answers carried as JSON with base64url buffers.
(() => {
  const mode = document.body.dataset.mode;
  const status = document.getElementById("status");
  const button = document.getElementById("go");
  const say = (text) => { status.textContent = text; };

  const enc = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const dec = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));

  async function post(path, body) {
    const r = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: body ?? "{}" });
    const data = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(data.error || `HTTP ${r.status}`);
    return data;
  }

  function credentialJSON(c) {
    const r = c.response;
    const out = { id: c.id, rawId: enc(c.rawId), type: c.type, response: { clientDataJSON: enc(r.clientDataJSON) } };
    if (r.attestationObject) {
      out.response.attestationObject = enc(r.attestationObject);
      if (r.getTransports) out.response.transports = r.getTransports();
    }
    if (r.authenticatorData) {
      out.response.authenticatorData = enc(r.authenticatorData);
      out.response.signature = enc(r.signature);
      if (r.userHandle) out.response.userHandle = enc(r.userHandle);
    }
    return JSON.stringify(out);
  }

  async function enroll() {
    const code = window.location.hash.slice(1);
    if (!code) throw new Error("This link has no enrollment code: make a new one on the computer that runs code-factory.");
    const { ceremony, options } = await post("/api/passkey/enroll/begin", JSON.stringify({ code }));
    const pk = options.publicKey;
    pk.challenge = dec(pk.challenge);
    pk.user.id = dec(pk.user.id);
    for (const c of pk.excludeCredentials ?? []) c.id = dec(c.id);
    const cred = await navigator.credentials.create({ publicKey: pk });
    const { id } = await post(`/api/passkey/enroll/finish?ceremony=${encodeURIComponent(ceremony)}`, credentialJSON(cred));
    history.replaceState(null, "", window.location.pathname);
    button.hidden = true;
    // The ID on a line of its own: the Mac approves this passkey only when the ID it shows is this one.
    const line = (text) => { const p = document.createElement("p"); p.textContent = text; return p; };
    const idLine = document.createElement("p");
    const strong = document.createElement("strong");
    strong.className = "passkey-id";
    strong.textContent = id;
    idLine.append(strong);
    status.replaceChildren(
      line("Passkey made. Its ID:"),
      idLine,
      line("On the computer that runs code-factory, approve the passkey with this ID, and only when the IDs match: " +
        `in the menu bar's Passkeys, or with \`code-factory remote approve ${id}\`. Then sign in at /login.`));
  }

  async function login() {
    const { ceremony, options } = await post("/api/passkey/login/begin");
    const pk = options.publicKey;
    pk.challenge = dec(pk.challenge);
    const cred = await navigator.credentials.get({ publicKey: pk });
    await post(`/api/passkey/login/finish?ceremony=${encodeURIComponent(ceremony)}`, credentialJSON(cred));
    // Back to the route the device was sent here from (a push notification's job), carried in the fragment.
    const route = window.location.hash.startsWith("#/") ? window.location.hash : "";
    window.location.replace("/" + route);
  }

  button.addEventListener("click", () => {
    say("");
    button.disabled = true;
    (mode === "enroll" ? enroll() : login())
      .catch((err) => {
        const why = err instanceof Error ? err.message : String(err);
        // A sign-in that failed says what to do with a key that can't check who holds it.
        const hint = document.body.dataset.failed;
        say(mode === "login" && hint ? `${why} ${hint}` : why);
      })
      .finally(() => { button.disabled = false; });
  });
})();
