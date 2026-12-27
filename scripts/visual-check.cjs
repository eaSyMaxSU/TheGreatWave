#!/usr/bin/env node
'use strict';

// Optional browser QA; no packages are added to the renderer's dependencies.
//   node scripts/visual-check.cjs [/tmp/tgw-visual [extra.svg ...]]
// TGW_VISUAL_STRICT=1 makes readability warnings fail the run as well.
// Set PLAYWRIGHT_MODULE to an installed Playwright module/package path and
// BROWSER_EXECUTABLE to a Chromium-family executable when using local installs.

const fs = require('node:fs/promises');
const path = require('node:path');

function escapeHtml(value) {
  return value.replace(/[&<>"']/g, character => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[character]);
}

// Runs in Chromium after the SVG's fonts have loaded.
async function inspectLabels() {
  const svg = document.querySelector('body > svg');
  const canvas = svg.getBoundingClientRect();
  const tolerance = 1.5; // CSS pixels, independent of device scale.
  const outside = [];
  const warnings = [];
  const labels = [];
  let clippedText = 0;
  for (const text of svg.querySelectorAll('text')) {
    // A label includes its own spans; do not compare it with its children.
    if (!text.textContent.trim() || text.parentElement.closest('text, defs, clipPath, symbol')) continue;
    const bounds = text.getBoundingClientRect();
    if (!bounds.width || !bounds.height || !text.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
    const box = {
      text: text.textContent,
      x: bounds.left - canvas.left,
      y: bounds.top - canvas.top,
      width: bounds.width,
      height: bounds.height,
    };
    labels.push({ text, box });
    // A waveform viewport may crop a bus or node label intentionally. Exempt
    // it only from the outer bounds check, not the readability checks.
    let clipped = false;
    for (let parent = text; parent && parent !== svg; parent = parent.parentElement) {
      if (getComputedStyle(parent).clipPath !== 'none') {
        clipped = true;
        break;
      }
    }
    if (clipped) clippedText++;
    else if (bounds.left < canvas.left - tolerance || bounds.top < canvas.top - tolerance ||
             bounds.right > canvas.right + tolerance || bounds.bottom > canvas.bottom + tolerance) {
      outside.push(box);
    }
  }

  // Only rasterize candidates. Preserve the label's transforms, inherited
  // typography and clips, but not the opaque paper or other graphics.
  const definitions = svg.querySelectorAll('defs, clipPath:not(defs *), style:not(defs *)');
  async function imageOf(label) {
    if (label.image) return label.image;
    let branch = label.text.cloneNode(true);
    for (let parent = label.text.parentElement; parent !== svg; parent = parent.parentElement) {
      const group = parent.cloneNode(false);
      group.append(branch);
      branch = group;
    }
    const isolated = svg.cloneNode(false);
    for (const def of definitions) isolated.append(def.cloneNode(true));
    isolated.append(branch);
    const image = new Image();
    image.src = `data:image/svg+xml,${encodeURIComponent(new XMLSerializer().serializeToString(isolated))}`;
    await image.decode();
    label.image = image;
    return image;
  }

  // Intersect actual glyph ink, not font boxes: whitespace, rotated text
  // and clipped-away portions of labels must not trigger collisions.
  const ctx = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const scale = window.devicePixelRatio;
  async function hasInk(a, b = a) {
    const left = Math.floor(Math.max(a.box.x, b.box.x, 0) * scale);
    const top = Math.floor(Math.max(a.box.y, b.box.y, 0) * scale);
    const right = Math.ceil(Math.min(a.box.x + a.box.width, b.box.x + b.box.width, canvas.width) * scale);
    const bottom = Math.ceil(Math.min(a.box.y + a.box.height, b.box.y + b.box.height, canvas.height) * scale);
    if (right <= left || bottom <= top) return false;
    ctx.canvas.width = right - left;
    ctx.canvas.height = bottom - top;
    ctx.setTransform(scale, 0, 0, scale, -left, -top);
    ctx.drawImage(await imageOf(a), 0, 0, canvas.width, canvas.height);
    if (a !== b) {
      ctx.globalCompositeOperation = 'source-in';
      ctx.drawImage(await imageOf(b), 0, 0, canvas.width, canvas.height);
    }
    const pixels = ctx.getImageData(0, 0, ctx.canvas.width, ctx.canvas.height).data;
    // Ignore pairs whose only shared pixels are antialiased fringes.
    const minimumAlpha = a === b ? 1 : 64;
    for (let i = 3; i < pixels.length; i += 4) {
      if (pixels[i] >= minimumAlpha) return true;
    }
    return false;
  }

  // Measure in SVG user units with the same fonts and shaping, never from
  // the width of the visible crop or the screen box of a rotated label.
  // Spacing alone cannot compress a single character.
  const constrained = labels.filter(({ text }) => text.hasAttribute('textLength') &&
    (text.getAttribute('lengthAdjust') === 'spacingAndGlyphs' || text.getNumberOfChars() > 1));
  for (const label of constrained) {
    label.probe = label.text.cloneNode(true);
    label.probe.removeAttribute('textLength');
    label.text.after(label.probe);
  }
  for (const label of constrained) label.naturalWidth = label.probe.getComputedTextLength();
  for (const label of constrained) label.probe.remove();
  for (const label of constrained) {
    const { box, text, naturalWidth } = label;
    // Chromium reports the unadjusted glyph advance for spacing-only text.
    // Compare the requested length and cutoff at SVGLength's float precision.
    const textLength = text.textLength.baseVal.value;
    if (textLength < Math.fround(naturalWidth * 0.8) && await hasInk(label)) {
      warnings.push({ type: 'compression', label: box, textLength, naturalWidth, ratio: textLength / naturalWidth });
    }
  }

  labels.sort((a, b) => a.box.x - b.box.x);
  for (const [i, a] of labels.entries()) {
    for (let j = i + 1; j < labels.length; j++) {
      const b = labels[j];
      if (b.box.x >= a.box.x + a.box.width) break;
      if (b.box.y >= a.box.y + a.box.height || a.box.y >= b.box.y + b.box.height) continue;
      if (await hasInk(a, b)) warnings.push({ type: 'collision', labels: [a.box, b.box] });
    }
  }
  const checkedText = labels.length - clippedText;
  return { width: canvas.width, height: canvas.height, checkedText, clippedText, outside, warnings };
}

async function main(outputDirectory = process.argv[2] || '/tmp/tgw-visual', extras = process.argv.slice(3)) {
  const directory = path.resolve(outputDirectory);
  const fixturesDirectory = path.resolve(__dirname, '../tests/fixtures');
  const names = (await fs.readdir(fixturesDirectory)).filter(name => name.endsWith('.svg')).sort();
  const fixtures = await Promise.all(names.map(async name => ({
    name,
    source: await fs.readFile(path.join(fixturesDirectory, name), 'utf8'),
  })));
  for (const extra of extras) {
    fixtures.push({
      name: path.basename(extra),
      source: await fs.readFile(extra, 'utf8'),
    });
  }
  if (!fixtures.length) throw new Error(`No SVG fixtures in ${fixturesDirectory}`);
  const playwright = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
  const browser = await playwright.chromium.launch({
    headless: true,
    ...(process.env.BROWSER_EXECUTABLE ? { executablePath: process.env.BROWSER_EXECUTABLE } : {}),
  });
  const strict = process.env.TGW_VISUAL_STRICT === '1';
  const warnings = [];
  const failures = [];
  const results = [];
  await fs.mkdir(directory, { recursive: true });
  try {
    const validationContext = await browser.newContext();
    const validationPage = await validationContext.newPage();
    const owners = new Map();
    for (const fixture of fixtures) {
      const result = await validationPage.evaluate(source => {
        const document = new DOMParser().parseFromString(source, 'image/svg+xml');
        const parserError = document.querySelector('parsererror');
        if (parserError) return { errors: [parserError.textContent.trim()], ids: [] };
        const svg = document.documentElement;
        if (svg.localName !== 'svg' || svg.namespaceURI !== 'http://www.w3.org/2000/svg') {
          return { errors: ['Root must be an SVG element in the SVG namespace'], ids: [] };
        }
        const errors = [];
        const ids = new Set();
        for (const element of document.querySelectorAll('[id]')) {
          const id = element.id;
          if (ids.has(id)) errors.push(`Duplicate id within document: ${id}`);
          ids.add(id);
        }
        const checkReferences = value => {
          for (const match of value.matchAll(/url\(\s*["']?#([^"')\s]+)["']?\s*\)/g)) {
            if (!ids.has(match[1])) errors.push(`Unresolved local paint/clip reference: #${match[1]}`);
          }
        };
        for (const element of document.querySelectorAll('*')) {
          for (const attribute of element.attributes) {
            checkReferences(attribute.value);
            if (attribute.localName === 'href' && attribute.value.startsWith('#')) {
              if (!ids.has(attribute.value.slice(1))) errors.push(`Unresolved href: ${attribute.value}`);
            }
            if (attribute.localName === 'aria-labelledby') {
              for (const id of attribute.value.trim().split(/\s+/)) {
                if (!ids.has(id)) errors.push(`Unresolved accessible label: #${id}`);
              }
            }
          }
          if (element.localName === 'style') checkReferences(element.textContent);
        }
        return {
          errors,
          ids: [...ids],
          paths: document.querySelectorAll('path').length,
          patterns: document.querySelectorAll('pattern').length,
          elements: document.querySelectorAll('*').length,
        };
      }, fixture.source);
      for (const error of result.errors) failures.push(`${fixture.name}: ${error}`);
      for (const id of result.ids) {
        const owner = owners.get(id);
        // An extra CLI render may differ from a snapshot only by its final newline.
        if (owner && owner.source.trimEnd() !== fixture.source.trimEnd()) {
          failures.push(`${fixture.name}: id ${id} collides with different document ${owner.name}`);
        } else if (!owner) {
          owners.set(id, fixture);
        }
      }
      results.push({ name: fixture.name, ...result, bytes: Buffer.byteLength(fixture.source), scales: [] });
    }
    await validationContext.close();

    for (const scale of [1, 2]) {
      const context = await browser.newContext({
        viewport: { width: 1600, height: 1200 },
        deviceScaleFactor: scale,
        colorScheme: 'light',
        reducedMotion: 'reduce',
      });
      const page = await context.newPage();
      for (const [index, fixture] of fixtures.entries()) {
        if (results[index].errors.length) continue;
        await page.setContent(`<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;padding:0;background:#fff}body>svg{display:block}</style></head><body>${fixture.source}</body></html>`);
        await page.evaluate(() => document.fonts.ready);
        const { warnings: issues, ...layout } = await page.evaluate(inspectLabels);
        for (const issue of issues) warnings.push({ fixture: fixture.name, scale, ...issue });
        for (const text of layout.outside) {
          failures.push(`${fixture.name} at ${scale}x: text outside canvas: ${JSON.stringify(text)}`);
        }
        if (!(layout.width > 0 && layout.height > 0)) {
          failures.push(`${fixture.name} at ${scale}x: empty canvas`);
        } else {
          await page.locator('body > svg').screenshot({
            path: path.join(directory, `${path.basename(fixture.name, '.svg')}@${scale}x.png`),
            animations: 'disabled',
            scale: 'device',
          });
        }
        results[index].scales.push({ scale, ...layout });
      }
      await context.close();
    }

    const galleryContext = await browser.newContext({
      viewport: { width: 1200, height: 1000 },
      deviceScaleFactor: 1,
      colorScheme: 'light',
      reducedMotion: 'reduce',
    });
    const galleryPage = await galleryContext.newPage();
    const gallery = fixtures.map(fixture => `<section><h2>${escapeHtml(fixture.name)}</h2>${fixture.source}</section>`).join('');
    await galleryPage.setContent(`<!doctype html><html><head><meta charset="utf-8"><style>body{margin:24px;background:#eef1f5;font:13px system-ui}section{background:#fff;padding:20px;margin-bottom:20px;border-radius:8px;width:max-content;max-width:calc(100% - 40px)}h2{font-size:12px;letter-spacing:1px;color:#64748b;margin:0 0 18px}section>svg{display:block;max-width:100%;height:auto}</style></head><body>${gallery}</body></html>`);
    await galleryPage.evaluate(() => document.fonts.ready);
    await galleryPage.screenshot({ path: path.join(directory, 'gallery.png'), fullPage: true, animations: 'disabled' });
    await galleryContext.close();
  } finally {
    await browser.close();
  }
  const report = { browser: browser.browserType().name(), fixtures: results, strict, warnings, failures };
  await fs.writeFile(path.join(directory, 'report.json'), `${JSON.stringify(report, null, 2)}\n`);
  console.log(`${fixtures.length} SVG fixtures checked at 1x and 2x; screenshots and report: ${directory}`);
  if (warnings.length) console.warn(`${warnings.length} readability warning(s); see report.json for labels and measurements.`);
  if (failures.length || (strict && warnings.length)) {
    for (const failure of failures) console.error(failure);
    throw new Error(`Visual validation failed with ${failures.length + (strict ? warnings.length : 0)} issue(s)`);
  }
  console.log('XML, fragment references, document IDs, and unclipped text bounds passed.');
  return report;
}

module.exports = { main };
if (require.main === module) {
  main().catch(error => {
    console.error(error.stack || error.message);
    process.exitCode = 1;
  });
}
