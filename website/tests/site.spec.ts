import { expect, test, type Locator, type Page } from '@playwright/test';

const viewportWidths = [320, 390, 768, 784, 785, 865, 1024, 1440];

test.beforeEach(async ({ page }) => {
  await page.goto('./zh/');
});

test('未选择配色时跟随系统，手动选择后跨页面保留偏好', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'light' });
  await page.reload();
  const root = page.locator('html');
  await expect(root).toHaveAttribute('data-theme', 'light');
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(root).toHaveAttribute('data-theme', 'dark');
  await page.getByRole('button', { name: '切换到浅色模式' }).click();
  await page.emulateMedia({ colorScheme: 'light' });
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(root).toHaveAttribute('data-theme', 'light');
  await page.goto('./guide/start/');
  await expect(root).toHaveAttribute('data-theme', 'light');
});

test('首页标题带项目名，页面用纯色背景，切换主题后文档沿用同一配色', async ({ page }) => {
  await expect(page.getByRole('heading', { level: 1 })).toHaveAccessibleName(/^lazyclash：\s*终端里的 Mihomo 客户端$/);
  await expect(page.locator('.intro p')).toHaveText('将熟悉的 GUI 操作体验带入终端。');
  await expect(page.locator('.topbar nav > :first-child')).toHaveClass('nav-cat');
  await expect(page.locator('.nav-cat')).toBeHidden();
  await expect(page.locator('.nav-cat img')).toHaveAttribute('src', '/lazyclash/sleepcat.svg');
  await expect(page.locator('.topbar .wordmark')).toHaveCount(0);
  await expect(page.locator('.sleepcat .letters')).toHaveText('lazyclash');
  await expect(page.locator('.sleepcat .letters > :nth-child(3).sleep-z')).toHaveText('z');
  await expect(page.locator('.sleepcat img')).toBeVisible();
  expect(await page.locator('.sleepcat img').evaluate(img => (img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  for (const [selector, pseudo] of [['.sleep-z', '::before'], ['.sleep-z', '::after'], ['.sleepcat', '::after']]) {
    expect(await page.locator(selector).evaluate((el, part) => getComputedStyle(el, part).backgroundImage, pseudo)).not.toBe('none');
  }
  const body = page.locator('body');
  const backgrounds = () => page.locator('body, .topbar, .hero, .hero > *').evaluateAll(elements =>
    elements.map(el => getComputedStyle(el).backgroundImage).filter(image => image !== 'none'));
  expect(await backgrounds()).toEqual([]);
  const darkBackground = await body.evaluate(el => getComputedStyle(el).backgroundColor);
  await page.getByRole('button', { name: '切换到浅色模式' }).click();
  await expect(body).not.toHaveCSS('background-color', darkBackground);
  expect(await backgrounds()).toEqual([]);
  await page.getByRole('link', { name: '文档', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('.brand img')).toHaveCount(0);
  await page.getByRole('button', { name: '搜索' }).click();
  const modal = page.getByRole('dialog');
  await modal.getByRole('textbox').fill('订阅');
  await modal.getByRole('link', { name: '导入订阅' }).click();
  await expect(page).toHaveURL(/\/guide\/start\/#/);
  await page.getByRole('link', { name: '让终端或桌面应用使用代理' }).click();
  await page.getByRole('link', { name: '命令行诊断' }).click();
  await expect(page.locator('h1')).toHaveText('快捷键与命令行');
  await page.getByRole('link', { name: 'lazyclash 首页' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/zh\/$/);
});

test('轻拍和连拍时睡猫保持闭眼，耳朵和尾巴回应，三个 Z 保持可见', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
  const cat = page.getByRole('button', { name: '轻拍睡猫' });
  const expression = () => page.locator('.sleepcat').evaluate(mark => {
    const letter = mark.querySelector('.sleep-z')!;
    return {
      image: mark.querySelector('img')!.currentSrc,
      overlays: mark.querySelectorAll('.mascot svg').length,
      small: [getComputedStyle(mark, '::after').opacity, getComputedStyle(letter, '::after').opacity],
      large: getComputedStyle(letter, '::before').opacity,
    };
  });
  const sleeping = await expression();
  expect(sleeping).toMatchObject({ overlays: 0, small: ['1', '1'], large: '1' });
  const mascot = page.locator('.mascot');
  const title = await page.locator('h1').boundingBox();
  await cat.hover();
  await expect(mascot).toHaveAttribute('data-twitch', '');
  await expect(mascot).not.toHaveAttribute('data-twitch');
  await expect(mascot).not.toHaveAttribute('data-sway');
  await cat.click();
  await expect(mascot).toHaveAttribute('data-sway', 'single');
  expect(await expression()).toEqual(sleeping);
  await cat.click();
  await expect(mascot).toHaveAttribute('data-sway', 'double');
  const motion = await mascot.locator('.tail, .tip').evaluateAll(parts => parts.map(part =>
    part.getAnimations().map(animation => animation.effect!.getTiming().duration)));
  expect(motion).toHaveLength(2);
  expect(motion[0]).toHaveLength(1);
  expect(motion[1]).toHaveLength(1);
  expect(motion[1][0]).toBeGreaterThan(motion[0][0] as number);
  expect(await expression()).toEqual(sleeping);
  expect(await page.locator('h1').boundingBox()).toEqual(title);
  await expect(mascot.locator('.tail')).toBeHidden();
  expect(await expression()).toEqual(sleeping);
});

test('睡猫入睡后偶尔摆尾，移出视口或开启减少动态效果时停止', async ({ page }) => {
  await page.clock.install();
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const mascot = page.locator('.mascot');
  await expect(mascot).toBeInViewport();
  await page.clock.fastForward(7000);
  await expect(mascot.locator('.tail')).toBeHidden();
  await page.clock.fastForward(8100);
  await expect(mascot).toHaveAttribute('data-sway', 'idle');
  await page.locator('#install').evaluate(el => el.scrollIntoView({ behavior: 'instant' }));
  await expect(mascot).not.toHaveAttribute('data-sway');
  await page.clock.fastForward(16000);
  await expect(mascot.locator('.tail')).toBeHidden();
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }));
  await expect(mascot).toBeInViewport();
  await mascot.locator('button').click();
  await expect(mascot).toHaveAttribute('data-sway', 'single');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(mascot).not.toHaveAttribute('data-sway');
  expect(await mascot.evaluate(el => el.getAnimations({ subtree: true }).length)).toBe(0);
});

test.describe('触屏睡猫', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  test('轻触和键盘均可摆尾，减少动态效果时隐藏按钮', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('./');
    const cat = page.getByRole('button', { name: 'Pat the sleeping cat' });
    const mascot = page.locator('.mascot');
    await cat.tap();
    await expect(mascot).toHaveAttribute('data-sway', 'single');
    await cat.press('Enter');
    await expect(mascot).toHaveAttribute('data-sway', 'double');
    await page.keyboard.press('Tab');
    await expect(page.locator('.hero .primary')).toBeFocused();
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await expect(mascot.locator('button')).toBeHidden();
    await expect(mascot.locator('img')).toBeVisible();
    await expect(mascot).not.toHaveAttribute('data-sway');
  });
});

test('首屏以睡猫和介绍为主，底部露出代理组，滚动时终端逐渐放大', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
  for (const [width, height] of [[1440, 900], [1366, 768], [1024, 768], [390, 844], [375, 667], [320, 568]]) {
    await page.setViewportSize({ width, height });
    const layout = await page.evaluate(() => {
      const rect = (s: string) => document.querySelector(s)!.getBoundingClientRect();
      const bar = rect('.window-bar');
      const actions = rect('.actions');
      return {
        start: bar.top / innerHeight,
        catWidth: rect('.sleepcat img').width,
        gap: bar.top - actions.bottom,
        centered: Math.abs((actions.left + actions.right) / 2 - innerWidth / 2),
        order: rect('.sleepcat').bottom < rect('.intro h1').top &&
          rect('.intro p').bottom < actions.top && actions.bottom < bar.top,
        firstGroup: rect('.px-head').bottom,
        scale: rect('.terminal').width / rect('#demo').width,
      };
    });
    expect(layout.centered).toBeLessThan(1);
    expect(layout.order).toBe(true);
    expect(layout.start).toBeGreaterThan(height < 700 ? .64 : .69);
    expect(layout.start).toBeLessThan(.76);
    expect(layout.catWidth).toBeGreaterThanOrEqual(Math.min(width * .35, height * .21, 180));
    expect(layout.gap).toBeGreaterThan(height * .055);
    expect(layout.firstGroup).toBeLessThan(height);
    expect(layout.scale).toBeCloseTo(.94, 2);
    await expect(page.locator('.terminal')).toHaveAttribute('data-page', '2');
    await expect(page.locator('.px-grid:visible')).toHaveCount(width >= 1024 ? 2 : 1);
    if (width >= 1024) await expect(page.locator('[data-px-profile="0"] [data-group-name="AUTO"] .px-grid')).toBeVisible();
    if (width >= 1024) await expect(page.locator('[data-ms]:visible').first()).toBeInViewport();
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  const scale = () => page.locator('.terminal').evaluate(el => el.getBoundingClientRect().width / el.parentElement!.clientWidth);
  await page.evaluate(() => window.scrollTo({ top: 270, behavior: 'instant' }));
  await expect.poll(scale).toBeCloseTo(.98, 2);
  await page.locator('#demo').evaluate(el => el.scrollIntoView({ behavior: 'instant' }));
  await expect.poll(scale).toBeCloseTo(1, 2);
  await page.getByRole('button', { name: '东京 02', exact: true }).click();
  await expect(page.locator('#demo')).toHaveAttribute('data-node', '东京 02');
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }));
  await expect.poll(scale).toBeCloseTo(1, 2);
  await page.locator('.hero .primary').focus();
  await expect.poll(scale).toBeCloseTo(.94, 2);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  expect(await page.locator('.terminal, .sleepcat img, .sleepcat span').evaluateAll(els =>
    els.every(el => getComputedStyle(el).animationName === 'none'))).toBe(true);
});

test('概览按终端布局排列六张卡片和流量图，菜单与快捷键可进入全部七页', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.locator('.hero .secondary').click();
  const demo = page.locator('#demo');
  await page.keyboard.press('ArrowUp');
  const cards = demo.locator('.overview > section');
  expect(await cards.evaluateAll(items => items.map(item => item.getAttribute('aria-label')))).toEqual([
    '内核状态', '当前订阅', '代理设置', '路由模式', '站点延迟', '出口 IP', '实时流量',
  ]);
  const positions = await cards.evaluateAll(items => items.map(item => {
    const { x, y, width, height } = item.getBoundingClientRect();
    return { x, y, width, rows: height / parseFloat(getComputedStyle(item).lineHeight) };
  }));
  for (const card of positions.slice(0, 6)) expect(card.rows).toBeCloseTo(9, 1);
  await expect(demo.locator('.core-detail span')).toHaveText(['Mihomo', 'v1.19.33', '用户服务', 'systemd']);
  for (const i of [0, 2, 4]) {
    expect(positions[i].y).toBe(positions[i + 1].y);
    expect(positions[i].x).toBeLessThan(positions[i + 1].x);
    expect(positions[i].y).toBeLessThan(positions[i + 2].y);
  }
  expect(positions[6].width).toBeGreaterThan(positions[0].width * 2);
  await expect(demo.locator('.legend dt')).toHaveCount(6);
  await expect(demo.locator('.traffic dt.down')).toHaveText('↓ 下载速率');
  await expect(demo.locator('.traffic svg .down')).toHaveAttribute('d', /^M/);
  await expect(demo.locator('.overview [data-node]')).toHaveText('新加坡 02');
  await expect(demo.locator('[data-usage]')).toHaveText('3.0 GiB / 10.0 GiB');
  await expect(demo.locator('[data-expires]')).toHaveText('2027-01-13');
  await expect(demo.locator('.group-info')).toHaveText(/AUTO\s*新加坡 02/);
  await page.keyboard.press('ArrowDown');
  await expect(demo.getByRole('button', { name: '2 代理' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(demo.getByRole('button', { name: 'PROXY', exact: true })).toBeFocused();
  await expect(demo.locator('.px-head:visible button:first-child > span:last-child')).toHaveText(['Selector', 'URLTest', 'Selector', 'LoadBalance']);
  for (const [i, name] of ['概览', '代理', '订阅', '连接', '规则', '日志', '设置'].entries()) {
    await page.keyboard.press(String(i + 1));
    await expect(demo.locator('.pane:visible .page-heading > b')).toHaveText(name);
    await expect(demo.getByRole('button', { name: (i + 1) + ' ' + name })).toHaveAttribute('aria-pressed', 'true');
  }
  await page.keyboard.press('?');
  await expect(demo.getByRole('dialog', { name: '演示快捷键' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(demo.getByRole('dialog')).toBeHidden();
});

test('流量图始终通栏，六项读数排在时间轴下方，停止后只保留图例和曲线', async ({ page }) => {
  await page.locator('#demo').press('1');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.evaluate(() => document.fonts.ready);
  const monitor = page.getByRole('region', { name: '实时流量' });
  const fullRateLabels = () => monitor.locator('.rate dt span').evaluateAll(labels =>
    labels.map(label => label.getBoundingClientRect().width > 1));
  await expect(monitor.locator('dt')).toHaveText(['↑ 上传速率', '↓ 下载速率', '累计上传', '累计下载', '活跃连接', '内存占用']);
  await expect(monitor.locator('#up')).toHaveText(/KiB\/s$/);
  await expect(monitor.locator('#down')).toHaveText(/MiB\/s$/);
  for (const width of [1440, 1050, 680, 540, 460, 390, 320]) {
    await page.setViewportSize({ width, height: 960 });
    const boxes = await monitor.evaluate(el => {
      const box = (selector: string) => el.querySelector(selector)!.getBoundingClientRect();
      return { caption: box('.caption'), chart: box('.chart'), ticks: box('.ticks'),
        fields: Array.from(el.querySelectorAll('.legend > div'), field => field.getBoundingClientRect()),
        overflow: el.scrollWidth - el.clientWidth,
        pairs: Array.from(el.querySelectorAll('dt'), label => ({
          label: label.getBoundingClientRect(), value: label.nextElementSibling!.getBoundingClientRect(),
        })) };
    });
    expect(boxes.overflow).toBeLessThanOrEqual(1);
    expect(await fullRateLabels()).toEqual([true, true]);
    for (const { label, value } of boxes.pairs) {
      expect(value.top).toBeCloseTo(label.bottom, 0);
      expect(label.left + label.width / 2).toBeCloseTo(value.left + value.width / 2, 0);
    }
    expect(boxes.chart.left).toBeCloseTo(boxes.caption.left, 0);
    expect(boxes.chart.right).toBeCloseTo(boxes.caption.right, 0);
    expect(boxes.ticks.right).toBeCloseTo(boxes.chart.right, 0);
    for (const field of boxes.fields) expect(field.top).toBeGreaterThanOrEqual(boxes.ticks.bottom - .5);
    const [up, down, totalUp, totalDown, connections, memory] = boxes.fields;
    expect(up.top).toBeCloseTo(down.top, 0);
    expect(up.right).toBeCloseTo(down.left, 0);
    expect(boxes.pairs[0].value.right).toBeLessThan(boxes.pairs[1].value.left);
    if (width >= 460) {
      expect(down.top).toBeCloseTo(connections.top, 0);
      expect(down.right).toBeCloseTo(connections.left, 0);
      for (const [a, b] of [[up, totalUp], [down, totalDown], [connections, memory]]) {
        expect(a.left).toBeCloseTo(b.left, 0);
        expect(a.right).toBeCloseTo(b.right, 0);
        expect(a.bottom).toBeCloseTo(b.top, 0);
      }
    } else {
      for (const [a, b] of [[up, totalUp], [down, totalDown], [totalUp, connections], [totalDown, memory]]) {
        expect(a.left).toBeCloseTo(b.left, 0);
        expect(a.bottom).toBeCloseTo(b.top, 0);
      }
    }
  }
  const curve = monitor.locator('svg .down');
  await expect(curve).toHaveAttribute('d', /^M.+M/);
  const chartWidth = () => monitor.locator('.chart').evaluate(el => el.clientWidth);
  const runningWidth = await chartWidth();
  await page.locator('[data-action="core"]').click();
  await expect(monitor.locator('.stopped')).toBeVisible();
  await expect(monitor.locator('dt:visible')).toHaveText(['↑ 上传速率', '↓ 下载速率']);
  expect(await fullRateLabels()).toEqual([true, true]);
  await expect(monitor.locator('dd:visible')).toHaveCount(0);
  expect(await chartWidth()).toBe(runningWidth);
  const legend = monitor.locator('.legend');
  expect(await legend.evaluate(el => el.clientHeight / parseFloat(getComputedStyle(el).lineHeight))).toBeCloseTo(1, 1);
  await expect(monitor.locator('.chart svg')).toBeVisible();
  await expect(curve).toHaveAttribute('d', /^M.+M/);
  await page.locator('[data-action="core"]').click();
  await expect(monitor.locator('dd:visible')).toHaveCount(6);
  await expect(monitor.locator('#total-up, #total-down')).toHaveText(['0 B', '0 B']);
  await expect(curve).toHaveAttribute('d', /^M\d+ \d+h0$/);
});

test('概览可滚动到实时流量，只有卡片自身放不下才把读数改为同行', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.evaluate(() => document.fonts.ready);
  await page.locator('.hero .secondary').click();
  const monitor = page.getByRole('region', { name: '实时流量' });
  const screen = page.locator('.screen');
  const setRows = (rows: number) => page.locator('.workspace').evaluate((el, n) => {
    el.style.height = `calc(${n} * var(--row))`;
  }, rows);
  const scrollRows = () => screen.evaluate(el => el.scrollTop / parseFloat(getComputedStyle(el).lineHeight));
  // The terminal has 45 rows, including the shortcut bar.
  await setRows(44);
  await page.keyboard.press('1');
  expect(await scrollRows()).toBe(0);
  await page.keyboard.press('End');
  await expect(monitor).toBeFocused();
  await expect(monitor).toBeInViewport({ ratio: .99 });
  expect(await scrollRows()).toBeCloseTo(2, 1);
  await page.keyboard.press('Home');
  expect(await scrollRows()).toBe(0);

  for (const [width, rows, readings, plot] of [
    [1440, 44, 4, 5], [1440, 15, 4, 4], [1440, 14, 2, 4], [1440, 15, 4, 4],
    [460, 15, 4, 4], [390, 17, 6, 4], [390, 16, 5, 4], [390, 14, 5, 2],
  ]) {
    await page.setViewportSize({ width, height: 960 });
    await setRows(rows);
    const layout = await monitor.evaluate(el => {
      const unit = parseFloat(getComputedStyle(el).lineHeight);
      const height = (selector: string) => el.querySelector(selector)!.getBoundingClientRect().height / unit;
      return { card: el.getBoundingClientRect().height / unit, readings: height('.legend'), chart: height('.chart svg'),
        named: el.querySelector('.rate dt span')!.getBoundingClientRect().width > 1 };
    });
    expect(layout.readings).toBeCloseTo(readings, 1);
    expect(layout.chart).toBeCloseTo(plot, 1);
    expect(layout.named).toBe(readings !== 5);
    expect(layout.card).toBeLessThanOrEqual(rows - 3 + .1);
  }
});

async function expectOverviewGrid(card: Locator) {
  const fields = await card.locator('.ov-pair').evaluateAll(pairs => pairs.map(pair => {
    const [label, value] = Array.from(pair.children, el => el.getBoundingClientRect());
    return { label, value };
  }));
  expect(fields).toHaveLength(4);
  for (const [i, { label, value }] of fields.entries()) {
    expect(label.bottom).toBeLessThanOrEqual(value.top + 0.5);
    expect(label.left + label.width / 2).toBeCloseTo(value.left + value.width / 2, 0);
    if (i % 2) {
      const left = fields[i - 1];
      expect(label.top).toBeCloseTo(left.label.top, 0);
      expect(value.top).toBeCloseTo(left.value.top, 0);
      expect(label.left).toBeGreaterThan(left.label.right);
      expect(value.left).toBeGreaterThan(left.value.right);
    }
    if (i >= 2) {
      const above = fields[i - 2];
      expect(label.top).toBeGreaterThan(above.value.bottom);
      expect(label.left + label.width / 2).toBeCloseTo(above.label.left + above.label.width / 2, 0);
    }
  }
  expect(await card.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
  return fields;
}

test('站点延迟和出口 IP 都按两行两列显示，批量测试只显示图标并提供提示', async ({ page }) => {
  await page.locator('#demo').press('1');
  const card = page.getByRole('region', { name: '站点延迟' });
  const ip = page.getByRole('region', { name: '出口 IP' });
  const all = card.getByRole('button', { name: '测试全部站点' });
  const tip = card.getByRole('tooltip');
  const results = card.locator('[data-site]');
  const names = card.locator('.probes span');
  await expect(names).toHaveText(['GitHub', 'Google', 'Cloudflare', 'Bilibili']);
  await expect(all).toHaveText('⚡︎');
  await expect(all).toHaveCSS('color', 'rgb(169, 175, 188)');
  await expect(tip).toBeHidden();
  await all.hover();
  await expect(all).toHaveCSS('color', 'rgb(133, 179, 224)');
  await expect(tip).toHaveText('测试全部');
  await expect(results.first()).toHaveAttribute('title', '测试延迟');
  await expect(results.first()).toHaveAccessibleName('测试 GitHub');
  await expect(tip).toBeVisible();
  await names.first().click();
  await expect(all).toHaveCSS('color', 'rgb(169, 175, 188)');
  await expect(tip).toBeHidden();
  await card.getByRole('button', { name: '管理测试站点' }).focus();
  await page.keyboard.press('Tab');
  await expect(all).toBeFocused();
  await expect(tip).toBeVisible();
  const idle = ['⚡︎', '⚡︎', '⚡︎', '⚡︎'];
  const reading = /^\d+ ms$/;
  await expect(results).toHaveText(idle);
  await results.first().click();
  await expect(results).toHaveText([reading, ...idle.slice(1)]);
  await expect(results.first()).toHaveAccessibleName(/^测试 GitHub，\d+ ms$/);
  await all.click();
  await expect(tip).toBeHidden();
  await expect(results).toHaveText([reading, reading, reading, reading]);
  await expect(results.nth(1)).toHaveClass('slow');
  await expect(card.locator('.fast')).toHaveCount(3);
  await expect(all).toHaveText('⚡︎');
  for (const width of [1440, 785, 320]) {
    await page.setViewportSize({ width, height: 960 });
    const sites = await expectOverviewGrid(card);
    const fields = await expectOverviewGrid(ip);
    if (width === 1440) {
      for (const [i, field] of fields.entries()) {
        expect(field.label.top).toBeCloseTo(sites[i].label.top, 0);
        expect(field.value.top).toBeCloseTo(sites[i].value.top, 0);
      }
    }
  }
  await page.locator('[data-action="core"]').click();
  await expect(all).toBeDisabled();
  await expect(card.getByText('启动内核后可测试站点')).toBeVisible();
  await expect(names.first()).toBeVisible();
  await expect(results.first()).toBeHidden();
  await page.locator('[data-action="core"]').click();
  await expect(results).toHaveText(idle);
  await expect(all).toBeEnabled();
  await all.click();
  await page.locator('.overview button[data-mode="direct"]').click();
  await expect(all).not.toHaveAttribute('aria-busy', 'true');
  await expect(results).toHaveText(idle);
  await card.getByRole('button', { name: '管理测试站点' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /GitHub/ }).click();
  await expect(names.first()).toBeHidden();
  await all.click();
  await expect(results).toHaveText(['⚡︎', reading, reading, reading]);
  const visible = await names.evaluateAll(labels => labels.slice(1).map(el => el.getBoundingClientRect().top));
  expect(new Set(visible).size).toBe(1);
});

test('出口 IP 刷新保留焦点，停机时收起查询结果', async ({ page }) => {
  await page.locator('#demo').press('1');
  const card = page.getByRole('region', { name: '出口 IP' });
  const refresh = card.getByRole('button', { name: '刷新出口 IP' });
  await expect(card.locator('dt')).toHaveText(['IPv4', '归属地', '服务商', 'ASN']);
  await expect(card.locator('dd')).toHaveText(['203.0.113.17', 'Japan · Tokyo', 'Example ISP', 'AS64496']);
  await expect(refresh).toHaveAttribute('title', '刷新');
  await refresh.click();
  await expect(card.locator('[data-seen]')).toHaveText('刚刚');
  await expect(refresh).toBeFocused();
  await refresh.click();
  await page.locator('[data-action="core"]').click();
  await expect(card.locator('dl')).toBeHidden();
  await expect(card.locator('[data-seen]')).toBeHidden();
  await expect(card.getByText('启动内核后显示出口 IP')).toBeVisible();
  await expect(refresh).toBeDisabled();
  await expect(refresh).toHaveText('↻');
  await expect(refresh).not.toHaveAttribute('aria-busy', 'true');
  await page.locator('[data-action="core"]').click();
  await expect(card.locator('dl')).toBeVisible();
  await expect(refresh).toBeEnabled();
});

test('侧栏展开菜单时先收起留白，两行速率始终可见', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1440, height: 960 });
  const workspace = page.locator('.workspace');
  // The shortcut bar occupies one more row outside the workspace.
  for (const rows of [25, 26, 27, 28, 29]) {
    const layout = await workspace.evaluate((el, rows) => {
      el.style.height = rows + 'lh';
      const box = (selector: string) => el.querySelector(selector)!.getBoundingClientRect();
      const unit = parseFloat(getComputedStyle(el).lineHeight);
      const state = box('.side-state');
      return {
        menu: box('.sections button').height / unit,
        upload: box('.side-status .upload').top - box('.sections button:last-of-type').bottom,
        gap: (state.top - box('.side-status .download').bottom) / unit,
        padding: (el.getBoundingClientRect().bottom - state.bottom) / unit,
      };
    }, rows);
    expect(layout.menu).toBeCloseTo(rows < 27 ? 1 : 3, 1);
    expect(layout.upload).toBeGreaterThanOrEqual(-1);
    expect(layout.gap).toBeCloseTo(rows === 27 || rows === 28 ? 0 : 1, 1);
    expect(layout.padding).toBeCloseTo(rows === 27 ? 0 : 1, 1);
  }
});

test('侧栏在速率下方保留状态，跨页悬停可查看实时运行时长', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.locator('.hero .secondary').click();
  const state = page.locator('.side-status .core-label');
  const rates = page.locator('.side-status [data-rate]');
  const tip = page.locator('#demo-uptime');
  const clock = page.locator('.core-card .uptime');
  await expect(clock).toHaveText(/^\d{2}:\d{2}:\d{2}$/);
  expect(await clock.evaluate(el => getComputedStyle(el, '::before').content)).toBe('none');
  expect(await rates.evaluateAll(items => items.map(item => item.getAttribute('data-rate')))).toEqual(['up', 'down']);
  const statusY = async () => state.evaluate(el => el.getBoundingClientRect().y);
  const baseline = await statusY();
  await expect(tip).toBeHidden();
  await page.keyboard.press('7');
  await expect(page.locator('[data-pane="7"]')).toBeVisible();
  await state.hover();
  await expect(tip).toBeVisible();
  await expect(tip).toHaveText(/^运行时长 \d{2}:\d{2}:\d{2}$/);
  const first = await tip.innerText();
  await expect(tip).not.toHaveText(first);
  const box = await tip.boundingBox();
  expect(box!.y).toBeGreaterThanOrEqual(await rates.last().evaluate(el => el.getBoundingClientRect().bottom) - 1);
  expect(box!.y + box!.height).toBeLessThanOrEqual(baseline + 1);
  await page.keyboard.press('1');
  await page.locator('[data-action="core"]').click();
  await expect(state).toHaveText('已停止');
  await expect(rates.first()).toBeHidden();
  await state.hover();
  await expect(tip).toBeEmpty();
  await expect(tip).toBeHidden();
  expect(await statusY()).toBe(baseline);
});

test('概览标题整行可跳转，底栏提示鼠标和键盘操作', async ({ page }) => {
  await page.locator('#demo').press('1');
  const headings = page.locator('button.ov-heading');
  await expect(headings).toHaveCount(4);
  for (const [i, label] of ['管理内核', '打开订阅页', '打开代理设置', '打开代理页'].entries()) {
    const heading = headings.nth(i);
    const hint = ['管理内核', '订阅页', '打开代理设置', '代理页'][i];
    await expect(heading).toHaveAccessibleName(label);
    await expect(heading).toHaveText(/›$/);
    await expect(heading).not.toContainText(label);
    await heading.hover();
    await expect(heading).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await expect(heading).toHaveCSS('color', 'rgb(133, 179, 224)');
    await expect(page.locator('.hint')).toContainText('单击 ' + hint);
    await page.mouse.move(0, 0);
    await heading.focus();
    await expect(heading).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await expect(heading).toHaveCSS('color', 'rgb(249, 174, 88)');
    await expect(heading.locator('[aria-hidden]')).toHaveCSS('color', 'rgb(249, 174, 88)');
    await expect(page.locator('.hint')).toContainText('Enter ' + hint);
  }
  await headings.nth(1).click();
  await expect(page.locator('.pane:visible .page-heading > b')).toHaveText('订阅');
});

test('概览代理开关仅自身响应悬停，设置页跳转入口保留整行反馈', async ({ page }) => {
  const demo = page.locator('#demo');
  const heading = demo.locator('button.ov-heading[data-action="network"]');
  const rows = demo.locator('.network-row');
  const transparent = 'rgba(0, 0, 0, 0)';
  const darkHover = 'rgb(29, 39, 49)';
  for (const colorScheme of ['dark', 'light'] as const) {
    await page.emulateMedia({ colorScheme });
    const dark = colorScheme === 'dark';
    const rail = dark ? 'rgb(68, 76, 84)' : 'rgb(204, 213, 221)';
    const hoverRail = dark ? 'rgb(79, 95, 109)' : 'rgb(212, 225, 234)';
    await demo.press('1');
    await heading.hover();
    await expect(heading).toHaveCSS('background-color', transparent);
    await expect(rows).toHaveCount(3);
    for (const row of await rows.all()) {
      const toggle = row.getByRole('switch');
      await row.locator('span').first().hover();
      await expect(row).toHaveCSS('background-color', transparent);
      // Wait for the new theme's resting color before checking pointer feedback.
      await expect(toggle).toHaveCSS('background-color', rail);
      await toggle.hover();
      await expect(row).toHaveCSS('background-color', transparent);
      await expect(toggle).toHaveCSS('background-color', await toggle.isEnabled() ? hoverRail : rail);
      await row.locator('.network-status').hover();
      await expect(toggle).toHaveCSS('background-color', rail);
      await expect(row).toHaveCSS('background-color', transparent);
    }
    await demo.press('7');
    const setting = demo.locator('[data-setting="proxy"]');
    await setting.hover();
    await expect(setting).toHaveCSS('background-color', dark ? darkHover : 'rgb(218, 226, 233)');
  }
});

test('概览快捷切换当前组的成员，保留自动组的选择和完整代理页的定位', async ({ page }) => {
  await page.locator('#demo').press('1');
  await page.setViewportSize({ width: 1440, height: 960 });
  const card = page.getByRole('region', { name: '路由模式' });
  const group = card.locator('[data-action="group"]');
  const member = card.locator('[data-action="member"]');
  const search = card.getByRole('combobox', { name: '搜索组内节点' });
  const inspect = async (name: string) => {
    await group.click();
    await expect(group).toHaveAttribute('aria-expanded', 'true');
    await page.getByRole('dialog', { name: '查看分组' }).getByRole('button', { name, exact: true }).click();
    await expect(group).toHaveAttribute('aria-expanded', 'false');
  };
  await expect(member).toBeHidden();
  await expect(card.locator('[data-node]')).toHaveAttribute('title', '自动选择');
  await expect(group).toHaveAttribute('title', '查看分组');
  await inspect('办公');
  await expect(member).toHaveAttribute('title', '切换成员');
  await expect(member).toHaveText('AUTO');
  await member.press('ArrowDown');
  await expect(search).toBeFocused();
  const memberArrow = () => member.evaluate(button => getComputedStyle(button, '::after').content);
  expect(await memberArrow()).toContain('▴');
  await expect(card.getByRole('option', { selected: true })).toHaveAccessibleName('AUTO');
  await search.fill('proxy');
  await search.press('Escape');
  await expect(member).toBeFocused();
  expect(await memberArrow()).toContain('▾');
  await expect(member).toHaveText('AUTO');
  await member.click();
  await expect(search).toBeFocused();
  await search.fill('proxy');
  await search.press('Enter');
  await expect(card.locator('.group-choice')).toHaveText('PROXY → 香港 01');
  await expect(page.locator('[data-px-profile="0"] [data-group-name="AUTO"]')).toHaveAttribute('data-current', '新加坡 02');
  await inspect('PROXY');
  await member.click();
  await expect(search).toBeFocused();
  await expect(card.getByRole('option', { name: '东京 02' })).toContainText('54ms');
  await search.fill('找不到的节点');
  await search.press('Enter');
  await expect(card.getByText('未找到匹配的节点')).toBeVisible();
  await search.fill('东京');
  await search.press('Enter');
  await expect(member).toHaveText('东京 02');
  await expect(member).toBeFocused();
  await card.getByRole('button', { name: '打开代理页' }).click();
  const row = page.locator('.px-group[data-group-name="PROXY"]:visible [data-name="东京 02"] [data-px="choose"]');
  await expect(row).toBeFocused();
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('1');
  await card.getByRole('button', { name: '全局' }).click();
  await expect(group).toBeDisabled();
  await expect(card.locator('.group-choice')).toHaveText('PROXY → 东京 02');
  await member.click();
  await card.getByRole('option', { name: 'AUTO' }).click();
  await expect(card.locator('.group-choice')).toHaveText('AUTO → 新加坡 02');
  await card.getByRole('button', { name: '规则' }).click();
  await expect(member).toHaveText('东京 02');
});

test('路由模式居中显示模式和路径，查看分组后可以跳到直接选中的成员', async ({ page }) => {
  await page.locator('#demo').press('1');
  await page.setViewportSize({ width: 1440, height: 960 });
  const card = page.getByRole('region', { name: '路由模式' });
  const group = card.locator('[data-action="group"]');
  const choice = card.locator('.group-choice');
  const mode = (name: string) => card.getByRole('button', { name, exact: true });
  const inspect = async (name: string) => {
    await group.click();
    await page.getByRole('dialog', { name: '查看分组' }).getByRole('button', { name, exact: true }).click();
  };
  const currents = () => page.locator('[data-px-profile="0"] .px-group')
    .evaluateAll(groups => groups.map(g => g.getAttribute('data-current')));
  const initial = await currents();
  await expect(card.locator('.routing')).not.toContainText(/当前模式|查看分组|组内选择/);
  await expect(choice).toHaveAccessibleName('组内选择');
  await expect(group).toHaveAccessibleName('查看分组 AUTO');
  await inspect('负载均衡');
  await expect(choice).toHaveText('无固定单一节点');
  await inspect('办公');
  await expect(choice).toHaveText('AUTO → 新加坡 02');
  const layout = await card.evaluate(el => {
    const bounds = (selector: string) => el.querySelector(selector)!.getBoundingClientRect();
    const center = (rect: DOMRect) => (rect.left + rect.right) / 2;
    const modes = bounds('.modes');
    const group = bounds('[data-action="group"]');
    const choice = bounds('.group-choice');
    return {
      x: center(el.getBoundingClientRect()), modeX: center(modes), pathX: center(bounds('.group-info')),
      modeBottom: modes.bottom, groupY: group.top, choiceY: choice.top,
    };
  });
  expect(layout.modeX).toBeCloseTo(layout.x, 0);
  expect(layout.pathX).toBeCloseTo(layout.x, 0);
  expect(layout.groupY).toBeCloseTo(layout.choiceY, 0);
  expect(layout.groupY).toBeGreaterThan(layout.modeBottom);
  await expect(mode('规则')).toHaveAttribute('aria-pressed', 'true');
  expect(await currents()).toEqual(initial);
  await mode('打开代理页').click();
  const office = page.locator('.px-group[data-group-name="办公"]:visible');
  await expect(office.locator('[data-name="AUTO"] [data-px="choose"]')).toBeFocused();
  expect(await currents()).toEqual(initial);
  await page.keyboard.press('1');
  await mode('全局').click();
  await expect(group).toHaveAccessibleName('代理组 GLOBAL');
  await expect(group).toBeDisabled();
  await expect(choice).toHaveText('PROXY → 香港 01');
  await mode('直连').click();
  await expect(card.locator('.group-info')).toBeHidden();
  await expect(card.locator('.route-note')).toHaveText('所有流量直接连接。');
  await page.locator('[data-action="core"]').click();
  await expect(card.locator('.route-note')).toHaveText('所选模式将在下次启动时生效。');
  await mode('规则').click();
  await expect(group).toBeHidden();
  await page.locator('[data-action="core"]').click();
  await expect(group).toHaveAccessibleName('查看分组 办公');
  await expect(choice).toHaveText('AUTO → 新加坡 02');
});

test('双列概览随可用高度切换首排的服务信息和订阅间距', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.locator('#demo').press('1');
  for (const [height, rows] of [[490, 7], [960, 9]]) {
    await page.setViewportSize({ width: 1440, height });
    const layout = await page.locator('.overview').evaluate(el => {
      const box = (selector: string) => el.querySelector(selector)!.getBoundingClientRect();
      const unit = parseFloat(getComputedStyle(el).lineHeight);
      return {
        core: box('.core-card').height / unit,
        profile: box('.quota-card').height / unit,
        spacing: (box('[data-usage]').y - box('[data-source]').y) / unit,
        barOffset: (box('.quota progress').y - box('[data-usage]').y) / unit,
      };
    });
    expect(layout.core).toBeCloseTo(rows, 1);
    expect(layout.profile).toBeCloseTo(rows, 1);
    expect(layout.spacing).toBeCloseTo(rows === 9 ? 2 : 1, 1);
    expect(layout.barOffset).toBeCloseTo(1.5, 1);
    await expect(page.locator('.quota-card .ov-heading')).toContainText('当前订阅');
    await expect(page.locator('[data-subtitle]')).toBeVisible({ visible: rows === 9 });
    await expect(page.locator('[data-inline-name]')).toBeVisible({ visible: rows === 7 });
    await expect(page.locator('.core-detail').first()).toBeVisible({ visible: rows === 9 });
    await expect(page.locator('.core-card .identity')).toBeVisible({ visible: rows === 7 });
  }
});

test('笔记本窗口进入演示后保留工具栏和底栏，键盘可查看完整流量图', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  for (const [width, height] of [[983, 765], [1280, 720], [1440, 800], [1440, 900], [1280, 620]]) {
    await page.setViewportSize({ width, height });
    await page.locator('.hero .secondary').click();
    await expect(page.locator('.window-bar')).toBeInViewport({ ratio: .99 });
    await expect(page.locator('.shortcut-bar')).toBeInViewport({ ratio: .99 });
    await page.keyboard.press('1');
    await expect(page.locator('.core-card')).toBeInViewport({ ratio: .99 });
    await page.keyboard.press('End');
    await expect(page.locator('.traffic')).toBeFocused();
    await expect(page.locator('.traffic')).toBeInViewport({ ratio: .99 });
    await page.keyboard.press('Home');
    await expect(page.locator('.core-card')).toBeInViewport({ ratio: .99 });
    await page.keyboard.press('q');
    await expect(page.locator('.hero h1')).toBeFocused();
  }
});

test('自动演示用演示自己的按键走完任务，访客一按键就接管', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const tours = page.getByRole('group', { name: '自动演示' });
  const tour = (name: string) => tours.getByRole('button', { name });
  const caption = page.locator('.tour-caption');
  const result = page.locator('.tour-result');
  const heading = page.locator('.pane:visible .page-heading > b');
  const slow = { timeout: 15_000 };
  await expect(tours.getByRole('button')).toHaveText(['测速换节点', '追踪 GitHub 连接', '切换订阅', '终端代理']);
  const barHeight = await page.locator('.window-bar').evaluate(el => el.clientHeight);

  await tour('追踪 GitHub 连接').click();
  await expect(tour('追踪 GitHub 连接')).toHaveAttribute('aria-pressed', 'true');
  await expect(tour('切换订阅')).toBeHidden();
  await expect(caption).toHaveText('4打开「连接」1/4');
  expect(await page.locator('.window-bar').evaluate(el => el.clientHeight)).toBe(barHeight);
  const detail = page.getByRole('dialog', { name: '连接详情' });
  await expect(detail).toContainText('DomainSuffix(github.com)', slow);
  await expect(caption).toBeHidden();
  await expect(result.getByRole('status')).toHaveText('DomainSuffix(github.com) → PROXY → 香港 01');
  await expect(result.locator('[data-guide]')).toHaveAttribute('href', /troubleshoot\/#/);
  await expect(result.locator('[data-tour-install]')).toHaveAttribute('href', '#install');
  expect(await page.locator('.window-bar').evaluate(el => el.clientHeight)).toBe(barHeight);
  await page.keyboard.press('Escape');
  await expect(detail).toBeHidden();
  await expect(tours.getByRole('button', { pressed: false })).toHaveCount(4);

  await tour('终端代理').click();
  await expect(caption).toContainText('移到「代理设置」', slow);
  await page.keyboard.press('3');
  await expect(caption).toBeHidden();
  await expect(heading).toHaveText('订阅');
  await expect(tours.getByRole('button', { pressed: false })).toHaveCount(4);
  await page.waitForTimeout(2500);
  await expect(heading).toHaveText('订阅');
  await expect(page.locator('#demo')).toHaveAttribute('data-proxy', 'false');
});

test('换订阅的演示结束后，测速演示从新订阅中选择延迟最低的节点', async ({ page }) => {
  // Two tours play back to back at reading speed.
  test.slow();
  await page.setViewportSize({ width: 1440, height: 900 });
  const tours = page.getByRole('group', { name: '自动演示' });
  const tour = (name: string) => tours.getByRole('button', { name });
  const caption = page.locator('.tour-caption');
  const message = page.locator('.demo-message');
  const heading = page.locator('.pane:visible .page-heading > b');
  const slow = { timeout: 15_000 };
  await tour('切换订阅').click();
  await expect(message).toHaveText('已选用 备用订阅 · 出差.yaml', slow);
  await expect(heading).toHaveText('概览', slow);
  await expect(page.locator('[data-subtitle]')).toHaveText('备用订阅 · 出差.yaml');
  await page.getByRole('button', { name: /接着看.*测速换节点/ }).click();
  await expect(caption).toContainText('按延迟排序', slow);
  await expect(page.locator('.overview [data-node]:visible')).toHaveText('新加坡 01', slow);
  await expect(page.locator('.tour-result')).toContainText('香港 03 → 新加坡 01');
  await page.getByRole('button', { name: /接着看.*追踪 GitHub 连接/ }).click();
  await expect(page.locator('.tour-result')).toContainText('DomainSuffix(github.com) → PROXY → 新加坡 01', slow);
});

test('代理节点的测速和跳转按钮只高亮自身，正文仍高亮卡片', async ({ page }) => {
  await page.locator('#demo').press('2');
  const group = page.locator('[data-group-name="PROXY"]:visible');
  const node = group.locator('.px-member:not(.active):has([data-ms])').first();
  const reference = group.locator('.px-member:not(.active):has([data-px=jump])').first();
  for (const colorScheme of ['dark', 'light'] as const) {
    await page.emulateMedia({ colorScheme });
    const dark = colorScheme === 'dark';
    for (const [member, action] of [[node, 'delay'], [reference, 'jump']] as const) {
      await member.locator('[data-px=choose]').hover();
      await expect(member).toHaveCSS('background-color', dark ? 'rgb(58, 66, 74)' : 'rgb(217, 228, 235)');
      const button = member.locator(`[data-px=${action}]`);
      await button.hover();
      await expect(member).toHaveCSS('background-color', dark ? 'rgb(41, 50, 58)' : 'rgb(226, 232, 238)');
      await expect(member.locator('.px-meta')).toHaveCSS('color', dark ? 'rgb(169, 175, 188)' : 'rgb(83, 99, 115)');
      if (action === 'delay') await expect(button).toHaveCSS('font-weight', '700');
    }
  }
});

test('代理搜索先定位，再选用，概览与连接详情同步显示节点', async ({ page }) => {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('2');
  await expect(button('办公').locator('.px-current')).toHaveText('AUTO → 新加坡 02');
  await page.keyboard.press('Shift+T');
  await expect(button('PROXY 取消延迟测试')).toBeVisible();
  await expect(button('PROXY 整组延迟测试')).toBeVisible();
  await expect(button('PROXY 排序')).toHaveAttribute('title', '排序 · 默认 (s)');
  await expect(page.locator('.px-member:visible [data-px="delay"]:enabled').first()).toHaveAttribute('title', '延迟测试 (t)');
  await page.keyboard.press('s');
  await expect(button('PROXY 排序')).toHaveText('A-Z');
  await expect(button('PROXY 排序')).toHaveAttribute('title', '排序 · 名称 (s)');
  await page.keyboard.press('s');
  await expect(button('PROXY 排序')).toHaveText('ms');
  await expect(button('PROXY 排序')).toHaveAttribute('title', '排序 · 延迟 (s)');
  await page.keyboard.press('f');
  await expect(page.locator('[data-group-name="PROXY"]').getByRole('button', { name: '香港 01', exact: true })).toBeFocused();
  await page.keyboard.press('/');
  const search = page.getByRole('searchbox', { name: '搜索代理组或节点' });
  await search.pressSequentially('123q');
  await expect(search).toHaveValue('123q');
  await search.fill('东京 02');
  await page.keyboard.press('Enter');
  await expect(button('东京 02')).toBeFocused();
  await expect(button('东京 02')).toHaveAttribute('aria-pressed', 'false');
  await page.keyboard.press('t');
  await expect(button('延迟测试 东京 02')).toHaveText('…');
  await expect(button('延迟测试 东京 02')).toHaveText(/\d+ms/);
  await page.keyboard.press('Enter');
  await expect(button('东京 02')).toHaveAttribute('aria-pressed', 'true');
  await expect(button('PROXY').locator('.px-current')).toHaveText('东京 02');
  await page.keyboard.press('1');
  await expect(page.locator('.overview [data-node]:visible')).toHaveText('东京 02');
  await page.keyboard.press('4');
  await page.keyboard.press('/');
  await page.keyboard.insertText('github');
  await page.keyboard.press('Enter');
  await expect(button('api.github.com:443')).toBeFocused();
  await expect(page.getByRole('dialog')).toBeHidden();
  await page.keyboard.press('Enter');
  const detail = page.getByRole('dialog', { name: '连接详情' });
  await expect(detail).toContainText('DomainSuffix(github.com)');
  await expect(detail).toContainText('PROXY → 东京 02');
  await page.keyboard.press('Escape');
  await expect(detail).toBeHidden();
  await expect(button('api.github.com:443')).toBeFocused();
});

for (const width of [390, 1280]) {
  test(`代理搜索进入引用组再返回，保留查询、成员和焦点（${width}px）`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.locator('.hero .secondary').click();
    await page.keyboard.press('2');
    if (width === 390) await page.locator('[data-px="back"]').click();
    await page.keyboard.press('/');
    const search = page.getByRole('searchbox', { name: '搜索代理组或节点' });
    const proxy = page.locator('[data-px-profile="0"] [data-group-name="PROXY"]');
    const ref = proxy.getByRole('button', { name: 'AUTO', exact: true });
    await search.fill('PROXY');
    await expect(proxy.locator('.px-count')).toHaveText(width === 390 ? '8 ⌄' : '8 ⌃');
    if (width === 390) {
      await proxy.getByRole('button', { name: 'PROXY', exact: true }).click();
      await expect(proxy.locator('.px-count')).toHaveText('8 ⌃');
    }
    await expect(proxy.locator('.px-member:visible')).toHaveCount(8);
    await proxy.getByRole('button', { name: '进入 AUTO' }).click();
    await expect(search).toBeHidden();
    const node = page.getByRole('button', { name: '香港 01', exact: true });
    await node.focus();
    await expect(page.locator('.hint')).not.toContainText('Enter 选用');
    await node.press('Enter');
    await expect(node).toHaveAttribute('aria-pressed', 'false');
    await page.keyboard.press('Escape');
    await expect(search).toHaveValue('PROXY');
    await expect(ref).toBeFocused();
    await expect(ref).toBeInViewport();
    await expect(proxy.locator('.px-member:visible')).toHaveCount(8);
    await expect(page.locator('.hint')).toContainText('Enter 选用');
    if (width === 390) await page.locator('[data-px="back"]').click();
    await search.fill('东京');
    if (width === 390) await proxy.getByRole('button', { name: 'PROXY', exact: true }).click();
    await expect(proxy.locator('.px-member:visible')).toHaveCount(1);
    await expect(proxy.getByRole('button', { name: '东京 02', exact: true })).toBeVisible();
  });
}

test('连续进入引用组后逐层恢复组内搜索、目录搜索与滚动位置', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 430 });
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('2');
  await page.keyboard.press('/');
  const search = page.getByRole('searchbox', { name: '搜索代理组或节点' });
  const scroll = () => page.locator('.screen').evaluate(el => el.scrollTop);
  await search.fill('e');
  await search.press('Enter');
  const officeRef = page.locator('[data-group-name="办公"]:visible [data-name="PROXY"] [data-px="choose"]');
  await officeRef.focus();
  const top = await scroll();
  expect(top).toBeGreaterThan(0);
  await page.keyboard.press('o');
  await expect(search).toBeHidden();
  await page.keyboard.press('/');
  await search.fill('PROXY');
  await expect(page.getByText('未找到匹配的节点')).toBeVisible();
  await search.fill('auto');
  await search.press('Enter');
  await page.keyboard.press('o');
  await expect(search).toBeHidden();
  await page.locator('[data-px="back"]').click();
  await expect(search).toHaveValue('auto');
  await expect(page.getByRole('button', { name: 'AUTO', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(search).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(search).toHaveValue('e');
  await expect(officeRef).toBeFocused();
  expect(await scroll()).toBe(top);
  await page.keyboard.press('Escape');
  await expect(search).toBeHidden();
  await expect(page.getByRole('button', { name: 'PROXY', exact: true })).toBeFocused();
});

test('引用卡显示最终出口，组头保留所选成员', async ({ page }) => {
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('2');
  const group = (name: string) => page.locator(`[data-px-profile="0"] [data-group-name="${name}"]`);
  const proxy = group('PROXY');
  const office = group('办公');
  const reference = office.locator('[data-name="PROXY"] .px-meta');
  await expect(proxy.locator('.px-grid')).toBeVisible();
  await office.getByRole('button', { name: '办公', exact: true }).click();
  await expect(reference).toHaveText('Selector · 香港 01');
  await proxy.getByRole('button', { name: 'AUTO', exact: true }).click();
  await expect(proxy.locator('.px-current')).toHaveText('AUTO → 新加坡 02');
  await expect(reference).toHaveText('Selector · 新加坡 02');
  await office.getByRole('button', { name: 'PROXY', exact: true }).click();
  await expect(office.locator('.px-current')).toHaveText('PROXY → 新加坡 02');
  await expect(group('负载均衡').locator('.px-current')).toHaveText('无固定单一节点');

  // The selectable sample is acyclic. Exercise non-fixed and cyclic references directly.
  for (const [target, result] of [['负载均衡', '无固定单一节点'], ['办公', '循环引用']]) {
    await proxy.evaluate((el, name) => el.setAttribute('data-current', name), target);
    await office.getByRole('button', { name: 'PROXY', exact: true }).click();
    await expect(reference).toHaveText('Selector · ' + result);
    await expect(office.locator('.px-current')).toHaveText('PROXY → ' + result);
  }
});

test('单击切换订阅，键盘激活打开设置，操作按钮独立', async ({ page }) => {
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('3');
  const first = page.locator('[data-sub="0"]');
  const second = page.locator('[data-sub="1"]');
  const hints = page.locator('.hint');
  await expect(page.locator('.sub-actions button').nth(1)).toHaveAttribute('title', '更多');
  await first.hover();
  await expect(hints).not.toContainText('单击');
  await second.hover();
  await expect(hints).toContainText('单击 选用');
  await expect(hints).toContainText('Enter 设置');
  await second.click();
  await expect(second).toHaveAttribute('aria-pressed', 'true');
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await expect(hints).not.toContainText('单击');
  await expect(page.getByRole('dialog')).toBeHidden();
  await first.hover();
  await expect(hints).toContainText('单击 选用');
  await page.getByRole('button', { name: '更新 日常订阅 · 工作与生活.yaml' }).click();
  await expect(hints).toContainText('Enter 更新');
  await expect(hints).not.toContainText('单击');
  await expect(first.locator('[data-updated]')).toHaveText('刚刚');
  await second.click();
  await expect(page.locator('.demo-message')).toHaveText('示例订阅已更新');
  await expect(page.getByRole('dialog')).toBeHidden();
  await page.keyboard.press('ArrowLeft');
  await hints.getByRole('button', { name: 'Enter 设置' }).click();
  await expect(page.getByRole('dialog', { name: '订阅设置' })).toContainText('日常订阅');
  await page.keyboard.press('Escape');
  await expect(second).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: '日常订阅 · 工作与生活.yaml 菜单' }).focus();
  await hints.getByRole('button', { name: 'Enter 菜单' }).click();
  await page.getByRole('button', { name: '选用', exact: true }).click();
  await expect(first).toHaveAttribute('aria-pressed', 'true');
});

// Measure layout independently of any page scroll during focus or touch.
function controlBounds(el: HTMLElement) {
  return { x: el.offsetLeft, y: el.offsetTop, width: el.offsetWidth, height: el.offsetHeight };
}

test.describe('窄屏触控', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 800 } });
  test('窄屏可在概览点选成员，选项不会越过视口', async ({ page }) => {
    await page.locator('#demo').press('1');
    await page.setViewportSize({ width: 320, height: 650 });
    const card = page.getByRole('region', { name: '路由模式' });
    await card.locator('[data-action="group"]').tap();
    await page.getByRole('dialog', { name: '查看分组' }).getByRole('button', { name: 'PROXY' }).tap();
    const member = card.locator('[data-action="member"]');
    await member.tap();
    const option = card.getByRole('option', { name: '台北 03' });
    await expect(option).toBeInViewport();
    const rect = (await page.locator('#route-members').boundingBox())!;
    expect(rect.x).toBeGreaterThanOrEqual(0);
    expect(rect.x + rect.width).toBeLessThanOrEqual(320);
    expect(rect.y).toBeGreaterThanOrEqual(0);
    expect(rect.y + rect.height).toBeLessThanOrEqual(650);
    await option.tap();
    await expect(member).toHaveText('台北 03');
    await expect(option).toBeHidden();
  });
  test('筛选计数与连接标签共用一行，搜索框保持原位', async ({ page }) => {
    await page.locator('.hero .secondary').tap();
    await page.getByRole('button', { name: '菜单', exact: true }).tap();
    await page.getByRole('button', { name: '4 连接' }).tap();
    const count = page.locator('[data-count-label]');
    const input = page.getByRole('searchbox', { name: '搜索连接' });
    await expect(count).toBeEmpty();
    const bounds = await input.evaluate(controlBounds);
    await input.fill('github');
    await expect(count).toHaveText('1 / 3');
    await expect(count).toBeVisible();
    expect(await input.evaluate(controlBounds)).toEqual(bounds);
    expect((await count.evaluate(controlBounds)).y).toBeLessThan(bounds.y);
  });
  test('手机上四个演示排成两行，操作结果在可视区域', async ({ page }) => {
    const tours = page.getByRole('group', { name: '自动演示' });
    await expect(tours).toBeHidden();
    const toggle = page.locator('.tour-toggle');
    await toggle.tap();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const label = await toggle.boundingBox();
    const strip = await tours.boundingBox();
    expect(strip!.y).toBeGreaterThanOrEqual(label!.y + label!.height);
    expect(await tours.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    const boxes = await tours.getByRole('button').evaluateAll(items => items.map(item => item.getBoundingClientRect()));
    expect(boxes).toHaveLength(4);
    expect(boxes[0].y).toBe(boxes[1].y);
    expect(boxes[2].y).toBe(boxes[3].y);
    expect(boxes[2].y).toBeGreaterThan(boxes[0].y);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await tours.getByRole('button', { name: '终端代理' }).tap();
    await expect(page.locator('[data-proxy-state]')).toHaveText('◌ 退出后开启', { timeout: 15_000 });
    await expect(page.locator('.tour-result')).toContainText('在 lazyclash 中按 q，按提示激活当前终端代理');
    await expect(page.locator('[data-action="proxy"]')).toBeInViewport({ ratio: .99 });
  });
  test('轻触直接选用，不显示鼠标悬停提示', async ({ page }) => {
    const button = (name: string) => page.getByRole('button', { name, exact: true });
    await button('菜单').tap();
    await button('3 订阅').tap();
    await expect(page.locator('[data-sub="1"] [data-date]')).toBeVisible();
    await page.locator('[data-sub="1"]').tap();
    await expect(page.locator('[data-sub="1"]')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByRole('dialog')).toBeHidden();
    await expect(page.locator('.hint')).not.toContainText('单击');
    await button('菜单').tap();
    await button('1 概览').tap();
    await expect(page.locator('.quota-card')).toContainText('备用订阅');
    await expect(page.locator('[data-subtitle]')).toHaveText('备用订阅 · 出差.yaml');
    expect(await page.locator('[data-subtitle]').evaluate(el => getComputedStyle(el, '::before').content)).toBe('none');
  });
});

test('放大后直接按 Esc 还原窗口，保留展开的代理组', async ({ page }) => {
  const expand = page.locator('#expand');
  await expand.click();
  await expect(expand).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.locator('#demo-window')).toBeHidden();
  await expect(expand).toBeFocused();
  await expect(page.getByRole('button', { name: 'PROXY', exact: true })).toHaveAttribute('aria-expanded', 'true');
});

test('切换订阅、路由与放大模式，演示不会发起请求', async ({ page }) => {
  const requests: string[] = [];
  await page.waitForLoadState('networkidle');
  page.on('request', request => requests.push(request.url()));
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await button('放大演示').click();
  await expect(page.locator('#demo-window')).toBeVisible();
  await button('3 订阅').click();
  await expect(page.locator('[data-sub="0"]')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.subscriptions')).not.toContainText(/选用|已用|%/);
  await expect(page.locator('[data-sub="0"] [data-used]')).toHaveText('3.0 GiB / 10.0 GiB');
  await expect(button('更新 日常订阅 · 工作与生活.yaml')).toHaveAttribute('title', '更新');
  await expect(page.locator('[data-sub="1"] [data-date]')).toHaveText('2027-03-01');
  await expect(page.locator('.subscriptions')).not.toContainText('到期');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('dialog', { name: '订阅设置' })).toContainText('备用订阅');
  await page.keyboard.press('Escape');
  await page.keyboard.press('m');
  await button('选用').click();
  await expect(page.locator('[data-sub="1"]')).toHaveAttribute('aria-pressed', 'true');
  await button('2 代理').click();
  await button('PROXY').click();
  await expect(button('东京 02')).toBeHidden();
  await button('香港 03').click();
  await button('还原演示').click();
  await expect(page.getByRole('dialog')).toBeHidden();
  await button('1 概览').click();
  await expect(page.locator('.overview [data-node]:visible')).toHaveText('香港 03');
  await expect(page.locator('.quota-card')).toContainText('备用订阅');
  await expect(page.locator('[data-usage]')).toHaveText('14.0 GiB / 50.0 GiB');
  await expect(page.locator('[data-expires]')).toHaveText('2027-03-01');
  await expect(page.locator('.quota progress')).toHaveAttribute('value', '28');
  await button('测试全部站点').click();
  await expect(page.locator('.probes button').last()).toContainText(/\d+ ms/);
  await button('全局').click();
  await expect(page.locator('[data-action="group"]')).toHaveText('GLOBAL');
  await button('直连').click();
  await button('4 连接').click();
  await button('example.com:443').click();
  const detail = page.getByRole('dialog', { name: '连接详情' });
  await expect(detail).toContainText('直连模式');
  await expect(detail).toContainText('DIRECT');
  await button('返回').click();
  await button('放大演示').click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toBeHidden();
  expect(requests).toEqual([]);
});

test('连接按条件查找，核对目标后关闭，历史记录保留原路径', async ({ page }) => {
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('4');
  await page.keyboard.press('p');
  await expect(page.locator('[data-freeze]')).toHaveText('恢复');
  await page.keyboard.press('/');
  const search = page.getByRole('searchbox', { name: '搜索连接' });
  const count = page.locator('[data-count-label]');
  const bounds = await search.evaluate(controlBounds);
  await expect(count).toBeEmpty();
  await search.fill('   ');
  await expect(count).toBeEmpty();
  await expect(page.locator('.conn-entry:visible')).toHaveCount(3);
  await search.fill('203.0.113.41');
  await expect(count).toHaveText('1 / 3');
  expect(await search.evaluate(controlBounds)).toEqual(bounds);
  await expect(page.locator('.conn-entry:visible')).toHaveCount(1);
  await page.keyboard.press('Enter');
  await page.keyboard.press('x');
  await expect(page.getByRole('button', { name: '取消', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.locator('[data-opened]')).toHaveText('活动中 3');
  await page.keyboard.press('x');
  await page.getByRole('button', { name: '确认关闭' }).click();
  await expect(page.locator('[data-opened]')).toHaveText('活动中 2');
  await page.keyboard.press('1');
  await expect(page.locator('#active-count')).toHaveText('2');
  await page.getByRole('button', { name: '直连', exact: true }).click();
  await page.keyboard.press('4');
  await page.keyboard.press('v');
  await page.getByRole('button', { name: 'api.github.com:443' }).click();
  await expect(page.getByRole('dialog')).toContainText('PROXY → 香港 01');
});

test('规则可以跳转代理组并返回，日志支持搜索、过滤和暂停', async ({ page }) => {
  await page.locator('.hero .secondary').click();
  await page.keyboard.press('5');
  await page.keyboard.press('/');
  const search = page.getByRole('searchbox', { name: '搜索规则' });
  await search.fill('[');
  await page.getByRole('button', { name: '正则表达式' }).click();
  await expect(search).toHaveAttribute('aria-invalid', 'true');
  await search.fill('^github');
  await search.press('Enter');
  const rule = page.locator('.tool-row:visible .demo-rule');
  await expect(rule).toBeFocused();
  await page.keyboard.press('ArrowRight');
  await expect(page.getByRole('button', { name: 'PROXY', exact: true })).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Backspace');
  await expect(rule).toBeFocused();
  await page.keyboard.press('6');
  await expect(page.locator('[data-clear-logs]')).toHaveText('清空');
  await expect(page.locator('[data-clear-logs]')).toHaveAttribute('title', '清空全部本地日志');
  const hints = page.locator('.hint');
  await expect(hints.getByRole('button', { name: 'f/空格 暂停' })).toBeVisible();
  await page.keyboard.press('f');
  await expect(page.locator('.tool-status')).toContainText('已暂停');
  await hints.getByRole('button', { name: 'f/空格 恢复' }).click();
  await expect(page.locator('.tool-status')).toContainText('跟随最新');
  await page.keyboard.press('Space');
  await expect(page.locator('.tool-status')).toContainText('已暂停');
  await page.keyboard.press('/');
  await page.getByRole('searchbox', { name: '搜索日志' }).fill('github');
  await page.getByRole('combobox', { name: '日志级别' }).selectOption('WARN');
  const logs = page.locator('.demo-log-list > div:visible');
  await expect(logs.first()).toContainText('WARN');
  await expect(logs.first()).toContainText('github');
  await page.keyboard.press('Escape');
  await page.keyboard.press('End');
  await expect(page.locator('.tool-status')).toContainText('跟随最新');
});

test('设置按阅读顺序排列，宽屏按斜杠选择分区，窄屏保留入口', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.locator('#demo').press('7');
  const settings = page.locator('[data-pane="7"]');
  const sections = settings.locator('select');
  await expect(settings.locator('.page-heading')).not.toContainText('用户实例');
  await expect(settings.locator('article > div:first-child')).toHaveText(['通用设置', '内核配置', '代理设置', '内核管理']);
  await expect(sections).toBeHidden();
  await page.keyboard.press('/');
  await expect(sections).toBeFocused();
  await sections.selectOption({ label: '内核管理' });
  await expect(settings.locator('article').first().getByRole('button', { name: '资源下载方式' })).toBeVisible();
  await expect(settings.locator('article').last()).not.toContainText('资源下载方式');
  const version = settings.locator('[data-setting="version"]');
  await expect(version).toBeFocused();
  await expect(version).toContainText('内核版本');
  await expect(version.locator('span').last()).toHaveText('Mihomo v1.19.33 ❯');
  await expect(settings.locator('article').last()).toContainText('systemd（用户级）');
  await expect(settings.locator('article').last()).toContainText('开机自启');
  await expect(settings.locator('article').last()).not.toContainText('无需登录');
  await expect(settings.locator('[data-setting="core-status"] span').last()).toHaveText('● 运行中 重启');
  await expect(sections).toBeHidden();
  const proxy = settings.locator('[data-setting="proxy"]');
  const rowSize = () => proxy.evaluate((el: HTMLElement) => [el.offsetWidth, el.offsetHeight]);
  const initialSize = await rowSize();
  await proxy.hover({ position: { x: 2, y: 3 } });
  await expect(proxy).toHaveCSS('background-color', 'rgb(29, 39, 49)');
  await expect(version).toBeFocused();
  expect(await rowSize()).toEqual(initialSize);
  await settings.locator('[data-setting="preview"]').first().hover();
  await expect(proxy).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  for (const key of ['language', 'theme', 'hints']) {
    const row = settings.locator(`[data-setting="${key}"]`);
    const control = row.locator('span').last();
    await control.hover();
    await expect(row).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await expect(control).toHaveCSS('background-color', 'rgb(60, 68, 76)');
    await row.locator('span').first().hover();
    await expect(control).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await expect(row).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await row.hover({ position: { x: 2, y: 3 } });
    await expect(row).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
    await expect(version).toBeFocused();
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(sections).toBeVisible();
  await sections.selectOption({ label: '代理设置' });
  await expect(settings.locator('[data-setting="proxy"]')).toBeFocused();
});

test('关于入口保留当前页和焦点，检查更新只使用演示数据', async ({ page }) => {
  const logo = page.getByRole('button', { name: '关于 lazyClash' });
  await logo.click();
  await expect(page.locator('#sheet-title')).toHaveText('关于 lazyClash');
  await expect(page.locator('.sheet-body')).toContainText('lazyClash dev');
  await expect(page.locator('.sheet-body')).not.toContainText('无法与正式版本比较');
  await page.keyboard.press('u');
  await expect(page.locator('.sheet-body')).toContainText('无法与正式版本比较');
  await page.keyboard.press('Escape');
  await expect(logo).toBeFocused();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator('.menu-toggle').click();
  const selected = page.locator('.sections [aria-pressed=true]');
  await selected.press('a');
  await page.getByRole('button', { name: '检查更新' }).click();
  await page.keyboard.press('q');
  await expect(selected).toBeFocused();
});

test('新终端默认值与当前请求独立，底栏与内核状态跨页同步', async ({ page }) => {
  await page.locator('#demo').press('1');
  const network = page.getByRole('region', { name: '代理设置' });
  const toggle = network.getByRole('switch', { name: '终端代理' });
  await network.getByText('终端代理', { exact: true }).click();
  await expect(toggle).not.toBeChecked();
  await expect(network.getByRole('switch')).toHaveCount(3);
  await expect(network.getByRole('button')).toHaveCount(1);
  const titleWeight = await network.getByText('代理设置', { exact: true }).evaluate(el => Number(getComputedStyle(el).fontWeight));
  for (const label of ['终端代理', '系统代理', '虚拟网卡']) {
    const weight = await network.getByText(label, { exact: true }).evaluate(el => Number(getComputedStyle(el).fontWeight));
    expect(weight).toBeLessThan(titleWeight);
  }
  const desktop = network.getByRole('switch', { name: '系统代理' });
  await expect(desktop).toBeDisabled();
  await expect(desktop).toBeVisible();
  const tracks = await network.getByRole('switch').evaluateAll(items => items.map(item => {
    const thumb = getComputedStyle(item, '::before');
    const { x, width } = item.getBoundingClientRect();
    return { x, width, diameter: parseFloat(thumb.width), dot: thumb.backgroundColor, rail: getComputedStyle(item).backgroundColor };
  }));
  expect(new Set(tracks.map(t => t.x)).size).toBe(1);
  for (const track of tracks) {
    expect(track.diameter).toBeGreaterThan(0);
    expect(track.diameter).toBeLessThan(track.width);
    expect(track.dot).not.toBe(track.rail);
  }
  expect(tracks[1].dot).not.toBe(tracks[0].dot);
  const tun = network.getByRole('switch', { name: '虚拟网卡', exact: true });
  await tun.click();
  await expect(page.locator('#sheet-title')).toHaveText('为当前用户启用虚拟网卡？');
  await expect(page.getByRole('dialog')).toContainText('首次开启需要确认并授权');
  await expect(page.getByRole('button', { name: '取消', exact: true })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(tun).not.toBeChecked();
  await tun.click();
  await page.getByRole('button', { name: '模拟开启' }).click();
  await expect(tun).toBeChecked();
  await page.getByRole('button', { name: '打开代理设置', exact: true }).click();
  await expect(page.getByRole('button', { name: /lazyclash dev/i })).toHaveCount(0);
  const proxy = page.locator('[data-setting="proxy"]');
  await expect(proxy).toBeFocused();
  const terminalStatus = proxy.locator('span').last();
  await expect(terminalStatus).toHaveText('已关闭 ❯');
  const nic = page.locator('[data-setting="tun"]');
  await expect(nic.getByText('虚拟网卡', { exact: true })).toBeVisible();
  await expect(nic.locator('span').last()).toHaveText('已开启 ❯');
  await nic.click();
  await expect(page.locator('#sheet-title')).toHaveText('虚拟网卡设置');
  await page.keyboard.press('Escape');
  await expect(page.locator('[data-setting="ports"]')).toHaveCount(1);
  await page.locator('[data-setting="desktop"]').click();
  await expect(page.locator('#sheet-title')).toHaveText('系统代理设置');
  await page.keyboard.press('Escape');
  const bypass = page.locator('[data-setting="bypass"]');
  await expect(bypass.locator('span').last()).toHaveText('默认 ❯');
  await bypass.click();
  await expect(page.locator('#sheet-title')).toHaveText('绕过规则');
  await expect(page.locator('.sheet-body').getByText('无 ▸', { exact: true })).toHaveCount(2);
  for (const label of ['公共规则', '终端代理专用', '系统代理专用']) {
    await expect(page.getByText(label, { exact: true })).toBeVisible();
  }
  await page.keyboard.press('Escape');
  await proxy.click();
  await page.getByRole('button', { name: '新终端默认开启', exact: true }).click();
  await expect(terminalStatus).toHaveText('已关闭 ❯');
  await proxy.click();
  await expect(page.getByRole('button', { name: '新终端默认关闭', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await page.getByText('7897 ❯', { exact: true }).click();
  await expect(page.locator('#sheet-title')).toHaveText('编辑代理端口');
  await page.keyboard.press('Escape');
  await page.locator('[data-setting="hints"]').click();
  await expect(page.locator('.shortcut-bar')).toBeHidden();
  await page.locator('[data-setting="hints"]').click();
  await expect(page.locator('.shortcut-bar')).toBeVisible();
  await page.getByRole('button', { name: '连接与 DNS' }).click();
  await expect(page.getByText('DNS 覆写', { exact: true })).toBeVisible();
  await page.keyboard.press('1');
  await expect(toggle).not.toBeChecked();
  await toggle.click();
  await expect(page.locator('[data-proxy-state]')).toContainText('退出后开启');
  await expect(toggle).toBeChecked();
  await toggle.click();
  await expect(page.locator('[data-proxy-state]')).toHaveText('已关闭');
  await expect(toggle).not.toBeChecked();
  const card = page.locator('.core-card');
  await card.locator('.core-label').click();
  await expect(card.locator('.core-label')).toHaveText('运行中');
  await card.getByRole('button', { name: '停止', exact: true }).click();
  await expect(toggle).toBeVisible();
  await expect(toggle).toBeDisabled();
  await expect(tun).toBeChecked();
  await expect(network.locator('#demo-tun-status')).toHaveText('启动时开启');
  await expect(card.locator('.uptime')).toBeEmpty();
  await expect(page.locator('.side-status .core-label')).toHaveText('已停止');
  await expect(page.locator('[data-setting="core-status"] span').last()).toHaveText('○ 已停止 启动');
  await page.keyboard.press('2');
  await expect(page.locator('.px-empty')).toContainText('启动内核');
  await page.keyboard.press('1');
  await card.getByRole('button', { name: '启动', exact: true }).click();
  await expect(card.locator('.uptime')).toHaveText(/^00:00:\d{2}$/);
  await expect(page.locator('.side-status .core-label')).toHaveText('运行中');
});

test.describe('禁用 JavaScript', () => {
  test.use({ javaScriptEnabled: false });
  test('保留真实界面预览与安装步骤', async ({ page }) => {
    await expect(page.locator('.sleepcat img')).toBeVisible();
    await expect(page.locator('.sleepcat button')).toBeHidden();
    const image = page.getByRole('img', { name: /终端中的概览页/ });
    await expect(image).toBeVisible();
    expect(await image.evaluate(el => (el as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
    await expect(page.locator('.terminal')).toBeHidden();
    const install = page.locator('#install');
    await expect(install.getByRole('heading', { name: '安装 lazyclash' })).toBeVisible();
    await expect(install.getByRole('button')).toHaveCount(0);
    const commands = install.locator('code:visible');
    await expect(commands).toHaveCount(1);
    await install.getByRole('radio', { name: '源码' }).check();
    await expect(commands.filter({ hasText: /\.\/bin\/lazyclash$/ })).toHaveCount(1);
    await expect(commands.filter({ hasText: 'go install .' })).toHaveCount(0);
    await expect(install.getByRole('link', { name: '下载发行包' })).toBeVisible();
    await expect(page.locator('.demo-title')).toBeHidden();
    await expect(page.locator('.hero .secondary')).toHaveAttribute('href', '#demo');
    await expect(page.locator('.lakebed')).toBeVisible();
    await page.locator('.back-top').click();
    await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
  });
});

test('手机上可从菜单搜索选用节点，七页均无横向溢出', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.locator('.hero .secondary').click();
  await page.evaluate(() => document.fonts.ready);
  for (const width of viewportWidths) {
    await page.setViewportSize({ width, height: 850 });
    for (const key of '1234567') {
      await page.keyboard.press(key);
      const overflow = await page.evaluate(() =>
        [...document.querySelectorAll('html, .terminal, .screen, .page-actions, .routing, .group-info, .legend, .sub-card, .px-head, .tool-tabs')]
          .filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className),
      );
      expect(overflow, '页面 ' + key + ' 窗口宽度 ' + width).toEqual([]);
    }
  }
  await page.setViewportSize({ width: 360, height: 800 });
  await page.locator('#demo').evaluate(el => el.scrollIntoView());
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await expect(page.locator('#toggle-traffic')).toBeHidden();
  await page.keyboard.press('1');
  await button('播放流量演示').click();
  await button('暂停流量演示').click();
  await expect(page.locator('.readings')).toBeVisible();
  await expect(page.locator('.readings [data-rate="down"]')).toHaveText(await page.locator('#down').innerText());
  await expect(page.locator('.traffic #toggle-traffic')).toBeInViewport();
  await page.locator('.traffic').press('Home');
  await expect(page.locator('.group-info')).toBeInViewport();
  await button('演示快捷键').click();
  await expect(button('返回')).toBeInViewport();
  await page.keyboard.press('Shift+Tab');
  await expect(button('隐藏底栏')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(button('返回')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(button('2 代理')).toBeHidden();
  await button('菜单').click();
  await button('2 代理').click();
  await button('PROXY').click();
  await button('搜索代理').click();
  const search = page.getByRole('searchbox', { name: '搜索代理组或节点' });
  await search.fill('没有这个节点');
  await expect(page.getByText('未找到匹配的节点')).toBeVisible();
  await search.fill('新加坡');
  await button('新加坡 02').click();
  await expect(button('新加坡 02')).toHaveAttribute('aria-pressed', 'true');
  await button('菜单').click();
  await button('1 概览').click();
  await expect(page.locator('[data-action="group"]')).toHaveText('PROXY');
  await expect(page.locator('.overview [data-node]:visible')).toHaveText('新加坡 02');
});

function scene(page: Page) {
  return page.evaluate(() => {
    const canvas = document.querySelector<HTMLCanvasElement>('.land canvas')!;
    const water = document.querySelector<HTMLCanvasElement>('.water canvas')!;
    const context = canvas.getContext('2d')!;
    const at = (x: number, y: number) => '#' + [...context.getImageData(x, y, 1, 1).data.slice(0, 3)]
      .map(value => value.toString(16).padStart(2, '0')).join('');
    const bounds = canvas.getBoundingClientRect();
    const unit = bounds.width / canvas.width;
    const sun = canvas.width - Math.min(Math.trunc(canvas.width * 15 / 100), Math.max(6, Math.trunc((canvas.width - 56) / 4)));
    return {
      size: [canvas.width, canvas.height, unit],
      water: [water.width, Math.round(water.getBoundingClientRect().bottom - document.querySelector('.water')!.getBoundingClientRect().bottom)],
      gradient: getComputedStyle(document.querySelector('.shore')!).backgroundImage,
      mask: getComputedStyle(canvas).maskImage,
      sky: at(4, 20), eye: at(canvas.width / 2 - 9, 37),
      sunAt: [bounds.left + (sun + .5) * unit, bounds.top + 8.5 * unit],
      catAt: [bounds.left + bounds.width / 2, bounds.top + 38 * unit],
      center: document.documentElement.clientWidth / 2,
    };
  });
}

test('湖边场景按像素绘制，日月切换主题，点猫或复制命令会让它眯眼微笑', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('./zh/#install');
  await expect(page.getByRole('heading', { name: '安装 lazyclash' })).toBeInViewport();
  const night = await scene(page);
  expect(night.size).toEqual([360, 48, 4]);
  expect(night.water[0]).toBe(360);
  expect(night.water[1]).toBeGreaterThanOrEqual(0);
  expect(night.gradient).toContain('rgb(23, 29, 36)');
  expect(night.mask).toContain('linear-gradient');
  expect(night.sky).toBe('#1a2d69');
  expect(night.eye).not.toBe('#f3faff');
  expect(night.catAt[0]).toBeCloseTo(night.center, 0);
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'night');

  await page.mouse.click(night.catAt[0], night.catAt[1]);
  expect((await scene(page)).eye).toBe('#f3faff');
  await expect.poll(async () => (await scene(page)).eye).not.toBe('#f3faff');

  await page.mouse.move(night.sunAt[0], night.sunAt[1]);
  await expect(page.locator('[data-sky-toggle]')).toHaveAttribute('title', '切换到浅色模式');
  await page.mouse.click(night.sunAt[0], night.sunAt[1]);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  expect(await scene(page)).toMatchObject({ gradient: expect.stringContaining('rgb(248, 250, 251)'), sky: '#b3e3ff' });
  await expect(page.locator('.lakebed')).toHaveAttribute('data-sky', 'day');
  await expect(page.locator('[data-setting="theme"]')).toContainText('浅色');

  await page.evaluate(() => { navigator.clipboard.writeText = async () => {}; });
  await page.locator('#install [data-install-copy]:visible').first().click();
  expect((await scene(page)).eye).toBe('#f3faff');

  // With motion allowed, the sky passes through dusk on the way back to night.
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  const skies = await page.evaluate(async () => {
    const canvas = document.querySelector<HTMLCanvasElement>('.land canvas')!;
    const seen = new Set<string>();
    document.querySelector<HTMLButtonElement>('.topbar .theme-toggle')!.click();
    for (let i = 0; i < 50; i++) {
      seen.add(canvas.getContext('2d')!.getImageData(4, 20, 1, 1).data.slice(0, 3).join());
      await new Promise(resolve => setTimeout(resolve, 50));
    }
    return seen.size;
  });
  expect(skies).toBeGreaterThanOrEqual(5);
  expect(await scene(page)).toMatchObject({ gradient: night.gradient, sky: '#1a2d69' });
});

test('键盘从安装步骤进入湖景，可切换昼夜、摸猫并继续到页脚', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('./#install');
  const sky = page.getByRole('button', { name: 'Switch day and night by the lake' });
  const cat = page.getByRole('button', { name: 'Pet the cat' });
  await page.locator('#install .steps a').last().focus();
  await page.keyboard.press('Tab');
  await expect(sky).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(sky).toHaveAttribute('title', 'Switch to dark mode');
  await page.keyboard.press('Tab');
  await expect(cat).toBeFocused();
  await page.keyboard.press('Space');
  expect((await scene(page)).eye).toBe('#f3faff');
  await page.keyboard.press('Tab');
  await expect(page.locator('.lakebed nav a').first()).toBeFocused();
});

test('湖边场景在各宽度铺满整行，标识和猫不被裁切', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  for (const width of [320, 360, 390, 768, 1024, 1440, 1920]) {
    await page.setViewportSize({ width, height: 850 });
    // The canvas is repainted after the resize. It covers the row with less than two spare pixels.
    await expect.poll(async () => {
      const { size: [columns, , unit] } = await scene(page);
      return columns * unit >= width && columns * unit - width < 2 * unit;
    }, '铺满整行 ' + width).toBe(true);
    const { size: [columns, rows, unit] } = await scene(page);
    expect(unit).toBe(width <= 640 ? 3 : 4);
    expect(rows).toBe(48);
    expect(columns % 2, '偶数列让猫居中 ' + width).toBe(0);
    expect(columns, '放得下完整的标识 ' + width).toBeGreaterThanOrEqual(72);
    expect(await page.locator('.lakebed nav').evaluate(el =>
      el.getBoundingClientRect().width === document.documentElement.clientWidth), '湖面底色延伸至页脚两侧').toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), '无横向溢出 ' + width).toBe(true);
  }
});
