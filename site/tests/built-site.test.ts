// The built site, as a visitor gets it: these read the HTML `astro build` wrote to dist/ (make test-site builds first).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const INSTALL = "brew install --cask cloud-code-factory/tap/code-factory";

function page(path: string): Document {
  const file = join(import.meta.dirname, "../dist", path);
  if (!existsSync(file)) throw new Error(`dist/${path} is missing: run astro build first`);
  return new DOMParser().parseFromString(readFileSync(file, "utf8"), "text/html");
}

// The site's icons: the console's 🤖 as an SVG, with an .ico and an apple-touch-icon for clients that can't use an SVG.
describe("Icons", () => {
  const dist = (href: string) => join(import.meta.dirname, "../dist", href);
  const PNG = "89504e470d0a1a0a";

  it.each(["index.html", "docs/install/index.html", "404.html"])("links the three icons on %s, each in the build output", (path) => {
    const links = [...page(path).head.querySelectorAll('link[rel~="icon"], link[rel="apple-touch-icon"]')];
    const hrefs = links.map((link) => link.getAttribute("href")!);
    expect([...hrefs].sort()).toEqual(["/apple-touch-icon.png", "/favicon.ico", "/favicon.svg"]);
    for (const href of hrefs) expect(existsSync(dist(href)), href).toBe(true);
  });

  it("draws the 🤖 in the SVG", () => {
    expect(readFileSync(dist("/favicon.svg"), "utf8")).toContain("🤖");
  });

  // Seen in Chrome: it takes the .ico over the SVG when the link's sizes are "16x16 32x32", "any" or left out.
  it("gives the .ico link the one size that keeps Chrome on the SVG", () => {
    expect(page("index.html").head.querySelector('link[href="/favicon.ico"]')?.getAttribute("sizes")).toBe("32x32");
  });

  it("ships a real .ico holding 16x16 and 32x32 images", () => {
    const ico = readFileSync(dist("/favicon.ico"));
    expect([ico.readUInt16LE(0), ico.readUInt16LE(2)]).toEqual([0, 1]); // reserved, then type 1: an icon
    const images = Array.from({ length: ico.readUInt16LE(4) }, (_, i) => {
      const entry = 6 + 16 * i;
      const [size, offset] = [ico.readUInt32LE(entry + 8), ico.readUInt32LE(entry + 12)];
      const png = ico.subarray(offset, offset + size);
      expect(png.length).toBe(size);
      expect(png.toString("hex", 0, 8)).toBe(PNG);
      // The directory's size and the image's own agree.
      expect([ico[entry], ico[entry + 1]]).toEqual([png.readUInt32BE(16), png.readUInt32BE(20)]);
      return `${ico[entry]}x${ico[entry + 1]}`;
    });
    expect(images).toEqual(["16x16", "32x32"]);
  });

  it("ships a 180x180 PNG with no transparency as the apple-touch-icon", () => {
    const png = readFileSync(dist("/apple-touch-icon.png"));
    expect(png.toString("hex", 0, 8)).toBe(PNG);
    expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([180, 180]);
    expect(png[25]).toBe(2); // colour type 2: RGB, no alpha channel (iOS fills transparency with black)
  });
});

describe("Overview", () => {
  const overview = () => page("docs/index.html");

  it("exists at /docs/, under its own title", () => {
    expect(overview().querySelector("h1")?.textContent).toContain("Overview");
  });

  it("explains the queue, a job, a session, the merge gate and a worker, each linked to its page", () => {
    const ideas = [...overview().querySelectorAll("main li")].filter((li) => li.querySelector("strong"));
    expect(ideas.map((li) => [li.querySelector("strong")!.textContent, li.querySelector("a")?.getAttribute("href")])).toEqual([
      ["queue", "/docs/concepts/queue/"],
      ["job", "/docs/concepts/jobs/"],
      ["session", "/docs/concepts/jobs/#sessions"],
      ["merge gate", "/docs/concepts/merging/#the-merge-gate"],
      ["worker", "/docs/workers/"],
    ]);
  });

  it("shows the busy console, from the built site", () => {
    const src = overview().querySelector("main img")!.getAttribute("src")!;
    expect(src).toMatch(/console-busy\..*\.(png|webp|avif)$/);
    expect(existsSync(join(import.meta.dirname, "../dist", src))).toBe(true);
  });

  it("links every other docs page from its text", () => {
    const links = [...overview().querySelectorAll(".sl-markdown-content a[href]")].map((a) => a.getAttribute("href")!.replace(/#.*/, ""));
    for (const url of ORDER.slice(1)) expect(links).toContain(url);
  });
});

describe("Install", () => {
  it("exists at /docs/install/", () => {
    expect(page("docs/install/index.html").querySelector("h1")?.textContent).toContain("Install");
  });

  it("shows the exact install command, with a button that copies it", () => {
    const install = page("docs/install/index.html");
    expect(install.body.textContent).toContain(INSTALL);
    const copy = [...install.querySelectorAll("button[data-code]")].map((b) => b.getAttribute("data-code"));
    expect(copy).toContain(INSTALL);
  });

  it("is linked from Home", () => {
    expect(page("index.html").querySelector('main a[href="/docs/install/"]')).not.toBeNull();
  });

  it("has a latest-version label, empty and hidden until the browser reads the tap's latest release", () => {
    const label = page("docs/install/index.html").querySelector<HTMLElement>("main [data-latest-version]");
    expect(label).not.toBeNull();
    expect(label!.hidden).toBe(true);
    expect(label!.textContent).toBe("");
  });

  it("never puts a version in the install command", () => {
    const commands = [...page("docs/install/index.html").querySelectorAll("pre")].map((p) => p.textContent ?? "");
    const install = commands.filter((c) => c.includes("brew install"));
    expect(install.length).toBeGreaterThan(0);
    for (const c of install) expect(c).not.toMatch(/\d+\.\d+|@/);
  });

  it("is in the sidebar", () => {
    expect(page("docs/install/index.html").querySelector('nav a[href="/docs/install/"]')).not.toBeNull();
  });
});

describe("Prepare your work", () => {
  const text = () => page("docs/prepare-your-work/index.html").querySelector("main")!.textContent!;

  it("has the commands that install the plugin in each Claude account and set a repo up, as the console's guide gives them", () => {
    for (const command of [
      "/plugin marketplace add mattpocock/skills",
      "/plugin install mattpocock-skills@mattpocock",
      "CLAUDE_CONFIG_DIR=",
      "/setup-matt-pocock-skills",
    ]) {
      expect(text()).toContain(command);
    }
  });

  it("goes from an idea to a spec to its tickets, and gives triage for small issues and bugs", () => {
    const at = [/\/grill-with-docs/, /\/to-spec/, /\/to-tickets/, /\/triage(?!-)/].map((skill) => text().search(skill)); // not triage-labels.md
    expect(at).not.toContain(-1);
    expect(at).toEqual([...at].sort((a, b) => a - b));
  });

  it("names the labels Code Factory reads, and the settings that rename them", () => {
    for (const term of ["ready-for-agent", "in-progress", "needs-triage", "ready-for-human", "waiting", "Ready label", "In-progress label", "Triage label", "Human label", "Waiting label", "Skip labels"]) {
      expect(text()).toContain(term);
    }
  });

  it("says what an issue or a spec needs without the plugin", () => {
    const section = page("docs/prepare-your-work/index.html").getElementById("without-the-plugin");
    expect(section).not.toBeNull();
    for (const term of ["sub-issue", "Blocked by", "collaborator"]) expect(text()).toContain(term);
  });

  it("is where Install sends a reader for the plugin, which the app doesn't require", () => {
    const install = page("docs/install/index.html");
    expect(install.querySelector('main a[href="/docs/prepare-your-work/"]')).not.toBeNull();
    const requirements = install.getElementById("requirements")!.closest(".sl-heading-wrapper")!.nextElementSibling!;
    expect(requirements.tagName).toBe("UL");
    expect(requirements.textContent).not.toContain("mattpocock-skills");
    expect(install.querySelector("main")!.textContent).toContain("mattpocock-skills");
  });
});

describe("Updating and uninstalling", () => {
  it("exists at /docs/updating/", () => {
    expect(page("docs/updating/index.html").querySelector("h1")?.textContent).toContain("Updating and uninstalling");
  });

  it("is in the sidebar", () => {
    expect(page("docs/install/index.html").querySelector('nav a[href="/docs/updating/"]')).not.toBeNull();
  });

  it("gives the upgrade command and where the state lives", () => {
    const text = page("docs/updating/index.html").body.textContent;
    expect(text).toContain("brew upgrade --cask cloud-code-factory/tap/code-factory");
    expect(text).toContain("~/.config/code-factory");
  });

  it("covers the update banner and the console's Update button", () => {
    const text = page("docs/updating/index.html").body.textContent;
    expect(text).toContain("Update from the console");
    expect(text).toContain("Try again");
  });
});

// The sidebar's links on a page, by their path. Only its page list: on a phone the menu also holds the header's icons.
function sidebarLinks(path: string): string[] {
  return [...page(path).querySelectorAll("#starlight__sidebar .top-level a[href]")].map((a) => a.getAttribute("href")!);
}

describe("Remote access", () => {
  it("exists, under its own title", () => {
    expect(page("docs/remote-access/index.html").querySelector("h1")?.textContent).toContain("Remote access");
  });

  it("covers both levels, the remote link and token, and the live terminal", () => {
    const text = page("docs/remote-access/index.html").body.textContent!;
    for (const term of ["LAN level", "Internet level", "remote link", "remote token", "allowTerminal", "TLS"]) {
      expect(text).toContain(term);
    }
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/remote-access/index.html")).toContain("/docs/remote-access/");
  });
});

describe("Cloudflare Tunnel", () => {
  const main = () => page("docs/cloudflare-tunnel/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Cloudflare Tunnel");
  });

  it("covers who needs it, the steps, the certificate, and trusting X-Forwarded-For", () => {
    const text = main().textContent!;
    for (const term of ["CGNAT", "cloudflared tunnel create", "cloudflared tunnel route dns", "Reaches the Mac through", "--tunnel on", "--auto-cert", "Tunnel config",
      "originServerName", "caPool", "noTLSVerify", "tunnel-ca.pem", "X-Forwarded-For", "trustForwardedFor"]) {
      expect(text).toContain(term);
    }
  });

  it("shows the settings with a tunnel", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["remote-tunnel"]);
  });

  it("is where Remote access sends a reader for the steps, which it doesn't give itself", () => {
    const remote = page("docs/remote-access/index.html").querySelector("main")!;
    expect(remote.querySelector('.sl-markdown-content a[href="/docs/cloudflare-tunnel/"]')).not.toBeNull();
    expect(remote.textContent).not.toMatch(/cloudflared|X-Forwarded-For/);
  });
});

describe("Wall display", () => {
  it("exists, under its own title", () => {
    expect(page("docs/wall-display/index.html").querySelector("h1")?.textContent).toContain("Wall display");
  });

  it("covers what it shows, the display link and token, and a worker or a Raspberry Pi with a screen", () => {
    const text = page("docs/wall-display/index.html").querySelector("main")!.textContent!;
    for (const term of ["Needs you", "Up next", "On this network", "Create a display link", "code-factory remote confirm", "Replace the display link",
      "Revoke the display link", "Send the new link to", "display token", "Raspberry Pi", "Run these commands", "Repair", "--kiosk"]) {
      expect(text).toContain(term);
    }
  });

  it("shows the display, with and without Needs you, its settings, and a worker's setup", () => {
    const shots = [...page("docs/wall-display/index.html").querySelectorAll("main img")].map((img) => img.getAttribute("src")!);
    expect(shots.map((src) => src.match(/([\w-]+)\./)![1])).toEqual(["wall-display", "wall-display-needs-you", "settings-wall-display", "workers-wall-display"]);
  });
});

describe("Set up a cloud worker", () => {
  const main = () => page("docs/set-up-a-cloud-worker/index.html").querySelector("main")!;
  const content = () => main().querySelector(".sl-markdown-content")!;
  const headings = (level: string) => [...content().querySelectorAll(level)].map((h) => h.textContent);

  it("has the seven steps in order, then what to check when no job starts", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Set up a cloud worker");
    expect(headings("h2")).toEqual(["1. Sign this Mac in", "2. Connect GitHub", "3. Choose the repos", "4. Add the worker", "5. Go through the setup checklist",
      "6. Finish", "7. See a first job run there", "If no job starts there"]);
    expect(headings("h3")).toEqual(["Connect", "Repos", "Tools", "Claude accounts", "Capacity"]);
  });

  it("sends a reader without an account to how to subscribe", () => {
    expect(content().querySelector('a[href="/docs/code-factory-cloud/#subscribing"]')).not.toBeNull();
    expect(page("docs/code-factory-cloud/index.html").querySelector("#subscribing")).not.toBeNull();
  });

  it("shows each step on a screen of Code Factory's, each picture with alt text", () => {
    const images = [...content().querySelectorAll("img")];
    expect(images.map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1])).toEqual(["cloud-worker-sign-in", "cloud-worker-signed-in",
      "account-connect-github", "account-github-connected", "cloud-worker-app", "cloud-worker-add", "cloud-worker-creating", "cloud-worker-repos",
      "cloud-worker-claude", "cloud-worker-first-run", "cloud-worker-finish", "cloud-worker-job"]);
    for (const img of images) expect(img.getAttribute("alt")).toBeTruthy();
  });

  it("is linked from Add a cloud worker on the Code Factory Cloud page", () => {
    const heading = page("docs/code-factory-cloud/index.html").querySelector("#add-a-cloud-worker")!;
    expect(heading.closest(".sl-heading-wrapper")!.nextElementSibling!.querySelector('a[href="/docs/set-up-a-cloud-worker/"]')).not.toBeNull();
  });
});

describe("Workers", () => {
  it("exists, under its own title", () => {
    expect(page("docs/workers/index.html").querySelector("h1")?.textContent).toContain("Workers");
  });

  it("is only the overview, with no sections of its own", () => {
    expect(page("docs/workers/index.html").querySelectorAll(".sl-markdown-content :is(h2, h3)")).toHaveLength(0);
  });

  it("opens with what a worker is and does, before any heading, and links each page about workers", () => {
    const content = page("docs/workers/index.html").querySelector(".sl-markdown-content")!;
    const links = [...content.querySelectorAll("a[href]")].map((a) => a.getAttribute("href")!);
    for (const url of ["/docs/add-a-worker/", "/docs/where-jobs-run/", "/docs/worker-sign-ins/", "/docs/worker-troubleshooting/", "/docs/fly-sprites/",
      "/docs/code-factory-cloud/#cloud-workers"]) expect(links).toContain(url);
    expect(content.firstElementChild!.textContent).toContain("SSH");
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/workers/index.html")).toContain("/docs/workers/");
  });
});

describe("Add a worker", () => {
  const main = () => page("docs/add-a-worker/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Add a worker");
  });

  it("covers what a worker needs, adding it, its capacity, setting it up by hand and the CLI", () => {
    const text = main().textContent!;
    for (const term of ["~/.ssh/config", "BatchMode", "tmux", "Node 26.15.1", "claude auth status", "Add a machine", "fingerprint", "Run these commands",
      "Use the suggested numbers", "Test capacity", "Implementers at once", "Sessions at once", "ssh-copy-id", "code-factory workers add"]) {
      expect(text).toContain(term);
    }
  });

  it("goes from the machine's address to its first job, in order", () => {
    const headings = [...main().querySelectorAll("h2")].map((h) => h.id);
    const steps = ["what-a-worker-needs", "connect-the-machine", "the-setup-checklist", "install-the-tools", "sign-it-in", "capacity", "finish-and-run-a-first-job"];
    expect(headings.filter((id) => steps.includes(id))).toEqual(steps);
  });

  it("shows connecting, the checklist and the capacity tests", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["workers-connect", "workers-setup", "workers-capacity", "mac-capacity"]);
  });
});

describe("Where jobs run", () => {
  const main = () => page("docs/where-jobs-run/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Where jobs run");
  });

  it("covers a repo's setting and tools, slots, Auto's choice, waiting, the memory pause and starting by hand", () => {
    const text = main().textContent!;
    for (const term of ["The Mac", "My workers", "Cloud workers", "Free first", "Fast first", "Commands its jobs need on a worker", "Install Docker too",
      "sessions at once", "Implementers at once", "the most free slots", "Waiting for a worker", "memory pressure is critical", "it is slow", "By hand on", "Never use workers", "next job", "Set a limit", "Machines chip",
      "tmux -L code-factory attach"]) {
      expect(text).toContain(term);
    }
  });

  it("shows the repo's settings, the memory pause and the By hand on menu", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["repo-settings", "workers-memory-pause", "workers-placement"]);
  });
});

describe("Worker sign-ins and security", () => {
  const main = () => page("docs/worker-sign-ins/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Worker sign-ins and security");
  });

  it("covers GitHub's sign-in and a token, the Claude accounts, and what a worker holds", () => {
    const text = main().textContent!;
    for (const term of ["gh auth login", "GH_TOKEN", "Use a token instead", "Only select repositories", "Commit statuses", "push to acme/api",
      "claude auth login", "First run", "CLAUDE_CONFIG_DIR", "same login", "ForwardAgent", "StrictHostKeyChecking accept-new", "wall display"]) {
      expect(text).toContain(term);
    }
  });

  it("shows GitHub's sign-in, the token box and the first-run setup", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["workers-github", "workers-token", "workers-first-run"]);
  });
});

describe("Worker troubleshooting", () => {
  const main = () => page("docs/worker-troubleshooting/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Worker troubleshooting");
  });

  it("has a section for each state that shows on a worker's line and needs explaining", () => {
    const headings = [...main().querySelectorAll("h2")].map((h) => h.textContent);
    expect(headings).toEqual(expect.arrayContaining(["Needs you", "Ready, with a warning", "Unreachable", "Asleep"]));
  });

  it("covers the states, the problems, an unreachable worker, outdated encryption, the Keychain and Remove", () => {
    const text = main().textContent!;
    for (const term of ["Ready", "Not ready", "Setting up", "Not checked yet", "Check again", "Remove only the worker", "Takes no jobs until this is fixed",
      "libatomic1", "worker unreachable", "No route to host", "Local Network", "KexAlgorithms", "Keychain locked", "security unlock-keychain"]) {
      expect(text).toContain(term);
    }
  });

  it("shows the list of machines and a worker's problems", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["workers-settings", "workers-problems"]);
  });
});

describe("Fly Sprites", () => {
  const main = () => page("docs/fly-sprites/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Fly Sprites");
  });

  it("covers setting one up, its sleep and what keeps it awake", () => {
    const text = main().textContent!;
    for (const term of ["Sprites 2", "fly sprites create", "sprites.dev", "gh auth status", "auto_idle", "--idle-timeout", "keep-awake", "SPRITE_TOKEN"]) {
      expect(text).toContain(term);
    }
  });
});

describe("Code Factory Cloud", () => {
  const CLOUD = "/docs/code-factory-cloud/";
  const GUIDE = "/docs/set-up-a-cloud-worker/";
  const main = () => page("docs/code-factory-cloud/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Code Factory Cloud");
  });

  it("covers signing in, the Relay level, cloud workers, billing and the GitHub App", () => {
    const text = main().textContent!;
    for (const term of ["Settings › Cloud", "code-factory cloud sign-in", "code-factory cloud sign-out", "status.codefactory.cloud", "relay hostname",
      "relay tunnel", "code-factory remote relay on", "LAN + Relay", "relay.enabled", "Copy Relay link", "Add cloud worker", "spend cap",
      "Takes no jobs", "Install the Code Factory GitHub App", "cloud_worker_key"]) {
      expect(text).toContain(term);
    }
  });

  it("explains the relay's monthly limit, in the Relay level's section", () => {
    const content = main();
    const heading = content.querySelector("#its-monthly-limit")!;
    const headings = [...content.querySelectorAll("h2, h3")];
    expect(headings.slice(0, headings.indexOf(heading)).findLast((h) => h.tagName === "H2")?.id).toBe("the-relay-level");
    const text = content.textContent!.replace(/\s+/g, " ");
    for (const words of ["50 GB", "both ways together", "about 1 Mbit/s", "never stops", "nothing more is charged", "calendar month, in UTC"]) {
      expect(text).toContain(words);
    }
  });

  it("no longer says that anything isn't available yet", () => {
    for (const url of ORDER.filter((url) => url !== "/docs/release-notes/")) {
      const text = page(join(url, "index.html")).querySelector("main")!.textContent!.replace(/\s+/g, " ");
      expect(text, url).not.toMatch(/available yet/i);
    }
  });

  it("shows the relay's settings, the cloud workers and the Cloud settings", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["cloud-settings", "remote-relay", "workers-cloud"]);
  });

  // This page and its guide are the places that explain it, so elsewhere it is only named and linked.
  // Release notes describe their own version and stay as written.
  it("is linked wherever another page names it", () => {
    let mentions = 0;
    for (const url of ORDER.filter((url) => ![CLOUD, GUIDE, "/docs/release-notes/"].includes(url))) {
      for (const block of page(join(url, "index.html")).querySelectorAll(".sl-markdown-content :is(p, li:not(:has(p, li)), tr)")) {
        const text = block.textContent!.replace(/\s+/g, " ");
        if (!/Code Factory Cloud|Relay|cloud worker|Code Factory GitHub App|spend cap/i.test(text)) continue;
        mentions++;
        expect(block.querySelector(`a[href^="${CLOUD}"]`), `${url}: ${text}`).not.toBeNull();
      }
    }
    expect(mentions).toBeGreaterThan(0);
  });
});

// That it has every command, flag and config field is the Go tests' to check (cmd/code-factory/reference_test.go).
describe("Reference", () => {
  const main = () => page("docs/reference/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Reference");
  });

  it("has the startup flags, the commands, the config file and a repo's settings, each under a heading to link to", () => {
    for (const id of ["startup-flags", "commands", "code-factory-remote", "code-factory-workers", "code-factory-cloud", "the-config-file", "a-repos-settings"]) {
      expect(main().querySelector(`[id="${id}"]`), id).not.toBeNull();
    }
  });

  it("is where the pages with a command line or the config file send a reader for the rest", () => {
    for (const url of ["install", "add-a-worker", "remote-access", "updating"]) {
      expect(page(`docs/${url}/index.html`).querySelector('.sl-markdown-content a[href^="/docs/reference/"]'), url).not.toBeNull();
    }
  });
});

describe("FAQ / troubleshooting", () => {
  it("exists, under its own title", () => {
    expect(page("docs/faq/index.html").querySelector("h1")?.textContent).toContain("FAQ");
  });

  it("answers the common problems", () => {
    const headings = [...page("docs/faq/index.html").querySelectorAll("h2, h3")].map((h) => h.textContent!).join("\n");
    for (const problem of ["tmux", "gh", "signed in", "trust", "stuck merge", "waiting on you", "usage cap", "prevented from modifying apps", "would like to access files in your Desktop folder"]) {
      expect(headings).toContain(problem);
    }
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/faq/index.html")).toContain("/docs/faq/");
  });
});

// A section's text: what is between its heading and the next one of its level or above.
function sectionText(path: string, id: string): string {
  const heading = page(path).getElementById(id);
  if (!heading) throw new Error(`${path} has no #${id}`);
  const level = Number(heading.tagName[1]);
  let text = "";
  for (let next = heading.closest(".sl-heading-wrapper")!.nextElementSibling; next; next = next.nextElementSibling) {
    const inner = next.querySelector(":scope > :is(h1, h2, h3, h4, h5, h6)");
    if (inner && Number(inner.tagName[1]) <= level) break;
    text += `${next.textContent} `;
  }
  return text.replace(/\s+/g, " ");
}

// The sidebar's groups on a page, by label, each with the hrefs of its links.
function sidebarGroups(path: string): Record<string, string[]> {
  return Object.fromEntries(
    [...page(path).querySelectorAll("#starlight__sidebar details")].map((d) => [
      d.querySelector("summary")!.textContent!.trim(),
      [...d.querySelectorAll("a[href]")].map((a) => a.getAttribute("href")!),
    ]),
  );
}

function conceptLinks(path: string): string[] {
  return sidebarGroups(path).Concepts ?? [];
}

describe("The queue", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/queue/index.html").querySelector("h1")?.textContent).toContain("The queue");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/queue/");
  });

  it("covers specs, groups, what keeps an issue out, the claim, waiting, steering, triage and open pull requests", () => {
    const text = page("docs/concepts/queue/index.html").querySelector("main")!.textContent!.replace(/\s+/g, " ");
    for (const term of ["Refresh from GitHub", "sub-issues", "Start anyway", "waiting for its tickets to settle", "issues per group", "Blocked by", "Held out", "Mine",
      "Skip labels", "human label", "waiting label", "Only assigned to me", "in-progress label", "waiting for a change", "Unskip", "Start triage", "Review & fix", "changes requested"]) {
      expect(text).toContain(term);
    }
  });
});

describe("Jobs and sessions", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/jobs/index.html").querySelector("h1")?.textContent).toContain("Jobs and sessions");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/jobs/");
  });

  it("covers sessions, every status, slots, nothing to build and failures", () => {
    const text = page("docs/concepts/jobs/index.html").querySelector("main")!.textContent!;
    for (const term of ["worktree", "/code-factory:implement-spec", "Default model", "trusted author", "needs you", "turn ended", "awaiting merge",
      "merge stuck", "stalled", "sessions at once", "implementers at once", "memory pause", "Resume Auto", "End job", "Clear finished"]) {
      expect(text).toContain(term);
    }
  });

  it("links why nothing is starting above its first section", () => {
    const content = page("docs/concepts/jobs/index.html").querySelector(".sl-markdown-content")!;
    const link = content.querySelector('a[href="#why-isnt-anything-starting"]')!;
    expect(link.compareDocumentPosition(content.querySelector("h2")!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

describe("Terminals", () => {
  const main = () => page("docs/concepts/terminals/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Terminals");
  });

  it("covers blank, triage, explain and review terminals, when one needs you, and a worker's", () => {
    const text = main().textContent!.replace(/\s+/g, " ");
    for (const term of ["Open terminal", "Shell", "Remote Control", "term-<id>", "Start triage", "/triage", "Explain", "/code-factory:explain-issue", "Review & fix", "/code-review --fix", "fork",
      "Needs you", "question mark", "By hand on", "worker unreachable", "Other windows"]) {
      expect(text).toContain(term);
    }
  });
});

describe("Using the console", () => {
  const main = () => page("docs/using-the-console/index.html").querySelector("main")!;

  it("exists, under its own title", () => {
    expect(main().querySelector("h1")?.textContent).toBe("Using the console");
  });

  it("covers the side panel, the desktop, images, copying text, installing it, a phone and push notifications", () => {
    const text = main().textContent!.replace(/\s+/g, " ");
    for (const term of ["side panel", "Auto tile", "Spotlight", "Machines", "[Image #1]", "to clipboard", "Option-drag", "Open in Claude", "Add to Dock", "Add to Home Screen", "Windows", "key bar",
      "compose box", "Back to live", "Turn on notifications", "push-key.pem", "HTTPS"]) {
      expect(text).toContain(term);
    }
  });

  it("shows Overview on a phone, and a phone offering its push notifications", () => {
    const shots = [...main().querySelectorAll("img")].map((img) => img.getAttribute("src")!.match(/([\w-]+)\./)![1]);
    expect(shots).toEqual(["overview-phone", "remote-push"]);
  });
});

// The concept pages each show a screenshot of the console, made by make site-shots and in the built site.
describe.each(["docs/concepts/queue", "docs/concepts/jobs", "docs/concepts/merging", "docs/concepts/accounts-and-usage"])("%s's screenshot", (path) => {
  it("is in the built site", () => {
    const shot = page(`${path}/index.html`).querySelector("main img");
    expect(shot).not.toBeNull();
    const src = shot!.getAttribute("src")!;
    expect(src).toMatch(/\.(png|webp|avif)$/);
    expect(existsSync(join(import.meta.dirname, "../dist", src))).toBe(true);
  });
});

describe("Merging", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/merging/index.html").querySelector("h1")?.textContent).toContain("Merging");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/merging/");
  });

  it("uses the console's terms for merging", () => {
    const text = page("docs/concepts/merging/index.html").body.textContent!;
    for (const term of ["merge gate", "Claude review", "stuck merge", "Ask", "Auto", "awaiting merge", "merge stuck", "Needs you", "three rounds", "repo gate check", ".code-factory/merge-gate"]) {
      expect(text).toContain(term);
    }
  });
});

describe("Accounts and usage", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/accounts-and-usage/index.html").querySelector("h1")?.textContent).toContain("Accounts and usage");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/accounts-and-usage/");
  });

  it("uses the console's terms for accounts and usage", () => {
    const text = page("docs/concepts/accounts-and-usage/index.html").body.textContent!;
    for (const term of ["default account", "CLAUDE_CONFIG_DIR", "usage cap", "5-hour", "weekly", "70%", "Auto rate", "work left", "finish estimate", "issues/h"]) {
      expect(text).toContain(term);
    }
  });

  it("says how to cancel a sign-in, and that an API key runs no jobs, where it signs an account in", () => {
    const text = sectionText("docs/concepts/accounts-and-usage/index.html", "signing-an-account-in");
    for (const term of ["Cancel sign-in", "API key runs no jobs"]) expect(text).toContain(term);
    expect(sectionText("docs/concepts/accounts-and-usage/index.html", "finishing-a-new-accounts-setup")).not.toMatch(/Cancel sign-in|API key/);
  });
});

// The docs' page order, as the sidebar lists it and the prev/next links walk it: the overview first, FAQ last. Home
// isn't a docs page, so it isn't one of them.
const ORDER = [
  "/docs/",
  "/docs/install/",
  "/docs/prepare-your-work/",
  "/docs/concepts/queue/",
  "/docs/concepts/jobs/",
  "/docs/concepts/terminals/",
  "/docs/concepts/merging/",
  "/docs/concepts/accounts-and-usage/",
  "/docs/using-the-console/",
  "/docs/remote-access/",
  "/docs/cloudflare-tunnel/",
  "/docs/wall-display/",
  "/docs/workers/",
  "/docs/add-a-worker/",
  "/docs/where-jobs-run/",
  "/docs/worker-sign-ins/",
  "/docs/worker-troubleshooting/",
  "/docs/fly-sprites/",
  "/docs/code-factory-cloud/",
  "/docs/set-up-a-cloud-worker/",
  "/docs/updating/",
  "/docs/reference/",
  "/docs/release-notes/",
  "/docs/faq/",
];

// The sidebar's groups, each with its pages. The overview is above them, in none.
const GROUPS = {
  "Get started": ["/docs/install/", "/docs/prepare-your-work/"],
  Concepts: ["/docs/concepts/queue/", "/docs/concepts/jobs/", "/docs/concepts/terminals/", "/docs/concepts/merging/", "/docs/concepts/accounts-and-usage/"],
  "Devices and machines": [
    "/docs/using-the-console/",
    "/docs/remote-access/",
    "/docs/cloudflare-tunnel/",
    "/docs/wall-display/",
    "/docs/workers/",
    "/docs/add-a-worker/",
    "/docs/where-jobs-run/",
    "/docs/worker-sign-ins/",
    "/docs/worker-troubleshooting/",
    "/docs/fly-sprites/",
    "/docs/code-factory-cloud/",
    "/docs/set-up-a-cloud-worker/",
  ],
  "Updates and help": ["/docs/updating/", "/docs/reference/", "/docs/release-notes/", "/docs/faq/"],
};

// The built pages' paths, as their URLs: every index.html under dist/ (404.html isn't one).
function builtPages(dir = join(import.meta.dirname, "../dist"), url = "/"): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    if (e.isDirectory()) return builtPages(join(dir, e.name), `${url}${e.name}/`);
    return e.name === "index.html" ? [url] : [];
  });
}

function pagination(url: string, rel: "prev" | "next"): string | null {
  return page(`${url.slice(1)}index.html`).querySelector(`a[rel="${rel}"]`)?.getAttribute("href") ?? null;
}

describe("Page order", () => {
  it("covers every built page but the product and legal pages, so a new page can't go unplaced", () => {
    const legal = /^\/(terms|privacy|security)\//; // tests/legal.test.ts
    expect([...builtPages()].filter((url) => !legal.test(url)).sort()).toEqual(["/", "/pricing/", ...ORDER].sort());
  });

  it.each(ORDER)("has the full sidebar in order on %s, starting at the overview", (url) => {
    expect(sidebarLinks(`${url.slice(1)}index.html`)).toEqual(ORDER);
  });

  it("groups every page but the overview", () => {
    expect(sidebarGroups("docs/index.html")).toEqual(GROUPS);
  });

  it.each(ORDER)("links the site title to Home on %s", (url) => {
    expect(page(`${url.slice(1)}index.html`).querySelector("header a.site-title")?.getAttribute("href")).toBe("/");
  });

  it.each(ORDER)("links %s to its neighbours as prev and next, and the overview to no page before it", (url) => {
    const i = ORDER.indexOf(url);
    expect(pagination(url, "prev")).toBe(ORDER[i - 1] ?? null);
    expect(pagination(url, "next")).toBe(ORDER[i + 1] ?? null);
  });
});
