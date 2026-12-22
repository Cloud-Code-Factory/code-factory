// The Worker in front of the site's static assets (wrangler.jsonc runs it first on every request): a request for
// www.codefactory.cloud is 301-redirected to the bare domain, and one for a docs page's old address, from when the docs
// were at the root, to its address under /docs/ (ADR 0004). Everything else is the built site in dist/.
//
// Each page also has a Markdown copy, /<page>/index.md. A page request whose Accept prefers text/markdown to
// text/html gets that copy; a browser gets the HTML, with a Link header naming the copy. Both send Vary: Accept. A
// direct request for an index.md is Markdown whatever Accept says.
interface Env {
  ASSETS: { fetch(request: Request): Promise<Response> };
}

const HOST = "codefactory.cloud";
const MARKDOWN = "text/markdown; charset=utf-8";

// The pages that were at the root before the docs moved under /docs/. The list is fixed: a page added since never had
// an old address.
const MOVED = new Set([
  "/install",
  "/updating",
  "/concepts/queue",
  "/concepts/jobs",
  "/concepts/merging",
  "/concepts/accounts-and-usage",
  "/remote-access",
  "/workers",
  "/faq",
]);

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    if (url.hostname === `www.${HOST}`) {
      url.hostname = HOST;
      return Response.redirect(url.toString(), 301);
    }

    const moved = redirectFor(url.pathname);
    if (moved) {
      url.pathname = moved.to;
      return Response.redirect(url.toString(), moved.status);
    }

    if (url.pathname.endsWith("/index.md")) {
      const res = await env.ASSETS.fetch(request);
      return found(res) ? withHeaders(res, { "Content-Type": MARKDOWN }) : res;
    }

    if (!url.pathname.endsWith("/")) return env.ASSETS.fetch(request);

    const copy = new URL(`${url.pathname}index.md`, url.origin);
    if (prefersMarkdown(request.headers.get("Accept"))) {
      const res = await env.ASSETS.fetch(new Request(copy, request));
      // A 304 is the copy too: the client revalidating the Markdown it holds.
      if (found(res)) return withHeaders(res, { "Content-Type": MARKDOWN, Vary: "Accept" });
      // No copy (not a page): fall through to the HTML, and so the 404 page.
    }
    const res = await env.ASSETS.fetch(request);
    if (!found(res)) return res;
    return withHeaders(res, { Vary: "Accept", Link: `<${copy.href}>; rel="alternate"; type="text/markdown"` });
  },
};

// Where a path redirects, or null when it doesn't: an old address to its page under /docs/, and the docs root to Install,
// with a 302 so an overview page can take its place later. /<page>/index.md goes to the page's Markdown copy. The page's
// other forms go to the page: /<page>/, and those ASSETS itself redirects to it for a page that's there (/<page>,
// /<page>.html, /<page>/index and /<page>/index.html).
function redirectFor(path: string): { to: string; status: 301 | 302 } | null {
  const [, page, form] = path.match(/^(.*?)(\/|\.html|\/index(?:\.html|\.md)?)?$/)!;
  const rest = form === "/index.md" ? form : "/";
  if (page === "/docs") return { to: `/docs/install${rest}`, status: 302 };
  if (MOVED.has(page)) return { to: `/docs${page}${rest}`, status: 301 };
  return null;
}

// Whether ASSETS found the file: a 2xx, or a 304 to a conditional request for it.
function found(res: Response): boolean {
  return res.ok || res.status === 304;
}

function withHeaders(res: Response, headers: Record<string, string>): Response {
  const out = new Response(res.body, res);
  for (const [name, value] of Object.entries(headers)) {
    if (name === "Vary") out.headers.append(name, value);
    else out.headers.set(name, value);
  }
  return out;
}

// Whether an Accept header prefers text/markdown to text/html: a higher quality, or the same quality and named before
// it. A wildcard counts only for a type the header doesn't name.
function prefersMarkdown(accept: string | null): boolean {
  if (!accept) return false;
  const ranges = accept.split(",").map((part, order) => {
    const [type, ...params] = part.trim().toLowerCase().split(";");
    const q = params.map((p) => p.trim().match(/^q=([\d.]+)$/)?.[1]).find((v) => v !== undefined);
    return { type: type.trim(), q: q === undefined ? 1 : Number(q), order };
  });
  const match = (type: string) =>
    ranges.find((r) => r.type === type) ??
    ranges.find((r) => r.type === `${type.split("/")[0]}/*`) ??
    ranges.find((r) => r.type === "*/*");
  const md = match("text/markdown");
  if (!md || !(md.q > 0)) return false;
  const html = match("text/html");
  if (!html || !(html.q > 0)) return true;
  if (md.q !== html.q) return md.q > html.q;
  return md.type === "text/markdown" && (html.type !== "text/html" || md.order < html.order);
}
