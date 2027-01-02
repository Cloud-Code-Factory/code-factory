import { defineCollection } from "astro:content";
import { z } from "astro/zod";
import { glob } from "astro/loaders";
import { docsLoader } from "@astrojs/starlight/loaders";
import { docsSchema } from "@astrojs/starlight/schema";

export const collections = {
  docs: defineCollection({
    loader: docsLoader(),
    schema: docsSchema({
      extend: z.object({
        // The page's <title> and shared title (src/search-title.ts): its task or subject, and Code Factory once, in about 60
        // characters. Every docs page needs one. `false` is for the legal pages, which Starlight checks against this schema
        // too (src/components/Legal.astro) and which keep the title they have.
        searchTitle: z.union([z.string().trim().min(1), z.literal(false)], {
          error: "a docs page needs a searchTitle in its frontmatter: what it is about, naming Code Factory once",
        }),
      }),
    }),
  }),
  // Code Factory Cloud's terms, privacy policy and security page (src/legal.ts).
  legal: defineCollection({
    loader: glob({ base: "./src/content/legal", pattern: "**/*.md", generateId: ({ entry }) => entry.replace(/\.md$/, "") }),
    schema: z.object({ title: z.string(), description: z.string(), inForce: z.string().optional() }),
  }),
  // Each version's release notes, for the Release notes page (src/release-notes.ts). The id is the file's name, v1.2.0, as
  // it is: the default would drop its dots.
  releaseNotes: defineCollection({
    loader: glob({ base: "./src/content/release-notes", pattern: "*.md", generateId: ({ entry }) => entry.replace(/\.md$/, "") }),
  }),
};
