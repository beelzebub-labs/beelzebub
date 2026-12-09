import { glob } from 'astro/loaders';
import { defineCollection } from 'astro:content';
import { z } from 'astro/zod';

const pageSchema = z.object({
  title: z.string(),
  description: z.string(),
  icon: z.string().optional(),
  keywords: z.array(z.string()).optional(),
});

const metaSchema = z.object({
  title: z.string().optional(),
  description: z.string().optional(),
  pages: z.array(z.string()).optional(),
  icon: z.string().optional(),
});

const docs = defineCollection({
  loader: glob({ pattern: '**/*.{md,mdx}', base: './content/docs' }),
  schema: pageSchema,
});

const meta = defineCollection({
  loader: glob({ pattern: '**/*.{json,yaml}', base: './content/docs' }),
  schema: metaSchema,
});

// Translations mirror `content/docs` under `content/i18n/<language>/`.
const docsI18n = defineCollection({
  loader: glob({ pattern: '**/*.{md,mdx}', base: './content/i18n' }),
  schema: pageSchema,
});

const metaI18n = defineCollection({
  loader: glob({ pattern: '**/*.{json,yaml}', base: './content/i18n' }),
  schema: metaSchema,
});

export const collections = { docs, meta, docsI18n, metaI18n };
