#!/usr/bin/env node
/**
 * The diagram of Luna's layers for the guide "How Luna is built":
 * resources/site/architecture.<language>.svg and .dark.svg, one pair per
 * language of architecture.json.
 *
 *   node scripts/docs/architecture.mjs            every language
 *   node scripts/docs/architecture.mjs pl de      only these
 *
 * A new language: add its block to architecture.json (the same six layers
 * with the same number of boxes as "en") and run this again. No dependencies.
 */
import { readFileSync, writeFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const texts = JSON.parse(readFileSync(join(here, 'architecture.json'), 'utf8'));

// One colour per layer: [band, accent] in the light and in the dark picture.
const THEMES = {
  light: { suffix: '', page: '#ffffff', box: '#ffffff', title: '#111827', name: '#1f2937', text: '#4b5563', arrow: '#90a4ae',
    layers: [['#e3f2fd', '#1565c0'], ['#ede7f6', '#4527a0'], ['#e8f5e9', '#2e7d32'], ['#fff3e0', '#e65100'], ['#fce4ec', '#ad1457'], ['#eceff1', '#37474f']] },
  dark: { suffix: '.dark', page: '#121212', box: '#1e1e1e', title: '#f3f4f6', name: '#e5e7eb', text: '#aab1bb', arrow: '#607d8b',
    layers: [['#10263b', '#90caf9'], ['#211a3a', '#b39ddb'], ['#14291a', '#a5d6a7'], ['#33230f', '#ffb74d'], ['#351522', '#f48fb1'], ['#20272b', '#b0bec5']] },
};
const W = 1180, PAD = 24, LABEL = 176, GAP = 14;

const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
function wrap(text, width, size = 12) {
  const per = Math.max(8, Math.floor(width / (size * 0.56)));
  const lines = [];
  let cur = '';
  for (const w of text.split(' ')) {
    if (cur.length + w.length + (cur ? 1 : 0) <= per) cur = (cur + ' ' + w).trim();
    else { lines.push(cur); cur = w; }
  }
  if (cur) lines.push(cur);
  return lines;
}

function build(t, c) {
  const out = [];
  let y = 92;
  t.layers.forEach((layer, i) => {
    const [bg, fg] = c.layers[i % c.layers.length];
    const inner = W - 2 * PAD - LABEL - 16;
    const bw = (inner - GAP * (layer.nodes.length - 1)) / layer.nodes.length;
    const wrapped = layer.nodes.map((n) => wrap(n.text, bw - 24));
    const bh = 40 + 16 * Math.max(...wrapped.map((l) => l.length)) + 10;
    const h = bh + 28 + (layer.note ? 18 : 0);
    out.push(`<rect x="${PAD}" y="${y}" width="${W - 2 * PAD}" height="${h}" rx="14" fill="${bg}"/>`);
    wrap(layer.label, LABEL - 20, 14).forEach((line, k) =>
      out.push(`<text x="${PAD + 16}" y="${y + 30 + k * 18}" font-size="14" font-weight="600" fill="${fg}">${esc(line)}</text>`));
    out.push(`<text x="${PAD + 16}" y="${y + h - 14}" font-size="11" fill="${fg}" opacity=".7">${i + 1}</text>`);
    let x = PAD + LABEL;
    layer.nodes.forEach((n, j) => {
      out.push(`<rect x="${x.toFixed(1)}" y="${y + 14}" width="${bw.toFixed(1)}" height="${bh}" rx="10" fill="${c.box}" stroke="${fg}" stroke-opacity=".35"/>`);
      out.push(`<text x="${(x + 12).toFixed(1)}" y="${y + 38}" font-size="13.5" font-weight="600" fill="${c.name}">${esc(n.name)}</text>`);
      wrapped[j].forEach((line, k) =>
        out.push(`<text x="${(x + 12).toFixed(1)}" y="${y + 58 + k * 16}" font-size="12" fill="${c.text}">${esc(line)}</text>`));
      x += bw + GAP;
    });
    if (layer.note) out.push(`<text x="${PAD + LABEL}" y="${y + bh + 32}" font-size="11.5" font-style="italic" fill="${fg}">${esc(layer.note)}</text>`);
    y += h;
    if (i < t.layers.length - 1) {
      out.push(`<path d="M${W / 2} ${y + 3} v14 m-6 -7 l6 7 l6 -7" fill="none" stroke="${c.arrow}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`);
      y += 22;
    }
  });
  const H = y + PAD;
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="${esc(t.title)}" font-family="Roboto, 'Segoe UI', Helvetica, Arial, sans-serif">` +
    `<rect width="${W}" height="${H}" fill="${c.page}"/><text x="${PAD}" y="42" font-size="24" font-weight="500" fill="${c.title}">${esc(t.title)}</text>` +
    `<text x="${PAD}" y="68" font-size="13.5" fill="${c.text}">${esc(t.subtitle)}</text>${out.join('')}</svg>\n`;
}

const asked = process.argv.slice(2);
const langs = asked.length ? asked : Object.keys(texts);
let failed = false;
for (const lang of langs) {
  const t = texts[lang];
  if (!t) { console.error(`architecture: no texts for "${lang}" in architecture.json`); failed = true; continue; }
  const shape = (x) => x.layers.map((l) => l.nodes.length).join(',');
  if (shape(t) !== shape(texts.en)) { console.error(`architecture: "${lang}" has other layers or boxes than "en" (${shape(t)} against ${shape(texts.en)})`); failed = true; continue; }
  for (const c of Object.values(THEMES)) {
    const name = `architecture.${lang}${c.suffix}.svg`;
    writeFileSync(join(root, 'resources', 'site', name), build(t, c));
    console.log('written', name);
  }
}
// A language the guides have and the diagram does not is worth a word.
for (const lang of readdirSync(join(root, 'resources', 'content'))) {
  if (!texts[lang]) { console.error(`architecture: the guides have "${lang}", architecture.json does not`); failed = true; }
}
process.exit(failed ? 1 : 0);
