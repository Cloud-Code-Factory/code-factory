// Code Factory Cloud's terms of service, privacy policy and security page, from src/content/legal/. They aren't docs, so
// they are at the site's root and not in the sidebar.
//
// Each version of the terms is a file named for the day it was published, terms/2030-01-31.md, and keeps an address of its
// own, /terms/2030-01-31/: subscribers are sent there, so never change or remove one. /terms/ shows the newest, and is the
// one address search engines are given for it; no dated address is in the sitemap (astro.config.mjs).
import type { CollectionEntry } from "astro:content";
import { markdownCopy } from "./markdown-copy";

export type LegalEntry = CollectionEntry<"legal">;

export interface LegalPage {
  id: string; // its address, without slashes at the ends: "terms", "terms/2030-01-31", "privacy"
  canonical: string; // the address search engines keep, in the same form: its own, or "terms" for the newest terms
  entry: LegalEntry;
  dated?: string; // the line under the title, for a document with a date
}

const VERSION = /^terms\/(\d{4}-\d{2}-\d{2})$/;

// Every address and what it shows. A date still to be filled in fails the build.
export function legalPages(entries: LegalEntry[]): LegalPage[] {
  const terms: LegalPage[] = [];
  const others: LegalPage[] = [];
  for (const entry of entries) {
    if (entry.id.startsWith("terms/")) {
      const version = entry.id.match(VERSION)?.[1];
      if (!version) throw new Error(`src/content/legal/${entry.id}.md: name it for the day it is published, as in terms/2030-01-31.md`);
      terms.push({ id: entry.id, canonical: entry.id, entry, dated: `Version: ${version}. In force from: ${day(version)}.` });
    } else {
      const { inForce } = entry.data;
      others.push({ id: entry.id, canonical: entry.id, entry, dated: inForce && `In force from: ${day(inForce)}.` });
    }
  }
  const newest = terms.sort((a, b) => a.id.localeCompare(b.id)).at(-1);
  if (!newest) throw new Error("src/content/legal/terms has no version of the terms");
  newest.canonical = "terms";
  return [{ ...newest, id: "terms" }, ...terms, ...others];
}

// "2030-01-31" as "January 31, 2030".
function day(date: string): string {
  const parsed = new Date(`${date}T00:00:00Z`);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || Number.isNaN(parsed.getTime()) || parsed.toISOString().slice(0, 10) !== date) {
    throw new Error(`src/content/legal: ${date} isn't a date such as 2030-01-31`);
  }
  return parsed.toLocaleDateString("en-US", { dateStyle: "long", timeZone: "UTC" });
}

// A page's Markdown copy, as the docs pages have.
export function legalMarkdown(site: string, { id, entry, dated }: LegalPage): string {
  const body = [dated, entry.body].filter(Boolean).join("\n\n");
  return markdownCopy({ site, id, title: entry.data.title, body, images: {} });
}
