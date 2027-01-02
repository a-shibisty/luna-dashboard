#!/usr/bin/env node
/**
 * The screenshots of the guides: resources/site/shot-<name>.<language>.webp
 * and .dark.webp, for every language of resources/content and both themes,
 * in one run. The pictures show a sample project ("Coffee Shop") this
 * script makes first, so it needs a fresh, empty Luna, not yours:
 *
 *   scripts/docs/run.sh                  starts such a Luna from the sources and runs this
 *
 * or, against services that already run (empty databases):
 *
 *   LUNA_DASHBOARD_URL=… LUNA_PAGES_URL=… LUNA_FILES_URL=… LUNA_FORMS_URL=… \
 *   LUNA_SERVICE_TOKEN=… node scripts/docs/screenshots.mjs [language...]
 *
 * LUNA_SERVICE_TOKEN is a token luna-pages, luna-files and luna-forms accept
 * on /internal/v1 (the dashboard's). CHROME is the browser (default: the
 * installed Google Chrome). Needs playwright-core: npm install in scripts/docs.
 *
 * A new language needs nothing here: its folder in resources/content is
 * enough. A new picture: one more shot(...) line below, and its name in a guide.
 */
import { readdirSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '..', '..');
const OUT = process.env.SHOTS_OUT || join(root, 'resources', 'site');
mkdirSync(OUT, { recursive: true });
const need = (k) => { const v = process.env[k]; if (!v) { console.error(`screenshots: ${k} is not set (see the head of this file)`); process.exit(2); } return v.replace(/\/$/, ''); };
const B = need('LUNA_DASHBOARD_URL'), PAGES = need('LUNA_PAGES_URL'), FILES = need('LUNA_FILES_URL'), FORMS = need('LUNA_FORMS_URL'), T = need('LUNA_SERVICE_TOKEN');
const asked = process.argv.slice(2);
const LANGS = asked.length ? asked : readdirSync(join(root, 'resources', 'content')).sort();
const THEMES = [['light', ''], ['dark', '.dark']];
const QUALITY = 0.85;

const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME, args: ['--no-sandbox'] } : { channel: 'chrome' });
const errors = [];
const ctx = async (locale) => { const c = await browser.newContext({ viewport: { width: 1280, height: 820 }, locale }); const p = await c.newPage(); p.on('pageerror', (e) => errors.push(e.message)); p.on('dialog', (d) => d.accept()); return p; };
const nav = (p, f) => Promise.all([p.waitForNavigation(), f()]);
const reg = async (p, name, email) => { await p.goto(B + '/register'); await p.fill('input[name=name]', name); await p.fill('input[name=email]', email);
  await p.fill('input[name=password]', 'secret-password'); await p.fill('input[name=password_confirmation]', 'secret-password'); await nav(p, () => p.click('form.card button')); };
const post = (p, path, fields) => p.evaluate(async ([path, fields]) => {
  const csrf = document.querySelector('input[name=_csrf]');
  const body = new URLSearchParams(fields); body.set(csrf.name, csrf.value);
  const r = await fetch(path, { method: 'POST', body, credentials: 'same-origin', redirect: 'follow' });
  return { status: r.status, url: r.url };
}, [path, fields]);
const svc = (base, app, method, path, body, form) => fetch(`${base}/internal/v1/apps/${app}${path}`, { method, headers: { Authorization: 'Bearer ' + T, ...(form ? {} : { 'Content-Type': 'application/json' }) }, body: form || (body ? JSON.stringify(body) : undefined) });
// PNG from the browser → WebP, in the browser too (no image library needed).
const converter = await (await browser.newContext()).newPage();
const webp = (png) => converter.evaluate(async ([b64, q]) => {
  const img = new Image(); img.src = 'data:image/png;base64,' + b64; await img.decode();
  const c = document.createElement('canvas'); c.width = img.naturalWidth; c.height = img.naturalHeight; c.getContext('2d').drawImage(img, 0, 0);
  return c.toDataURL('image/webp', q).split(',')[1];
}, [png.toString('base64'), QUALITY]);

// ---- the data, once
const bob = await ctx('en-US'); await reg(bob, 'Bohdan Melnyk', 'bohdan@example.com');
const cat = await ctx('en-US'); await reg(cat, 'Kateryna Shevchenko', 'kateryna@example.com');
const ann = await ctx('en-US'); await reg(ann, 'Anna Koval', 'anna@example.com');
await ann.goto(B + '/apps'); await ann.click('[data-dialog="new-project"]'); await ann.fill('#new-project input[name=name]', 'Coffee Shop');
await nav(ann, () => ann.click('#new-project button:not([data-close])'));
await ann.goto(B + '/scripts');
const app = await ann.locator('select[name=project] option').first().getAttribute('value');
// pages
const id = (n) => `aaaaaaaa-0000-4000-8000-${String(n).padStart(12, '0')}`;
const pages = [[1, 'Menu', 'menu', null], [2, 'Espresso', 'menu/espresso', 1], [3, 'Filter coffee', 'menu/filter', 1], [4, 'About us', 'about', null], [5, 'Contacts', 'contacts', null], [6, 'Blog', 'blog', null], [7, 'How we roast', 'blog/how-we-roast', 6]];
for (const [n, name, slug, parent] of pages) {
  const r = await svc(PAGES, app, 'PUT', `/editor/pages/${id(n)}`, { name, slug, parent_id: parent ? id(parent) : null });
  if (r.status >= 300) console.log('page', name, r.status, (await r.text()).slice(0, 120));
  if (n !== 5 && n !== 7) await svc(PAGES, app, 'POST', `/editor/pages/${id(n)}/publish`, { html: `<h1>${name}</h1>` });
}
// files
const up = async (name, mime, fields) => { const fd = new FormData(); for (const [k, v] of Object.entries(fields)) fd.append(k, v); fd.append('file', new Blob([name.repeat(40)], { type: mime }), name); const r = await svc(FILES, app, 'POST', '/files', null, fd); if (r.status >= 300) console.log('file', name, r.status, (await r.text()).slice(0, 120)); };
for (const n of ['logo.svg', 'hero.jpg', 'espresso.jpg', 'team.jpg']) await up(n, n.endsWith('svg') ? 'image/svg+xml' : 'image/jpeg', { origin: 'assets' });
const mk = async (name) => (await (await svc(FILES, app, 'POST', '/folders', { name })).json()).id;
const docs = await mk('Documents'); const inv = await mk('Invoices');
await up('menu-2027.pdf', 'application/pdf', { folder_id: docs, visibility: 'public' });
await up('price-list.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', { folder_id: docs });
await up('supplier-contract.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', { folder_id: docs });
await up('2026-12.pdf', 'application/pdf', { folder_id: inv }); await up('2027-01.pdf', 'application/pdf', { folder_id: inv });
// a form and submissions
await svc(FORMS, app, 'PUT', '/forms/contact', { name: 'Contact us', fields: [{ id: 'f1', type: 'text', name: 'name', label: 'Name' }, { id: 'f2', type: 'text', name: 'city', label: 'City' }] });
// members: Bohdan a content editor, Kateryna a designer
await ann.goto(B + `/apps/${app}/members`);
for (const [email, role] of [['bohdan@example.com', 'editor'], ['kateryna@example.com', 'designer']]) {
  await ann.fill('input[name=email]', email); await ann.selectOption('select[name=role]', role);
  await nav(ann, () => ann.locator('form:has(select[name=role]) button:not([type=button])').last().click());
}
// a team
await ann.goto(B + '/teams'); await ann.click('[data-dialog="new-team"]'); await ann.fill('#new-team input[name=name]', 'Roastery studio');
await nav(ann, () => ann.click('#new-team button:not([data-close])'));
const teamURL = new URL(ann.url()).pathname;
await nav(ann, () => ann.click('form[action$="/projects"] .tools button'));
await ann.fill('#team-member-form input[name=email]', 'kateryna@example.com'); await ann.selectOption('#team-member-form select[name=project_role]', 'designer');
await nav(ann, () => ann.click('#team-member-form .tools button'));
// the vault
await ann.goto(B + '/vault/setup');
await post(ann, '/vault/setup', { passphrase: 'correct horse battery', passphrase_confirmation: 'correct horse battery' });
await ann.goto(B + '/vault');
let r = await post(ann, '/vault', { project: app, name: 'Integrations', kind: 'server' });
const vaultURL = new URL(r.url).pathname;
r = await post(ann, vaultURL + '/secrets', { name: 'Payments API', kind: 'api_key', url: 'https://api.payments.example/v1', 'fk.0': 'token', 'fv.0': 'sk_live_example-0123456789', 'fs.0': '1' });
const secretURL = new URL(r.url).pathname;
await ann.goto(B + secretURL); await nav(ann, () => ann.click('.vault-use form button'));
// a script
await ann.goto(B + '/scripts');
r = await post(ann, '/scripts', { project: app, name: 'New order to the payment service' });
const scriptURL = new URL(r.url).pathname, sid = scriptURL.split('/').pop();
await ann.goto(B + scriptURL); await ann.waitForTimeout(1500);
const secrets = await ann.evaluate(async (path) => (await (await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json' } })).json()).secrets, `/apps/${app}/scripts-api/secrets`);
const graph = { name: 'Orders', type: 'flow', nodes: [
  { id: 'ev', type: 'trigger.event', pos: [60, 140], props: { event: 'forms.submission.created', filter: 'contact' } },
  { id: 'subs', type: 'luna.submissions.find', pos: [330, 60], props: { form_pick: 'contact', where: [{ left: 'data.city', op: 'equals', right: '{{item.data.values.city}}' }], order: [{ field: 'created_at', order: 'desc' }], limit: 5 } },
  { id: 'pay', type: 'http.request', pos: [330, 240], props: { method: 'POST', url: 'https://api.payments.example/v1/customers', body_type: 'json', body: { name: '{{item.data.values.name}}' }, retries: 3, auth: 'bearer', secret: secrets[0]?.id || '' } },
  { id: 'mail', type: 'mail.send', pos: [620, 240], props: { to: 'owner@example.com', subject: 'New order from {{item.body.name}}', text: 'Customer {{item.body.id}} was created.' } }],
  links: [{ from: ['ev', 'out'], to: ['subs', 'in'] }, { from: ['ev', 'out'], to: ['pay', 'in'] }, { from: ['pay', 'out'], to: ['mail', 'in'] }] };
const saved = await ann.evaluate(async ([path, graph]) => {
  const csrf = (document.documentElement.innerHTML.match(/"csrf":"([^"]+)"/) || [])[1];
  return (await fetch(path, { method: 'PUT', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf, 'If-Match': '"1"' }, body: JSON.stringify({ graph }) })).status;
}, [`/apps/${app}/scripts-api/${sid}`, graph]);
console.log('data ready; script saved:', saved, '| secrets:', secrets.length);

// ---- the pictures: every language, both themes
let written = 0;
for (const code of LANGS) {
  const p = await ctx(code);
  await p.goto(B + '/login'); await p.fill('input[name=email]', 'anna@example.com'); await p.fill('input[name=password]', 'secret-password'); await nav(p, () => p.click('form.card button'));
  await p.goto(B + `/prefs?lang=${code}&back=/apps`);
  const shown = await p.evaluate(() => document.documentElement.lang);
  if (shown !== code) { console.error(`screenshots: the dashboard has no language "${code}" (it answered in "${shown}")`); process.exitCode = 1; continue; }
  await post(p, '/vault/unlock', { passphrase: 'correct horse battery', back: secretURL });
  for (const [theme, suffix] of THEMES) {
    await p.goto(B + `/prefs?theme=${theme}&back=/apps`);
    const shot = async (name, path, prep) => {
      await p.goto(B + path); await p.waitForTimeout(700);
      if (prep) await prep();
      writeFileSync(join(OUT, `${name}.${code}${suffix}.webp`), Buffer.from(await webp(await p.screenshot()), 'base64'));
      written++;
    };
    await shot('shot-pages', `/pages?project=${app}`);
    await shot('shot-files', `/apps/${app}/files?view=grid`);
    await shot('shot-files-folder', `/apps/${app}/files?view=table&folder=${docs}`);
    await shot('shot-members', `/apps/${app}/members`);
    await shot('shot-team', teamURL);
    await shot('shot-vault', secretURL, async () => { await p.evaluate(() => document.querySelector('.vault-use')?.scrollIntoView({ block: 'center' })); });
    await shot('shot-script', scriptURL, async () => { await p.waitForTimeout(1800); const n = p.locator('[data-node-id="pay"], [data-id="pay"]').first(); if (await n.count()) { await n.click(); await p.waitForTimeout(600); } });
    await shot('shot-scripts', `/scripts?project=${app}`);
    console.log(code, theme, 'done');
  }
}
console.log(`${written} pictures in ${OUT}`);
if (errors.length) { console.error('page errors:', errors.slice(0, 5)); process.exitCode = 1; }
await browser.close();
