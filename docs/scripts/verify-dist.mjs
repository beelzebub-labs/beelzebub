import { readdir, readFile } from 'node:fs/promises';
import { join, relative, resolve } from 'node:path';

const root = resolve(new URL('../dist', import.meta.url).pathname);
const siteOrigin = new URL(process.env.SITE_URL || 'https://docs.beelzebub.ai').origin;
const failures = [];

async function walk(dir) {
  const entries = await readdir(dir, { withFileTypes: true });
  const files = [];
  for (const entry of entries) {
    const file = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...await walk(file));
    else files.push(file);
  }
  return files;
}

function candidates(href, currentFile) {
  const currentDir = relative(root, currentFile).replace(/index\.html$/, '');
  const resolved = new URL(href, `https://docs.invalid/${currentDir}`).pathname;
  if (!resolved || href.startsWith('http') || href.startsWith('mailto:') || href.startsWith('javascript:')) return [];
  const clean = resolved.replace(/^\//, '');
  return [
    join(root, clean),
    join(root, clean, 'index.html'),
    join(root, `${clean}.html`),
  ];
}

for (const file of await walk(root)) {
  if (!file.endsWith('.html')) continue;
  const html = await readFile(file, 'utf8');
  const head = html.match(/<head>([\s\S]*?)<\/head>/)?.[1] ?? '';
  const body = html.match(/<body[^>]*>([\s\S]*?)<\/body>/)?.[1] ?? '';
  if (!/<title>[^<]+<\/title>/.test(head)) failures.push(`${relative(root, file)} -> missing title in head`);
  if (!/<meta name="description" content="[^"]+"/.test(head)) failures.push(`${relative(root, file)} -> missing description in head`);
  if (!head.includes(`<link rel="canonical" href="${siteOrigin}/`)) failures.push(`${relative(root, file)} -> missing canonical URL for ${siteOrigin}`);
  if (/<title>|<meta (?:name="description"|property="og:)/.test(body)) failures.push(`${relative(root, file)} -> document metadata rendered in body`);
  for (const href of html.matchAll(/(?:href|src)="([^"]+)"/g)) {
    const options = candidates(href[1], file);
    if (options.length && !(await Promise.all(options.map(async (candidate) => {
      try { await readFile(candidate); return true; } catch { return false; }
    }))).some(Boolean)) {
      failures.push(`${relative(root, file)} -> ${href[1]}`);
    }
  }
}

const firstService = await readFile(join(root, 'getting-started', 'first-service', 'index.html'), 'utf8');
if (!firstService.includes('https://github.com/beelzebub-labs/beelzebub/blob/main/docs/content/docs/getting-started/first-service.mdx')) {
  failures.push('first service page -> invalid or missing Edit on GitHub link');
}
if (!firstService.includes('href="/examples/http-lab.yaml"')) failures.push('first service page -> missing maintained example download');

const architecture = await readFile(join(root, 'concepts', 'architecture', 'index.html'), 'utf8');
if (!architecture.includes('class="runtime-architecture not-prose"')) {
  failures.push('runtime architecture page -> missing static architecture diagram');
}
if (architecture.includes('Rendering diagram') || architecture.includes('data-mermaid-chart')) {
  failures.push('runtime architecture page -> contains a client-rendered diagram placeholder');
}

const blueprint = await readFile(join(root, 'plugins', 'blueprint', 'index.html'), 'utf8');
if (!blueprint.includes('href="https://github.com/beelzebub-labs/beelzebub-plugin-blueprint"')) {
  failures.push('plugin blueprint page -> missing maintained repository link');
}
if (!blueprint.includes('id="beyond-beelzebub-runtime"')) {
  failures.push('plugin blueprint page -> missing Beyond Beelzebub Runtime section');
}

// Language switching: a translated page, an English fallback page, and the alternates that connect them.
const home = await readFile(join(root, 'index.html'), 'utf8');
if (!home.includes('<html lang="en"')) failures.push('home page -> missing lang="en"');
if (!home.includes(`<link rel="alternate" hreflang="it" href="${siteOrigin}/it"`)) {
  failures.push('home page -> missing hreflang alternate for a translated language');
}
const translatedHome = await readFile(join(root, 'it', 'index.html'), 'utf8');
if (!translatedHome.includes('<html lang="it"')) failures.push('translated home page -> missing lang="it"');
if (translatedHome.includes('data-untranslated-notice')) failures.push('translated home page -> rendered the English fallback');
if (!translatedHome.includes('href="/it/getting-started/installation"')) {
  failures.push('translated home page -> internal links leave the active language');
}
// A page served under a language is either translated or carries the English fallback notice, never neither.
const localizedPage = await readFile(join(root, 'it', 'concepts', 'architecture', 'index.html'), 'utf8');
const isFallback = localizedPage.includes('data-untranslated-notice');
if (isFallback !== localizedPage.includes('<div class="contents" lang="en">')) {
  failures.push('localized page -> English fallback notice and lang="en" content marker disagree');
}

// Translated headings pin the English ids (`## Titolo [#english-id]`) so anchors work in every language.
const headingIds = (html) => [...(html.match(/<article[\s\S]*<\/article>/)?.[0] ?? '').matchAll(/<h[2-6][^>]*\sid="([^"]+)"/g)]
  .map((match) => match[1]).join(' ');
const translationRoot = resolve(root, '..', 'content', 'i18n');
for (const language of await readdir(translationRoot)) {
  for (const file of await walk(join(translationRoot, language))) {
    if (!/\.(md|mdx)$/.test(file)) continue;
    const slug = relative(join(translationRoot, language), file).replace(/\.(md|mdx)$/, '').replace(/(^|\/)index$/, '');
    const english = await readFile(join(root, slug, 'index.html'), 'utf8');
    const translation = await readFile(join(root, language, slug, 'index.html'), 'utf8');
    if (headingIds(english) !== headingIds(translation)) {
      failures.push(`${language}/${slug || 'index'} -> heading ids differ from the English page`);
    }
  }
}

for (const route of [
  'index.html',
  '404.html',
  'zh/index.html',
  'api/search-index/zh.json',
  'api/search',
  'llms.txt',
  'llms-full.txt',
  'favicon.svg',
  'favicon.ico',
  'favicon-96x96.png',
  'apple-touch-icon.png',
  'logo.png',
  'site.webmanifest',
  'web-app-manifest-192x192.png',
  'web-app-manifest-512x512.png',
  'schemas/runtime-http.schema.json',
  'examples/http-lab.yaml',
]) {
  try { await readFile(join(root, route)); } catch { failures.push(`missing generated route: ${route}`); }
}

if (failures.length) {
  console.error(failures.map((failure) => `✗ ${failure}`).join('\n'));
  process.exit(1);
}
console.log('✓ generated pages, internal links, assets, search, schemas, examples, and machine-readable routes verified');
