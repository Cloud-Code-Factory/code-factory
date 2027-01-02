// @vitest-environment node
// The Worker in front of the site's static assets (wrangler.jsonc): www.codefactory.cloud goes to the bare domain, and
// a page comes as HTML or as its Markdown copy by the request's Accept. The docs pages' old addresses, from when they
// were at the root, go to /docs/.
import { describe, expect, it } from "vitest";
import worker from "../worker/index";

// The built site, as ASSETS serves it: a page's index.html and index.md, a temporary redirect to a page from its other
// forms, and a 404 for anything else.
const files: Record<string, [string, string]> = {
  "/docs/": ["<h1>Overview</h1>", "text/html; charset=utf-8"],
  "/docs/index.md": ["# Overview", "application/octet-stream"],
  "/docs/install/": ["<h1>Install</h1>", "text/html; charset=utf-8"],
  "/docs/install/index.md": ["# Install", "application/octet-stream"],
  "/": ["<h1>Code Factory</h1>", "text/html; charset=utf-8"],
  "/index.md": ["# Code Factory", "application/octet-stream"],
  "/404": ["<h1>404</h1>", "text/html; charset=utf-8"],
};
const redirects: Record<string, string> = {
  "/pricing": "/pricing/",
  "/pricing.html": "/pricing/",
  "/pricing/index": "/pricing/",
  "/pricing/index.html": "/pricing/",
  "/%70ricing/": "/pricing/",
  "/docs": "/docs/",
  "/404.html": "/404",
};
const assets = {
  fetch: async (req: Request) => {
    const { pathname: path, search } = new URL(req.url);
    if (redirects[path]) return new Response(null, { status: 307, headers: { Location: redirects[path] + search } });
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
    const res = await get("https://www.codefactory.cloud/docs/install/?a=1", "text/markdown");
    expect(res.status).toBe(301);
    expect(res.headers.get("location")).toBe("https://codefactory.cloud/docs/install/?a=1");
  });

  it("serves a page's HTML to a browser, with Vary: Accept and a Link to its Markdown copy", async () => {
    const res = await get("https://codefactory.cloud/docs/install/", BROWSER);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("<h1>Install</h1>");
    expect(res.headers.get("content-type")).toContain("text/html");
    expect(res.headers.get("vary")).toContain("Accept");
    expect(res.headers.get("link")).toBe('<https://codefactory.cloud/docs/install/index.md>; rel="alternate"; type="text/markdown"');
  });

  it("serves HTML when there's no Accept, or one that prefers nothing", async () => {
    for (const accept of [undefined, "*/*", "text/*", "text/html, text/markdown"]) {
      const res = await get("https://codefactory.cloud/docs/install/", accept);
      expect(await res.text(), String(accept)).toBe("<h1>Install</h1>");
    }
  });

  it.each(["text/markdown", "text/markdown, text/html;q=0.9", "text/markdown, text/html", "text/html;q=0.5, text/markdown"])(
    "serves a page's Markdown copy for Accept: %s",
    async (accept) => {
      const res = await get("https://codefactory.cloud/docs/install/", accept);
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
    const res = await get("https://codefactory.cloud/docs/install/index.md", BROWSER);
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
      new Request("https://codefactory.cloud/docs/install/", { headers: { Accept: "text/markdown", "If-None-Match": '"/docs/install/index.md"' } }),
      { ASSETS: assets },
    );
    expect(res.status).toBe(304);
    expect(res.headers.get("vary")).toContain("Accept");
  });

  it("keeps the Markdown type on a 304 to a direct index.md request", async () => {
    const res = await worker.fetch(
      new Request("https://codefactory.cloud/docs/install/index.md", { headers: { "If-None-Match": '"/docs/install/index.md"' } }),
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

// The docs pages that were at the root before they moved under /docs/.
const MOVED = [
  "/install",
  "/updating",
  "/concepts/queue",
  "/concepts/jobs",
  "/concepts/merging",
  "/concepts/accounts-and-usage",
  "/remote-access",
  "/workers",
  "/faq",
];

async function expectRedirect(from: string, status: number, to: string, accept?: string): Promise<void> {
  const res = await get(`https://codefactory.cloud${from}`, accept);
  expect(res.status, from).toBe(status);
  expect(res.headers.get("location"), from).toBe(`https://codefactory.cloud${to}`);
}

describe("the docs pages' old addresses", () => {
  it.each(MOVED)("301-redirects %s, in every form it was served or redirected in, and its Markdown copy, to /docs/", async (old) => {
    for (const accept of [BROWSER, "text/markdown", undefined]) {
      await expectRedirect(`${old}/`, 301, `/docs${old}/`, accept);
      await expectRedirect(old, 301, `/docs${old}/`, accept);
      for (const form of [".html", "/index", "/index.html"]) {
        await expectRedirect(`${old}${form}`, 301, `/docs${old}/`, accept);
      }
      await expectRedirect(`${old}/index.md`, 301, `/docs${old}/index.md`, accept);
    }
  });

  it("keeps the query", async () => {
    await expectRedirect("/install/?a=1&b=%20x", 301, "/docs/install/?a=1&b=%20x");
    await expectRedirect("/install?a=1", 301, "/docs/install/?a=1");
    await expectRedirect("/install/index.md?a=1", 301, "/docs/install/index.md?a=1", "text/markdown");
  });

  it("takes www.codefactory.cloud/install/ to the new address on the bare domain", async () => {
    let url = "https://www.codefactory.cloud/install/";
    for (let hops = 0; hops < 2; hops++) {
      const location = (await get(url)).headers.get("location");
      if (!location) break;
      url = location;
    }
    expect(url).toBe("https://codefactory.cloud/docs/install/");
    expect((await get(url)).status).toBe(200);
  });
});

describe("the docs root", () => {
  it("serves the overview, with a Link to its Markdown copy", async () => {
    const res = await get("https://codefactory.cloud/docs/", BROWSER);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe("<h1>Overview</h1>");
    expect(res.headers.get("link")).toBe('<https://codefactory.cloud/docs/index.md>; rel="alternate"; type="text/markdown"');
  });

  it("serves the overview's Markdown copy, by Accept and at its own address", async () => {
    for (const [path, accept] of [["/docs/", "text/markdown"], ["/docs/index.md", BROWSER]]) {
      const res = await get(`https://codefactory.cloud${path}`, accept);
      expect(res.status).toBe(200);
      expect(res.headers.get("content-type")).toBe("text/markdown; charset=utf-8");
      expect(await res.text()).toBe("# Overview");
    }
  });
});

describe("a Markdown copy's canonical address", () => {
  const ask = (path: string, headers: Record<string, string>) =>
    worker.fetch(new Request(`https://codefactory.cloud${path}`, { headers }), { ASSETS: assets });

  it.each([
    ["/", "/index.md"],
    ["/docs/", "/docs/index.md"],
    ["/docs/install/", "/docs/install/index.md"],
  ])("is the HTML page %s, asked for by its address or by Accept, and on a 304", async (path, copy) => {
    const asks: [string, Record<string, string>][] = [
      [copy, {}],
      [`${copy}?a=1`, {}],
      [path, { Accept: "text/markdown" }],
    ];
    for (const [asked, headers] of asks) {
      for (const status of [200, 304]) {
        const res = await ask(asked, status === 304 ? { ...headers, "If-None-Match": `"${copy}"` } : headers);
        expect(res.status, asked).toBe(status);
        expect(res.headers.get("link"), asked).toBe(`<https://codefactory.cloud${path}>; rel="canonical"`);
        expect(res.headers.get("x-robots-tag"), asked).toBeNull();
      }
    }
  });

  it("isn't named for a copy that isn't there", async () => {
    expect((await ask("/nope/index.md", {})).headers.get("link")).toBeNull();
  });
});

describe("a page's other forms", () => {
  it.each(["/pricing", "/pricing.html", "/pricing/index", "/pricing/index.html", "/%70ricing/"])(
    "301-redirects %s to the page, keeping the query",
    async (path) => {
      for (const accept of [BROWSER, "text/markdown", undefined]) {
        await expectRedirect(path, 301, "/pricing/", accept);
        await expectRedirect(`${path}?x=1&b=%20x`, 301, "/pricing/?x=1&b=%20x", accept);
      }
    },
  );

  it("301-redirects /docs to the overview", async () => {
    await expectRedirect("/docs", 301, "/docs/");
  });

  it("leaves a redirect to something other than a page's address as it is", async () => {
    const res = await get("https://codefactory.cloud/404.html");
    expect(res.status).toBe(307);
    expect(res.headers.get("location")).toBe("/404");
  });
});

describe("an unknown address", () => {
  it.each(["/nope/", "/nope", "/concepts/", "/concepts", "/install/nope/", "/docs/nope/", "/docs/nope/index.md", "/docs/concepts/"])(
    "answers %s with the 404 page",
    async (path) => {
      const res = await get(`https://codefactory.cloud${path}`, BROWSER);
      expect(res.status).toBe(404);
      expect(await res.text()).toBe("<h1>404</h1>");
    },
  );
});
