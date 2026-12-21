// A page's Markdown copy and /llms.txt, from a page's source: src/markdown-copy.ts. The built files are checked
// in llms.test.ts.
import { describe, expect, it } from "vitest";
import { imageRefs, llmsTxt, markdownCopy, sidebarIds } from "../src/markdown-copy";

const site = "https://codefactory.cloud";

describe("sidebarIds", () => {
  it("lists the sidebar's pages in order, Home as index and a group's pages in place", () => {
    expect(sidebarIds([{ label: "Home", link: "/" }, "install", { label: "Concepts", items: ["concepts/queue"] }, "faq"])).toEqual([
      "index",
      "install",
      "concepts/queue",
      "faq",
    ]);
  });
});

describe("llmsTxt", () => {
  it("lays out the title, summary and a line per page at its Markdown copy", () => {
    expect(llmsTxt(site, "Code Factory", "Runs work.", [{ id: "index", title: "Code Factory", description: "Home." }, { id: "concepts/queue", title: "The queue" }]))
      .toBe(`# Code Factory

> Runs work.

## Pages

- [Code Factory](https://codefactory.cloud/index.md): Home.
- [The queue](https://codefactory.cloud/concepts/queue/index.md)
`);
  });
});

describe("markdownCopy", () => {
  const copy = (body: string, id = "concepts/queue", images: Record<string, string> = {}) =>
    markdownCopy({ site, id, title: "The queue", body, images });

  it("puts the title first as an H1", () => {
    expect(copy("Some text.")).toBe("# The queue\n\nSome text.\n");
  });

  it("makes relative links and anchors absolute, and leaves outside links alone", () => {
    const out = copy("See [Install](/install/), [below](#skip), [jobs](../jobs/#slots) and [brew](https://brew.sh).");
    expect(out).toContain("[Install](https://codefactory.cloud/install/)");
    expect(out).toContain("[below](https://codefactory.cloud/concepts/queue/#skip)");
    expect(out).toContain("[jobs](https://codefactory.cloud/concepts/jobs/#slots)");
    expect(out).toContain("[brew](https://brew.sh)");
  });

  it("points an image at the file the built site serves", () => {
    const out = copy("![The queue](../../assets/shots/queue.png)", "concepts/queue", { "../../assets/shots/queue.png": "/_astro/queue.abc.webp" });
    expect(out).toContain("![The queue](https://codefactory.cloud/_astro/queue.abc.webp)");
  });

  it("leaves code alone", () => {
    const body = "Run `[x](y)` here.\n\n```sh\nimport x from y\n<Card />\n[a](/b/)\n```";
    expect(copy(body)).toBe(`# The queue\n\n${body}\n`);
  });

  it("drops MDX imports and components, keeping a card's title as a heading and its text unindented", () => {
    const out = copy(`import { Card, CardGrid } from "@astrojs/starlight/components";
import LatestVersion from "../../components/LatestVersion.astro";

<CardGrid>
  <Card title="The queue" icon="list-format">
    Each repo has a queue. [The queue](/concepts/queue/)
  </Card>
  <Card title="Jobs" icon="laptop">
    Each job runs in a session.
  </Card>
</CardGrid>

<LatestVersion />

After.`, "index");
    expect(out).toBe(`# The queue

### The queue

Each repo has a queue. [The queue](https://codefactory.cloud/concepts/queue/)

### Jobs

Each job runs in a session.

After.
`);
  });

  it("keeps a fence that holds a fence open until its own closer", () => {
    const body = "````md\n```sh\n[a](/b/)\n```\n````\n\n[c](/d/)";
    expect(copy(body)).toBe(`# The queue\n\n${body.replace("(/d/)", "(https://codefactory.cloud/d/)")}\n`);
  });

  it("takes off only a component's own indent, so nested lists stay nested", () => {
    expect(copy("<Steps>\n  1. Do X\n     - a sub-item\n  2. Do Y\n</Steps>")).toBe("# The queue\n\n1. Do X\n   - a sub-item\n2. Do Y\n");
  });

  it("turns a Starlight aside into a blockquote under its title", () => {
    expect(copy(":::caution[Trust the network]\nThe LAN level is plain HTTP.\n\nSee [TLS](#tls).\n:::\n\nAfter.", "remote-access")).toBe(
      `# The queue

> **Trust the network**
>
> The LAN level is plain HTTP.
>
> See [TLS](https://codefactory.cloud/remote-access/#tls).

After.
`,
    );
    expect(copy(":::note\nA note.\n:::")).toContain("> **Note**\n>\n> A note.");
  });
});

describe("imageRefs", () => {
  it("finds a page's images, but not one written in code", () => {
    expect(imageRefs("![a](../a.png) and `![b](./b.png)`\n\n```\n![c](c.png)\n```")).toEqual(["../a.png"]);
  });
});
