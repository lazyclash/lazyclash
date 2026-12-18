import { expect, test } from '@playwright/test';

test('首页和指南初始配色直接就绪，切换时图标与背景渐变，连点可反向', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'no-preference' });
  for (const path of ['./zh/', './zh/guide/start/']) {
    await page.goto(path);
    const root = page.locator('html');
    const button = page.locator('header .theme-toggle');
    await expect(root).not.toHaveAttribute('data-theme-shift');
    await expect(button.locator('.sun')).toHaveCSS('opacity', '1');
    await expect(button.locator('.moon')).toHaveCSS('opacity', '0');
    const motion = await button.evaluate((el: HTMLButtonElement) => {
      const transitions = (target: Element) => target.getAnimations().filter(a => a instanceof CSSTransition);
      const before = getComputedStyle(document.body).backgroundColor;
      el.click();
      const background = transitions(document.body).find(a => a.transitionProperty === 'background-color')!;
      background.currentTime = Number(background.effect!.getTiming().duration) / 2;
      const halfway = getComputedStyle(document.body).backgroundColor;
      const icons = ['.sun', '.moon'].map(selector =>
        transitions(el.querySelector(selector)!).map(a => a.transitionProperty));
      const terminal = document.querySelector('.terminal');
      const demo = terminal && transitions(terminal).some(a => a.transitionProperty === 'background-color');
      el.click();
      return { before, halfway, icons, demo };
    });
    expect(motion.halfway).not.toBe(motion.before);
    for (const icon of motion.icons) expect(icon).toEqual(expect.arrayContaining(['opacity', 'transform']));
    if (path === './zh/') expect(motion.demo).toBe(true);
    await expect(root).toHaveAttribute('data-theme', 'dark');
    await expect(root).not.toHaveAttribute('data-theme-shift');
    await expect(page.locator('body')).toHaveCSS('background-color', motion.before);
  }
});

test('导航在同一帧跟随睡猫的遮挡比例，反向滚动时不追赶上一个位置', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const samples = await page.evaluate(async () => {
    await document.fonts.ready;
    const bar = document.querySelector('.topbar')!;
    const shortcut = bar.querySelector('.nav-cat')!;
    const docs = bar.querySelector('.guide-link')!;
    const origin = docs.getBoundingClientRect().left;
    const distance = shortcut.clientWidth + parseFloat(getComputedStyle(bar.querySelector('nav')!).columnGap);
    const cat = document.querySelector('.mascot')!.getBoundingClientRect();
    const samples = [];
    for (const progress of [.25, .5, 1, .75, .25, 0]) {
      scrollTo({ top: cat.top - bar.clientHeight + cat.height * progress, behavior: 'instant' });
      await new Promise(requestAnimationFrame);
      samples.push({
        progress, opacity: Number(getComputedStyle(shortcut).opacity),
        shift: (docs.getBoundingClientRect().left - origin) / distance,
      });
    }
    return samples;
  });
  for (const { progress, opacity, shift } of samples) {
    expect(Math.abs(opacity - progress)).toBeLessThan(.02);
    expect(Math.abs(shift - progress)).toBeLessThan(.02);
  }
});

test('两个小 Z 在呼吸后半程继续回落，离开首屏后呼吸和小 Z 一同暂停', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const cat = page.locator('.sleepcat');
  const states = () => cat.evaluate(mark => mark.getAnimations({ subtree: true }).map(a => a.playState));
  await expect.poll(states).toEqual(['running', 'running', 'running']);
  const positions = await cat.evaluate(mark => {
    const at = (time: number) => {
      for (const a of mark.getAnimations({ subtree: true })) a.currentTime = time;
      return [mark, mark.querySelector('.sleep-z')!].map(el => getComputedStyle(el, '::after').translate);
    };
    return [at(2800), at(3600)];
  });
  for (const i of [0, 1]) expect(positions[0][i]).not.toBe(positions[1][i]);
  await page.evaluate(() => scrollTo({ top: document.body.scrollHeight, behavior: 'instant' }));
  await expect.poll(states).toEqual(['paused', 'paused', 'paused']);
  await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
  await expect.poll(states).toEqual(['running', 'running', 'running']);
});

test('睡猫随滚动交接，导航和日月共享湖景过渡，减少动态效果时立即换色', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  await page.evaluate(async () => {
    await document.fonts.ready;
    const cat = document.querySelector('.mascot')!.getBoundingClientRect();
    scrollTo({ top: cat.top + cat.height / 2 - document.querySelector('.topbar')!.clientHeight, behavior: 'instant' });
  });
  const shortcut = page.locator('.nav-cat');
  await expect.poll(() => shortcut.evaluate(el => Number(getComputedStyle(el).opacity))).toBeCloseTo(.5, 1);
  await page.evaluate(() => scrollTo({ top: document.body.scrollHeight, behavior: 'instant' }));
  await expect(shortcut).toHaveCSS('opacity', '1');
  const root = page.locator('html');
  const bar = page.locator('.topbar');
  await expect(bar).toHaveAttribute('data-lake', '');
  const y = await page.evaluate(() => scrollY);
  await bar.locator('.theme-toggle').click();
  await expect(root).toHaveAttribute('data-theme-shift', 'lake');
  await expect(root).toHaveAttribute('data-theme', 'light');
  expect(await page.evaluate(() => scrollY)).toBe(y);
  await page.locator('[data-sky-toggle]').click();
  await expect(root).toHaveAttribute('data-theme', 'dark');
  await expect(root).not.toHaveAttribute('data-theme-shift');
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'night');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await bar.locator('.theme-toggle').click();
  await expect(root).not.toHaveAttribute('data-theme-shift');
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'day');
  expect(await bar.evaluate(el => el.getAnimations({ subtree: true }).length)).toBe(0);
});

test('手动离开原锚点后切换语言，按当前章节的阅读比例恢复位置', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('./zh/guide/start/#安装-lazyclash');
  await page.evaluate(async () => {
    await document.fonts.ready;
    const top = (id: string) => document.getElementById(id)!.getBoundingClientRect().top;
    scrollBy(0, (top('安装位置与-path') + top('升级客户端')) / 2);
  });
  await page.locator('header [data-site-language]').click();
  await expect(page).toHaveURL(/\/lazyclash\/guide\/start\/#install-location-and-path$/);
  await expect.poll(() => page.evaluate(() => {
    const top = (id: string) => document.getElementById(id)!.getBoundingClientRect().top;
    return Math.abs(top('install-location-and-path') + top('update-the-client'));
  })).toBeLessThan(4);
  await page.goto('./zh/#demo');
  await page.locator('#install').evaluate(el => el.scrollIntoView());
  await page.locator('header [data-site-language]').click();
  await expect(page).toHaveURL(/\/lazyclash\/#install$/);
});

test('湖边换色先恢复安装区的对比度，天空继续经过黄昏', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'no-preference' });
  await page.goto('./zh/#lake');
  const toggle = page.locator('[data-sky-toggle]');
  await expect(toggle).toBeInViewport();
  await expect(page.locator('.topbar')).toHaveAttribute('data-lake', '');
  const times = await toggle.evaluate((button: HTMLButtonElement) => {
    button.click();
    return document.body.getAnimations().filter(a => a instanceof CSSTransition)
      .filter(a => a.transitionProperty === 'background-color')
      .map(a => a.effect!.getTiming().duration);
  });
  expect(times).toEqual([450]);
  await expect(toggle).toHaveAttribute('data-moving', '');
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(248, 250, 251)');
  await expect(toggle).not.toHaveAttribute('data-moving');
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'day');
});

test('从首屏开始演示时逐步滚动，滚轮接管后不会继续模拟操作', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('./zh/');
  const entry = await page.evaluate(async () => {
    await document.fonts.ready;
    const demo = document.querySelector<HTMLElement>('#demo')!;
    const terminal = demo.querySelector<HTMLElement>('.terminal')!;
    const width = terminal.getBoundingClientRect().width;
    demo.querySelector<HTMLButtonElement>('[data-tour=nodes]')!.click();
    return { before: width, after: terminal.getBoundingClientRect().width, scroll: scrollY };
  });
  expect(entry.scroll).toBe(0);
  expect(entry.after).toBeCloseTo(entry.before, 0);
  await expect.poll(() => page.evaluate(() => scrollY)).toBeGreaterThan(0);
  await page.mouse.wheel(0, -100);
  await expect(page.locator('.tours')).not.toHaveAttribute('data-playing');
  await expect(page.locator('.tour-caption')).toBeHidden();
});

test('首次引导的湖水跟随播放，暂停和减少动态效果时保持静止', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.clock.install({ time: new Date('2026-12-01T10:00:00Z') });
  await page.clock.pauseAt(new Date('2026-12-01T10:00:01Z'));
  await page.goto('./zh/#demo/start');
  await page.clock.runFor(850);
  const lake = page.locator('.first-lake');
  await expect(lake).toBeInViewport();
  const frame = () => lake.evaluate((canvas: HTMLCanvasElement) => {
    const pixels = canvas.getContext('2d')!.getImageData(0, 48, canvas.width, canvas.height - 48).data;
    return pixels.reduce((hash, pixel) => (Math.imul(hash, 31) + pixel) | 0, 0);
  });
  const initial = await frame();
  await page.clock.runFor(450);
  expect(await frame()).not.toBe(initial);
  const pause = page.locator('[data-tour-pause]');
  await pause.click();
  const paused = await frame();
  await page.clock.runFor(3000);
  expect(await frame()).toBe(paused);
  await pause.click();
  await page.clock.runFor(400);
  expect(await frame()).not.toBe(paused);

  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.reload();
  await page.clock.runFor(1000);
  await expect(lake).toBeVisible();
  const still = await frame();
  await page.clock.runFor(600);
  expect(await frame()).toBe(still);
});

test('窄屏演示任务可中途反向，折叠后恢复完整的按钮和焦点', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const toggle = page.locator('.tour-toggle');
  const toolbar = page.locator('.window-bar');
  const height = await toolbar.evaluate((el: HTMLElement) => el.offsetHeight);
  const partial = await toggle.evaluate((button: HTMLButtonElement) => {
    button.click();
    const bar = button.closest<HTMLElement>('.window-bar')!;
    const motion = bar.getAnimations()[0];
    motion.currentTime = 90;
    const middle = bar.offsetHeight;
    button.click();
    return middle;
  });
  expect(partial).toBeGreaterThan(height);
  await expect(toolbar).not.toHaveAttribute('data-folding');
  await expect(page.locator('.tours')).toBeHidden();
  expect(await toolbar.evaluate((el: HTMLElement) => el.offsetHeight)).toBe(height);
  await toggle.click();
  await expect(toolbar).not.toHaveAttribute('data-folding');
  expect(await toolbar.evaluate((el: HTMLElement) => el.offsetHeight)).toBeGreaterThan(partial);
  await expect(page.locator('.tours button:visible')).toHaveCount(4);
  const expand = page.locator('#expand');
  await expand.click();
  await page.keyboard.press('Escape');
  await expect(page.locator('#demo-window')).toBeHidden();
  await expect(expand).toBeFocused();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
});

test('湖景在关键帧之间绘制水波和渐变，低动态模式下立即静止', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'no-preference' });
  await page.clock.install({ time: new Date('2026-01-01T00:00:00Z') });
  await page.goto('./zh/#lake');
  await expect(page.locator('.land canvas')).toBeInViewport();
  await page.clock.pauseAt(new Date('2026-01-01T00:00:10Z'));
  await page.clock.runFor(64);
  const sample = () => page.evaluate(() => {
    const canvas = document.querySelector<HTMLCanvasElement>('.water canvas')!;
    const data = canvas.getContext('2d')!.getImageData(0, 0, canvas.width, canvas.height).data;
    let water = 0;
    for (const value of data) water = (Math.imul(water, 31) + value) | 0;
    const sky = document.querySelector<HTMLElement>('.shore')!.style.getPropertyValue('--sky');
    return { water, sky };
  });
  const waves = new Set<number>();
  for (let i = 0; i < 10; i++) {
    await page.clock.runFor(40);
    waves.add((await sample()).water);
  }
  expect(waves.size).toBeGreaterThan(7);
  await page.evaluate(() => document.querySelector<HTMLButtonElement>('[data-sky-toggle]')!.click());
  const skies = new Set<string>();
  for (let i = 0; i < 20; i++) {
    await page.clock.runFor(20);
    skies.add((await sample()).sky);
  }
  expect(skies.size).toBeGreaterThan(14);
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'night');
  await page.clock.runFor(800);
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'day');
  // The browser dispatches the media query change outside Playwright's clock.
  await page.evaluate(() => {
    matchMedia('(prefers-reduced-motion: reduce)').addEventListener('change', () => {
      document.body.dataset.motionChanged = '';
    }, { once: true });
  });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(page.locator('body')).toHaveAttribute('data-motion-changed', '');
  const still = await sample();
  await page.clock.runFor(500);
  expect(await sample()).toEqual(still);
});
