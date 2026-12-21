// @vitest-environment node
// The Worker in front of the site's static assets (wrangler.jsonc): www.codefactory.cloud goes to the bare domain, and
// a page comes as HTML or as its Markdown copy by the request's Accept.
import { describe, expect, it } from "vitest";
import worker from "../worker/index";

// The built site, as ASSETS serves it: a page's index.html and index.md, and a 404 for anything else.
const files: Record<string, [string, string]> = {
  "/install/": ["<h1>Install</h1>", "text/html; charset=utf-8"],
  "/install/index.md": ["# Install", "application/octet-stream"],
  "/": ["<h1>Code Factory</h1>", "text/html; charset=utf-8"],
  "/index.md": ["# Code Factory", "application/octet-stream"],
};
const assets = {
  fetch: async (req: Request) => {
    const path = new URL(req.url).pathname;
    const file = files[path];
    if (!file) return new Response("<h1>404</h1>", { status: 404, headers: { "Content-Type": "text/html" } });
    if (req.headers.get("If-None-Match") === `"${path}"`) return new Response(null, { status: 304 });
    return new Response(file[0], { headers: { "Content-Type": file[1] } });
  },
};

const BROWSER = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8";

function get(url: string, accept?: string): Promise<Response> {
  return worker.fetch(new Request(url, { headers: accept ? { Accept: accept } : {} }), { ASSETS: assets });
}

describe("the site's Worker", () => {
  it("301-redirects www.codefactory.cloud to the bare domain, keeping the path and query", async () => {
    const res = await get("https://www.codefactory.cloud/install/?a=1", "text/markdown");
    expect(res.status).toBe(301);
    expect(res.headers.get("location")).toBe("https://codefactory.cloud/install/?a=1");
  });

  it("serves a page's HTML to a browser, with Vary: Accept and a Link to its Markdown copy", async () => {
    const res = await get("https://codefactory.cloud/install/", BROWSER);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("<h1>Install</h1>");
    expect(res.headers.get("content-type")).toContain("text/html");
    expect(res.headers.get("vary")).toContain("Accept");
    expect(res.headers.get("link")).toBe('<https://codefactory.cloud/install/index.md>; rel="alternate"; type="text/markdown"');
  });

  it("serves HTML when there's no Accept, or one that prefers nothing", async () => {
    for (const accept of [undefined, "*/*", "text/*", "text/html, text/markdown"]) {
      const res = await get("https://codefactory.cloud/install/", accept);
      expect(await res.text(), String(accept)).toBe("<h1>Install</h1>");
    }
  });

  it.each(["text/markdown", "text/markdown, text/html;q=0.9", "text/markdown, text/html", "text/html;q=0.5, text/markdown"])(
    "serves a page's Markdown copy for Accept: %s",
    async (accept) => {
      const res = await get("https://codefactory.cloud/install/", accept);
      expect(res.status).toBe(200);
      expect(await res.text()).toBe("# Install");
      expect(res.headers.get("content-type")).toBe("text/markdown; charset=utf-8");
      expect(res.headers.get("vary")).toContain("Accept");
    },
  );

  it("serves Home's Markdown copy too", async () => {
    const res = await get("https://codefactory.cloud/", "text/markdown");
    expect(await res.text()).toBe("# Code Factory");
  });

  it("serves a direct request for index.md as Markdown, whatever Accept says", async () => {
    const res = await get("https://codefactory.cloud/install/index.md", BROWSER);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("# Install");
    expect(res.headers.get("content-type")).toBe("text/markdown; charset=utf-8");
  });

  it("keeps the 404 page for a missing page, whatever Accept says", async () => {
    for (const accept of [BROWSER, "text/markdown"]) {
      const res = await get("https://codefactory.cloud/nope/", accept);
      expect(res.status).toBe(404);
      expect(await res.text()).toBe("<h1>404</h1>");
      expect(res.headers.get("link")).toBeNull();
    }
    expect((await get("https://codefactory.cloud/nope/index.md")).status).toBe(404);
  });

  it("answers a revalidation of the Markdown copy with a 304, not the HTML", async () => {
    const res = await worker.fetch(
      new Request("https://codefactory.cloud/install/", { headers: { Accept: "text/markdown", "If-None-Match": '"/install/index.md"' } }),
      { ASSETS: assets },
    );
    expect(res.status).toBe(304);
    expect(res.headers.get("vary")).toContain("Accept");
  });

  it("keeps the Markdown type on a 304 to a direct index.md request", async () => {
    const res = await worker.fetch(
      new Request("https://codefactory.cloud/install/index.md", { headers: { "If-None-Match": '"/install/index.md"' } }),
      { ASSETS: assets },
    );
    expect(res.status).toBe(304);
    expect(res.headers.get("content-type")).toBe("text/markdown; charset=utf-8");
  });

  it("passes other files through untouched", async () => {
    const res = await get("https://codefactory.cloud/robots.txt", "text/markdown");
    expect(res.status).toBe(404);
    expect(res.headers.get("vary")).toBeNull();
  });
});
