import { expect, test } from '@playwright/test';

test.use({ reducedMotion: 'reduce' });

for (const scheme of ['dark', 'light'] as const) {
  test(`页脚链接居中，像素箭头对齐主题按钮，窄屏保留触控空间（${scheme}）`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    for (const path of ['./zh/', './']) {
      await page.goto(path);
      await page.evaluate(() => document.fonts.ready);
      await expect(page.locator('.guide-link svg')).toBeVisible();
      await expect(page.locator('.repo')).toHaveAccessibleName(/GitHub/);
      await expect(page.locator('.back-top')).toHaveAccessibleName(/返回顶部|Back to top/);
      for (const width of [1280, 513, 390, 320]) {
        await page.setViewportSize({ width, height: 800 });
        const layout = await page.evaluate(async () => {
          scrollTo({ top: document.body.scrollHeight, behavior: 'instant' });
          await new Promise(requestAnimationFrame);
          const rect = (s: string) => document.querySelector(s)!.getBoundingClientRect();
          const links = [...document.querySelectorAll('.lakebed nav a')].map(a => a.getBoundingClientRect());
          const arrow = links.pop()!;
          const theme = rect('.topbar .theme-toggle');
          return {
            group: (links[0].left + links[3].right) / 2,
            offset: arrow.left + arrow.width / 2 - (theme.left + theme.width / 2),
            rows: new Set(links.map(r => r.top)).size,
            targets: [...links, arrow, rect('.repo')].every(r => r.width >= 44 && r.height >= 44),
            clear: links.every((r, i) => r.right < arrow.left && links.slice(i + 1).every(
              next => next.top >= r.bottom || next.left >= r.right)),
            repoText: rect('.repo span').width > 0,
            overflow: document.documentElement.scrollWidth > innerWidth,
          };
        });
        expect(layout).toMatchObject({
          rows: width <= 512 ? 2 : 1, targets: true, clear: true, repoText: width > 360, overflow: false,
        });
        expect(Math.abs(layout.group - width / 2)).toBeLessThan(1);
        expect(Math.abs(layout.offset)).toBeLessThan(1);
      }
    }
  });
}

test('吸顶栏左侧睡猫接替首屏睡猫，文档和 GitHub 同步右移，右侧控件保持原位', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto('./zh/');
  await page.evaluate(() => document.fonts.ready);
  const bar = page.locator('.topbar');
  const cat = bar.locator('.nav-cat');
  const links = () => bar.locator('.guide-link, .repo, .language, button').evaluateAll(
    items => items.map(item => item.getBoundingClientRect().x));
  const original = await links();
  await expect(cat).toBeHidden();
  await page.evaluate(() => {
    const bottom = document.querySelector('.mascot')!.getBoundingClientRect().bottom;
    scrollTo(0, bottom - document.querySelector('.topbar')!.clientHeight - 10);
  });
  await expect(cat).toBeHidden();
  await page.evaluate(() => scrollBy(0, 20));
  await expect(cat).toBeVisible();
  await expect(cat).toHaveAccessibleName('返回顶部');
  const shifted = await links();
  const offset = shifted[0] - original[0];
  expect(offset).toBeGreaterThanOrEqual(44);
  expect(shifted[1] - original[1]).toBe(offset);
  expect(shifted.slice(2)).toEqual(original.slice(2));
  expect((await cat.boundingBox())!.x).toBe(original[0]);
  await page.locator('#demo').evaluate(el => el.scrollIntoView());
  expect(await bar.evaluate(el => el.getBoundingClientRect().top)).toBe(0);
  expect(await page.locator('.window-bar').evaluate(el => el.getBoundingClientRect().top)).toBeGreaterThan(56);
  await expect(page.locator('.shortcut-bar')).toBeInViewport({ ratio: .99 });
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await expect(bar).toHaveAttribute('data-lake', '');
  await cat.press('Enter');
  await expect(page.locator('#top')).toBeFocused();
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
  await expect(cat).toBeHidden();
  expect(await links()).toEqual(original);
});

test('窄屏导航下滑收起、回滑恢复，往返安装与演示不遮挡工具栏', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await page.goto('./');
  const bar = page.locator('.topbar');
  const cat = bar.locator('.nav-cat');
  const bottom = () => bar.evaluate(el => el.getBoundingClientRect().bottom);
  await page.locator('.hero .secondary').click();
  await expect.poll(bottom).toBe(0);
  await expect(page.locator('.shortcut-bar')).toBeInViewport({ ratio: .99 });
  await page.evaluate(() => scrollBy(0, -50));
  await expect.poll(bottom).toBe(48);
  await expect(cat).toHaveAccessibleName('Back to top');
  const targets = await bar.locator('nav :is(a, button)').evaluateAll(items =>
    items.map(item => item.getBoundingClientRect().toJSON()));
  for (const [i, rect] of targets.entries()) {
    expect(rect.left).toBeGreaterThanOrEqual(targets[i - 1]?.right ?? 0);
    expect(rect.right).toBeLessThanOrEqual(320);
    expect(rect.width).toBeGreaterThanOrEqual(44);
  }
  await cat.click();
  await expect(cat).toBeHidden();
  await page.locator('.hero .primary').click();
  await expect(page.locator('#setup-title')).toBeInViewport({ ratio: 1 });
  await page.locator('.walkthrough').click();
  await expect.poll(bottom).toBe(48);
  expect(await page.locator('.window-bar').evaluate(el => el.getBoundingClientRect().top)).toBeGreaterThan(48);
  await expect(page.locator('.shortcut-bar')).toBeInViewport({ ratio: .99 });
  await page.evaluate(() => scrollTo(0, document.body.scrollHeight));
  await expect(bar).toHaveAttribute('data-lake', '');
  await expect.poll(bottom).toBe(48);
});

test('退出任务后刷新、切换语言都不再重播，直接打开任务地址仍会播放', async ({ page }) => {
  await page.clock.install();
  await page.goto('./zh/#demo/trace');
  await page.clock.runFor(9000);
  await page.locator('[data-dismiss]').click();
  await expect(page).toHaveURL(/#demo$/);
  await page.reload();
  await expect(page.locator('[data-tour=nodes]')).toBeVisible();
  await expect(page.locator('.tour-caption')).toBeHidden();
  await page.locator('[data-tour=nodes]').click();
  await page.clock.runFor(900);
  await page.locator('[data-tour=nodes]').click();
  await expect(page).toHaveURL(/#demo$/);
  await page.locator('[data-site-language]').click();
  await expect(page).toHaveURL(/\/lazyclash\/#demo$/);
  await expect(page.locator('.tour-caption')).toBeHidden();
});

for (const width of [390, 1366]) {
  test.describe(`演示任务 ${width}px`, () => {
    test.use({ viewport: { width, height: 800 }, hasTouch: width === 390 });
    test('播放中放大再还原，搜索内容、按键焦点和结果保持一致', async ({ page }) => {
      await page.clock.install();
      await page.goto('./zh/');
      await page.locator('.hero .secondary').click();
      await expect(page.locator('.tours')).toHaveAttribute('data-suggest', 'nodes');
      await page.locator('[data-tour=trace]').click();
      await page.clock.runFor(2050);
      const search = page.locator('[data-pane="4"] input[type="search"]');
      await expect(search).toHaveValue('github');
      const expand = page.locator('#expand');
      for (const open of [true, false]) {
        if (width === 390) await expand.tap();
        else await expand.click();
        await expect(page.locator('#demo-window')).toBeVisible({ visible: open });
        await expect(search).toBeFocused();
        await expect(page.locator('.tours')).toHaveAttribute('data-playing', 'trace');
      }
      await page.clock.runFor(6500);
      await expect(page.locator('.tour-result')).toContainText('DomainSuffix(github.com)');
      await expect(page.locator('[data-next]')).toBeFocused();
      await page.keyboard.press('Escape');
      await expect(page).toHaveURL(/#demo$/);
    });
  });
}

test('小屏特色、页脚和顶部导航都可用，设置可区分预览项', async ({ page }) => {
  for (const path of ['./zh/', './']) {
    await page.goto(path);
    await page.evaluate(() => document.fonts.ready);
    for (const width of [320, 375, 390, 540]) {
      await page.setViewportSize({ width, height: 800 });
      const links = page.locator('.facts a');
      await expect(links).toHaveCount(3);
      for (const link of await links.all()) await expect(link).toHaveAccessibleName(/.+/);
      expect(await page.locator('.facts .proof').evaluateAll(list => list.every(el =>
        el.scrollWidth <= el.clientWidth + 1))).toBe(true);
      const lines = await page.locator('.facts h2 + p').evaluateAll(items => items.map(el =>
        Math.round(el.scrollHeight / parseFloat(getComputedStyle(el).lineHeight))));
      expect(lines, path + ' ' + width).toHaveLength(3);
      for (const count of lines) expect(count, path + ' ' + width).toBeLessThanOrEqual(3);
    }
    await page.locator('#demo').press('7');
    await expect(page.locator('[data-setting=preview] small').first()).toHaveText(path === './zh/' ? '仅预览' : 'Preview');
    await expect(page.locator('[data-setting=theme] small')).toHaveCount(0);
    await page.locator('.back-top').click();
    await expect(page.locator('.topbar .guide-link')).toBeInViewport();
    await expect(page.locator('#top')).toBeFocused();
  }
});

test('四篇操作指南使用匹配语言的 PTY 截图，小屏可完整显示', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 780 });
  for (const path of ['zh/', '']) {
    for (const slug of ['proxy', 'shortcuts', 'subscriptions', 'troubleshoot']) {
      await page.goto('./' + path + 'guide/' + slug + '/');
      const image = page.locator('.sl-markdown-content img');
      await image.scrollIntoViewIfNeeded();
      await expect(image).toHaveAttribute('src', new RegExp(slug + '-' + (path === '' ? 'en' : 'zh-Hans')));
      await expect(image).toHaveAttribute('alt', /.+/);
      const source = await image.evaluate(el => (el as HTMLImageElement).src);
      await expect(page.locator('.guide-image')).toHaveJSProperty('href', source);
      await expect.poll(() => image.evaluate(el => (el as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
      await expect(image).toBeInViewport({ ratio: .99 });
    }
  }
});

test('从移动端直链和指南进入任务，导航让出放大按钮的点击区域', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const guide of [false, true]) {
    if (guide) {
      await page.goto('./zh/guide/start/');
      await page.locator('a[href$="#demo/nodes"]').click();
    } else await page.goto('./zh/#demo/nodes');
    await expect(page.locator('.tours')).toHaveAttribute('data-playing', 'nodes');
    const expand = page.locator('#expand');
    await expect.poll(() => expand.evaluate(button => {
      const { x, y, width, height } = button.getBoundingClientRect();
      return button.contains(document.elementFromPoint(x + width / 2, y + height / 2));
    })).toBe(true);
    await expand.click();
    await expect(page.locator('#demo-window')).toBeVisible();
    await expect(page.locator('.tours')).toHaveAttribute('data-playing', 'nodes');
  }
});
