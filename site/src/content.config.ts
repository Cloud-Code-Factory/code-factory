import { defineCollection } from "astro:content";
import { z } from "astro/zod";
import { glob } from "astro/loaders";
import { docsLoader } from "@astrojs/starlight/loaders";
import { docsSchema } from "@astrojs/starlight/schema";

export const collections = {
  docs: defineCollection({ loader: docsLoader(), schema: docsSchema() }),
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
