// Render from a local preview so the card always uses the actual hero and PTY assets.
import { mkdir, readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';
import sharp from 'sharp';

const site = new URL(process.argv[2] ?? 'http://127.0.0.1:4321/lazyclash/');
const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL });
try {
  for (const locale of ['zh/', 'en/']) {
    const page = await browser.newPage({
      viewport: { width: 1200, height: 630 }, deviceScaleFactor: 2,
      reducedMotion: 'reduce', colorScheme: 'dark',
    });
    const response = await page.goto(new URL(locale, site).href);
    if (!response.ok()) throw new Error(response.statusText());
    const asset = locale === 'en/' ? '../src/assets/overview-en.png' : '../../docs/images/overview.png';
    const overview = await readFile(new URL(asset, import.meta.url));
    await page.evaluate(async (data) => {
      const hero = document.querySelector('.hero');
      hero.querySelector('.actions').remove();
      const preview = new Image();
      preview.src = 'data:image/png;base64,' + data;
      await preview.decode();
      document.body.replaceChildren(hero, preview);
      await Promise.all([...document.images].map(img => img.decode()));
    }, overview.toString('base64'));
    await page.addStyleTag({ content: `
      body {
        display: grid;
        grid-template-columns: 520px 636px;
        align-items: center;
        height: 630px;
        overflow: hidden;
        background: radial-gradient(ellipse at 72% 60%, #2b4a6b, transparent 61%), var(--page);
      }
      body .hero { padding: 0; width: 100%; }
      .hero .wordmark.sleepcat { font-size: 88px; margin-bottom: 42px; }
      .hero h1 { font-size: 35px; }
      .hero h1:lang(en) { font-size: 32px; }
      .hero .intro p { font-size: 21px; }
      .hero .intro p:lang(en) { font-size: 19px; }
      body > img {
        width: 100%;
        border-radius: 16px;
        outline: 1px solid #82beff55;
        box-shadow: 0 28px 58px -18px #040c1caa;
      }
    ` });
    await page.evaluate(() => document.fonts.ready);
    const folder = new URL('../public/' + locale, import.meta.url);
    await mkdir(folder, { recursive: true });
    await sharp(await page.screenshot()).resize(1200, 630).png().toFile(fileURLToPath(new URL('share.png', folder)));
    await page.close();
  }
} finally {
  await browser.close();
}
