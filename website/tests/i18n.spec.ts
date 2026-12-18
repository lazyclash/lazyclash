import { expect, test, type Page } from '@playwright/test';
import { sections } from '../src/i18n/locale';

const guides = ['start', 'proxy', 'subscriptions', 'troubleshoot', 'background', 'permissions', 'shortcuts'];

async function expectTabIcon(page: Page) {
  const icons = page.locator('link[rel~="icon"]');
  await expect(icons.first()).toHaveAttribute('href', '/lazyclash/icon.png');
  await expect(icons.last()).toHaveAttribute('href', '/lazyclash/sleepcat.svg');
  await expect(icons.last()).toHaveAttribute('type', 'image/svg+xml');
  await expect(icons.last()).toHaveAttribute('sizes', 'any');
}

test.beforeEach(async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
});

for (const locale of ['zh-CN', 'zh-TW', 'en-US', 'fr-FR']) {
  test.describe(locale, () => {
    test.use({ locale });
    test('根地址直接提供英文内容，中文浏览器首次访问提示切换', async ({ page }) => {
      await page.goto('./?from=link#demo/nodes');
      await expect(page).toHaveURL('./?from=link#demo/nodes');
      await expect(page.locator('html')).toHaveAttribute('lang', 'en');
      await expect(page.locator('.tours')).toHaveAttribute('data-playing', 'nodes');
      await expect(page.locator('link[hreflang="x-default"]')).toHaveAttribute('href', 'https://nelvko.github.io/lazyclash/');
      await expect(page.locator('.language[data-suggested]')).toHaveCount(locale.startsWith('zh') ? 1 : 0);
      await page.goto('./');
      await expect(page.locator('.language[data-suggested]')).toHaveCount(0);
    });
  });
}

test('手动选择保留语言偏好，直接访问始终使用地址对应的语言', async ({ page }) => {
  await page.goto('./zh/guide/start/');
  await page.getByRole('link', { name: 'English' }).click();
  await expect(page).toHaveURL('./guide/start/');
  await page.goto('./zh/#demo');
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await page.goto('./');
  await expect(page.locator('.language[data-suggested]')).toHaveCount(0);
  await page.getByRole('link', { name: '简体中文' }).click();
  await expect(page).toHaveURL('./zh/');
  await page.goto('./guide/start/');
  await expect(page.locator('h1')).toHaveText('Get started');
  await page.goto('./');
  await expect(page).toHaveURL('./');
  await expect(page.locator('.language[data-suggested]')).toBeVisible();
});

test('浏览器禁止存储时仍可切换语言', async ({ page }) => {
  await page.addInitScript(() => {
    for (const name of ['localStorage', 'sessionStorage']) {
      Object.defineProperty(window, name, { get() { throw new DOMException('Disabled', 'SecurityError'); } });
    }
  });
  await page.goto('./');
  await page.getByRole('link', { name: '简体中文' }).click();
  await expect(page).toHaveURL('./zh/');
  await page.getByRole('link', { name: 'English' }).click();
  await expect(page).toHaveURL('./');
});

test('中英文首页在窄屏和布局切换点保留导航，窄屏按需展开四个任务', async ({ page }) => {
  for (const path of ['./zh/', './']) {
    await page.goto(path);
    await page.evaluate(() => document.fonts.ready);
    await expect(page.locator('.topbar [href="#install"], .topbar [href="#demo"]')).toHaveCount(0);
    await expect(page.locator('.hero .primary')).toHaveAttribute('href', '#install');
    for (const width of [320, 352, 353, 360, 361, 390, 401, 480, 481, 580, 768, 936, 992, 1366]) {
      await page.setViewportSize({ width, height: width === 320 ? 568 : 800 });
      const layout = await page.evaluate(() => {
        const rect = (s: string) => document.querySelector(s)!.getBoundingClientRect();
        const tasks = [...document.querySelectorAll<HTMLElement>('[data-tour]:not([hidden])')];
        return {
          footerRows: new Set([...document.querySelectorAll('.lakebed nav a:not(.back-top)')].map(a => a.getBoundingClientRect().top)).size,
          gap: rect('.topbar .language').left - rect('.topbar .repo').right,
          navTargets: [...document.querySelectorAll('.topbar nav :is(a, button)')]
            .every(el => el.clientWidth >= 44 && el.clientHeight >= 44),
          clipped: [document.documentElement, document.querySelector('.window-bar')!,
            document.querySelector('.tours')!, ...tasks].some(el => el.scrollWidth > el.clientWidth + 1),
          collapsed: rect('.tour-toggle').width > 0,
          visibleTasks: tasks.filter(button => button.clientHeight > 0).length,
        };
      });
      await expect(page.locator('.topbar .guide-link')).toHaveText(
        path === './' ? 'Docs' : '文档', { useInnerText: true },
      );
      expect(layout.navTargets, path + width).toBe(true);
      expect(layout.footerRows, path + width).toBe(width <= 512 ? 2 : 1);
      expect(layout.gap, path + width).toBeGreaterThan(10);
      expect(layout.clipped, path + width).toBe(false);
      expect(layout.visibleTasks, path + width).toBe(layout.collapsed ? 0 : 4);
      if (layout.collapsed) {
        const toggle = page.locator('.tour-toggle');
        await toggle.click();
        await expect(page.locator('.tours [data-tour]:visible')).toHaveCount(4);
        expect(await page.locator('.tours [data-tour]:visible').evaluateAll(els => els.every(el => el.clientHeight >= 44))).toBe(true);
        await toggle.click();
      }
    }
  }
});

test('英文首屏为完整标题和操作按钮预留空间，终端底栏保持可见', async ({ page }) => {
  await page.goto('./');
  await page.evaluate(() => document.fonts.ready);
  await page.locator('.hero .secondary').click();
  for (const width of [992, 1024, 1153, 1184, 1280, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    await page.locator('#demo').evaluate(el => el.scrollIntoView());
    const bounds = await page.evaluate(() => {
      const rect = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
      const actions = document.querySelector('.hero .actions')!;
      return {
        gap: rect('.terminal').top - Math.max(rect('.actions').bottom, rect('.intro').bottom),
        bottom: rect('.shortcut-bar').bottom,
        clipped: actions.scrollWidth > actions.clientWidth,
      };
    });
    expect(bounds.gap, String(width)).toBeGreaterThan(10);
    expect(bounds.bottom, String(width)).toBeLessThanOrEqual(900);
    expect(bounds.clipped).toBe(false);
  }
});

test('侧栏焦点箭头紧随中英文标签的实际宽度，保持在文字左侧', async ({ page }) => {
  await page.setViewportSize({ width: 992, height: 900 });
  for (const path of ['./zh/', './']) {
    await page.goto(path);
    await page.evaluate(() => document.fonts.ready);
    await page.locator('#demo').focus();
    await page.keyboard.press('ArrowUp');
    for (let i = 1; i <= 7; i++) {
      const item = page.locator('.sections [aria-pressed=true]');
      await expect(item).toHaveAttribute('data-page', String(i));
      const spacing = await item.locator('span').evaluate(el => {
        const label = el.getBoundingClientRect();
        const marker = getComputedStyle(el, '::before');
        const right = label.right - parseFloat(marker.right);
        return {
          gap: label.left - right,
          inset: right - parseFloat(marker.width) - el.parentElement!.getBoundingClientRect().left,
        };
      });
      expect(spacing.gap).toBeGreaterThan(0);
      expect(spacing.inset).toBeGreaterThan(0);
      await page.keyboard.press('ArrowDown');
    }
  }
});

test('站点地图只列出英文根路径和中文前缀下的首页与指南', async ({ request }) => {
  const sitemap = await request.get('./sitemap-0.xml');
  expect(sitemap.ok()).toBe(true);
  const urls = [...(await sitemap.text()).matchAll(/<loc>([^<]+)<\/loc>/g)].map(match => match[1]);
  const site = 'https://nelvko.github.io/lazyclash/';
  const paths = ['', ...guides.map(slug => 'guide/' + slug + '/')];
  expect(urls.sort()).toEqual(paths.flatMap(path => [site + path, site + 'zh/' + path]).sort());
});

test('中英文首页与七篇指南互相链接，所有章节都有匹配的语言锚点', async ({ page }) => {
  const pairs: Record<string, string> = {};
  for (const path of ['', ...guides.map(slug => 'guide/' + slug + '/')]) {
    const headings: string[][] = [];
    for (const root of ['zh/', '']) {
      const response = await page.goto('./' + root + path);
      expect(response?.status()).toBe(200);
      const english = root === '';
      const lang = english ? 'en' : 'zh-CN';
      const other = english ? 'zh-CN' : 'en';
      await expect(page.locator('html')).toHaveAttribute('lang', lang);
      await expectTabIcon(page);
      if (!path) {
        await expect(page.locator('.intro p')).toHaveText(english
          ? 'Bring a familiar GUI experience to your terminal.'
          : '将熟悉的 GUI 操作体验带入终端。');
        await expect(page.locator('meta[property="og:description"]')).toHaveAttribute('content', /Mihomo.*SSH/);
      }
      const url = 'https://nelvko.github.io/lazyclash/' + root + path;
      await expect(page.locator('link[rel=canonical]')).toHaveAttribute('href', url);
      await expect(page.locator('link[hreflang="' + lang + '"]')).toHaveAttribute('href', url);
      const target = '/lazyclash/' + (english ? 'zh/' : '') + path;
      await expect(page.locator('a[data-site-language]:visible')).toHaveAttribute('hreflang', other);
      expect(await page.locator('a[data-site-language]:visible').evaluate(a => (a as HTMLAnchorElement).pathname)).toEqual(target);
      await expect(page.locator('meta[property="og:image"]')).toHaveAttribute('content', 'https://nelvko.github.io/lazyclash/' + root + 'share.png');
      await expect(page.locator('meta[property="og:image:alt"]')).toHaveAttribute('content', english ? /sleeping cat/ : /睡猫/);
      await expect(page.locator('meta[name="twitter:card"]')).toHaveAttribute('content', 'summary_large_image');
      headings.push(await page.locator('.sl-markdown-content :is(h2, h3)').evaluateAll(elements => elements.map(el => el.id)));
      if (path && english) {
        await expect(page.locator('.expressive-code button[title="复制到剪贴板"]')).toHaveCount(0);
        await expect(page.locator('nav.sidebar')).toContainText('Troubleshoot connections');
      }
    }
    expect(headings[0]).toHaveLength(headings[1].length);
    headings[0].forEach((id, index) => { pairs[id] = headings[1][index]; });
  }
  expect(pairs).toEqual(sections);
});

test('跨语言切换保留章节、演示任务与主题', async ({ page }) => {
  await page.goto('./zh/guide/start/#安装内核');
  await page.getByRole('button', { name: '切换到浅色模式' }).click();
  await page.getByRole('link', { name: 'English' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/guide\/start\/#install-the-core$/);
  await expect(page.locator('#install-the-core')).toBeInViewport();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.locator('a[href$="#demo/nodes"]').click();
  await expect(page.locator('.tour-caption')).toContainText('Open Proxies');
  await page.getByRole('link', { name: '简体中文' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/zh\/#demo\/nodes$/);
  await expect(page.locator('.tour-caption')).toContainText('打开「代理」');
  await page.locator('#reset-demo').click();
  await page.keyboard.press('7');
  await page.locator('[data-setting="language"]').click();
  await page.getByRole('button', { name: 'English' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/#demo\/7$/);
  await expect(page.locator('[data-setting="language"]')).toContainText('English');
  await expect(page.locator('[data-setting="theme"]')).toContainText('Light');
});

test('从快速开始进入测速，切换语言后可返回对应的第 4 步', async ({ page }) => {
  await page.clock.install();
  for (const [from, to, section] of [['', 'zh/', '启动并选择节点'], ['zh/', '', 'start-and-select-a-node']]) {
    await page.goto('./' + from + 'guide/start/');
    await page.locator('a[href$="#demo/nodes"]').click();
    await page.locator('.topbar [data-site-language]').click();
    await expect(page.locator('.tour-caption')).toContainText(to === '' ? 'Open Proxies' : '打开「代理」');
    await page.clock.runFor(12000);
    const guide = page.locator('[data-guide]');
    await expect(guide).toHaveAccessibleName(to === '' ? /Step 4/ : '返回快速开始 · 第 4 步');
    await guide.click();
    expect(new URL(page.url()).pathname).toBe('/lazyclash/' + to + 'guide/start/');
    await expect(page.locator('h2[id="' + section + '"]')).toBeInViewport();
  }
});

test('切换语言后提供对应的安装命令、复制反馈和指南链接', async ({ page }) => {
  await page.goto('./zh/#install');
  await page.getByRole('link', { name: 'English' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/#install$/);
  const install = page.locator('#install');
  await expect(install).not.toContainText(/first stable release|opens after/i);
  await expect(install.locator('dt')).toHaveText(['Linux', 'Windows', 'macOS']);
  await expect(install.locator('dd')).toHaveText(['amd64 / arm64', 'Coming soon', 'Coming soon']);
  await expect(page.locator('.hero')).not.toContainText(/Windows|macOS|coming soon/i);
  await expect(install.locator('.methods')).not.toContainText(/coming soon/i);
  await expect(install.locator('.methods > label')).toHaveText(['Online install', 'npm', 'Homebrew', 'Source']);
  await expect(install.locator('.after-install')).toHaveCount(0);
  await install.getByRole('radio', { name: 'Source' }).check();
  await page.evaluate(() => {
    navigator.clipboard.writeText = async command => { document.body.dataset.copied = command; };
  });
  const copy = install.getByRole('button', { name: 'Copy Source command' });
  await copy.click();
  await expect(copy.getByRole('status')).toHaveText('Copied to clipboard');
  await expect(page.locator('body')).toHaveAttribute('data-copied', /\.\/bin\/lazyclash$/);
  await install.getByRole('link', { name: 'Import a profile' }).click();
  await expect(page.locator('#import-a-profile')).toBeInViewport();
  await expect(page.locator('.methods > label')).toHaveText(['Online install', 'npm', 'Homebrew', 'Source']);
  await expect(page.locator('.methods .after-install code:visible')).toHaveText('lazyclash --lang en');
  await page.setViewportSize({ width: 320, height: 780 });
  await page.getByRole('radio', { name: 'Source' }).check();
  await expect(page.locator('.methods code:visible')).toContainText('./bin/lazyclash --lang en');
  expect(await page.locator('.methods').evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  await expect(page.locator('.expressive-code .copy button').first()).toHaveAttribute('title', 'Copy to clipboard');
  await page.getByRole('link', { name: 'lazyclash home' }).click();
  await expect(page).toHaveURL(/\/lazyclash\/$/);
});

test('Pagefind 按当前语言检索，并将常见问题排在匹配的指南中', async ({ page }) => {
  for (const [path, query, guide] of [
    ['zh/', '端口被占用', 'proxy'], ['zh/', '连不上', 'troubleshoot'], ['zh/', '代理不生效', 'proxy'],
    ['', 'port is in use', 'proxy'], ['', 'trace a connection', 'troubleshoot'],
  ]) {
    await page.goto('./' + path + 'guide/start/');
    await page.locator('site-search [data-open-modal]').click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('textbox').fill(query);
    const results = dialog.getByRole('link');
    await expect(results.first()).toHaveAttribute('href', new RegExp('/lazyclash/' + path + 'guide/' + guide + '/'));
    const urls = await results.evaluateAll(links => links.map(el => (el as HTMLAnchorElement).pathname));
    expect(urls.every(url => url.startsWith('/lazyclash/' + path + 'guide/'))).toBe(true);
  }
});

test('常用说法优先直达相关章节，清空输入后移除推荐', async ({ page }) => {
  for (const lang of ['zh/', '']) {
    const english = lang === '';
    await page.goto('./' + lang + 'guide/start/');
    await page.locator('site-search [data-open-modal]').click();
    const dialog = page.getByRole('dialog');
    const input = dialog.getByRole('textbox');
    const first = dialog.getByRole('link').first();
    for (const [zh, en, guide, id] of [
      ['停止内核', 'stop core', 'background', '停止重启和自启'],
      ['代理没生效', 'proxy not working', 'proxy', '终端代理不生效curl-仍显示远端地址'],
      ['代理链', 'proxy chain', 'troubleshoot', '查看规则和代理链'],
      ['查看日志', 'view logs', 'troubleshoot', '查看日志'],
      ['切换节点', 'switch nodes', 'shortcuts', '按延迟选择节点'],
      ['站点延迟', 'site latency', 'troubleshoot', '站点多久能响应'],
      ['关闭代理', 'stop proxy', 'proxy', '关闭当前终端代理'],
      ['怎么切换节点？', 'How can I switch nodes?', 'shortcuts', '按延迟选择节点'],
      ['怎么查看日志', 'How do I view the logs?', 'troubleshoot', '查看日志'],
      ['关闭代理？', 'how to turn off proxy', 'proxy', '关闭当前终端代理'],
      ['请问怎么关闭内核呢？', 'How do I stop Mihomo?', 'background', '停止重启和自启'],
    ] as const) {
      await input.fill(english ? en : zh);
      await expect(first).toHaveAttribute('href', '/lazyclash/' + lang + 'guide/' + guide + '/#' + (english ? sections[id] : id));
    }
    await dialog.locator('.pagefind-ui__search-clear').click();
    await expect(dialog.locator('.guide-shortcut')).toHaveCount(0);
    await input.fill(english ? 'turn off proxy' : '关闭终端代理');
    await expect(first).toHaveClass('guide-shortcut');
    await first.click();
    await expect(page.locator(english ? '#turn-off-the-shell-proxy' : '#关闭当前终端代理')).toBeInViewport();
  }
});

test('自然问句全文无结果时用关键词重试，保留输入和语言', async ({ page }) => {
  for (const [path, query, keyword, guide] of [
    ['zh/', '请问我该怎么查询我的虚拟网卡呢？', '虚拟网卡', 'permissions'],
    ['', 'How do I check my subscription usage?', 'subscription usage', 'subscriptions'],
  ]) {
    await page.goto('./' + path + 'guide/start/');
    await page.locator('site-search [data-open-modal]').click();
    const dialog = page.getByRole('dialog');
    const input = dialog.getByRole('textbox');
    await input.fill(query);
    const retry = dialog.locator('.guide-retry');
    await expect(retry.locator('strong')).toHaveText(keyword);
    await expect(retry.locator('a').first()).toHaveAttribute('href', '/lazyclash/' + path + 'guide/' + guide + '/');
    await expect(input).toHaveValue(query);
    await expect(dialog.locator('.pagefind-ui__message')).toBeHidden();
    await input.fill('lazyclash');
    await expect(retry).toHaveCount(0);
    await expect(dialog.locator('.pagefind-ui__results a').first()).toBeVisible();
  }
});

test('英文概览卡片标题和代理设置入口与终端一致', async ({ page }) => {
  await page.goto('./#demo');
  await page.locator('#demo').press('1');
  for (const title of ['Proxy Settings', 'Routing Mode', 'Live Traffic']) {
    const card = page.getByRole('region', { name: title, exact: true });
    await expect(card.getByText(title, { exact: true })).toBeVisible();
  }
  await page.getByRole('button', { name: 'Open proxy settings', exact: true }).click();
  await expect(page.locator('[data-pane="7"] article').getByText('Proxy Settings', { exact: true })).toBeVisible();
});

test('英文代理设置和内核管理的设置项与弹窗名称一致', async ({ page }) => {
  await page.goto('./#demo');
  await page.locator('#demo').press('7');
  const settings = page.locator('[data-pane="7"]');
  const access = settings.locator('article').filter({ hasText: 'Proxy Settings' });
  await expect(access.getByText('Unavailable ❯')).toBeVisible();
  await expect(access.locator('[data-setting="bypass"]').getByText('Default ❯')).toBeVisible();
  await access.getByText('Bypass Rules', { exact: true }).click();
  await expect(page.locator('#sheet-title')).toHaveText('Bypass Rules');
  await expect(page.locator('.sheet-body').getByText('None ▸', { exact: true })).toHaveCount(2);
  await expect(page.getByText('Shared rules', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  for (const label of ['Terminal Proxy', 'System Proxy', 'TUN Mode']) {
    await access.getByText(label, { exact: true }).click();
    await expect(page.locator('#sheet-title')).toHaveText(label + ' Settings');
    await page.keyboard.press('Escape');
  }
  const management = settings.locator('article').filter({ hasText: 'Core Management' });
  for (const label of ['Core Version', 'Start on Boot']) {
    await expect(management).toContainText(label);
  }
});

test('英文内核配置的三个页签沿用 Mihomo 设置名称', async ({ page }) => {
  await page.goto('./#demo');
  await page.locator('#demo').press('7');
  const core = page.locator('[data-pane="7"] article').filter({ hasText: 'Core Settings' });
  for (const [tab, labels] of [
    ['Ports & Access', ['Allow LAN', 'User Authentication', 'External Control (API)']],
    ['Connections & DNS', ['TCP Concurrency', 'TCP Keep Alive', 'Unified Delay', 'Cache Fake-IP Mappings']],
    ['Runtime & Resources', ['Log Level', 'Process Matching Mode', 'ETag Support', 'Auto Update GEO', 'GEO File Loading Mode']],
  ] as const) {
    await core.getByRole('button', { name: tab, exact: true }).click();
    const fields = core.locator('.tool-fields:visible');
    for (const label of labels) await expect(fields.getByText(label)).toBeVisible();
  }
});

test('英文五个演示支持纯键盘接续、查看指南和退出', async ({ page }) => {
  await page.clock.install();
  await page.goto('./#demo/start');
  const next = page.locator('[data-next]');
  const guide = page.locator('[data-guide]');
  const result = page.locator('.tour-result');
  for (const [id, summary, target] of [
    ['start', 'Sample core running', 'start/#install-the-core'],
    ['nodes', 'Los Angeles 04 → Hong Kong 01', 'shortcuts/#choose-a-node-by-latency'],
    ['trace', 'DomainSuffix(github.com) → PROXY → Hong Kong 01', 'troubleshoot/#trace-a-connection'],
    ['shell', 'Quit lazyclash with q', 'proxy/#current-shell'],
    ['profile', 'Using Travel.yaml', 'subscriptions/#select-update-or-delete-a-profile'],
    ['nodes', 'Hong Kong 03 → Singapore 01', 'shortcuts/#choose-a-node-by-latency'],
  ]) {
    await expect(page).toHaveURL(new RegExp('#demo/' + id + '$'));
    await page.clock.runFor(18000);
    await expect(result).toContainText(summary);
    await expect(next).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(guide).toBeFocused();
    await expect(guide).toHaveAttribute('href', '/lazyclash/guide/' + target);
    await page.keyboard.press('Shift+Tab');
    await expect(next).toBeFocused();
    if (summary.includes('Singapore')) break;
    await page.keyboard.press('Enter');
  }
  await page.keyboard.press('Escape');
  await expect(result).toBeHidden();
  await expect(page.locator('[data-tour=nodes]')).toBeFocused();
  await page.locator('[data-tour=trace]').click();
  await page.clock.runFor(9000);
  await expect(page.getByRole('dialog', { name: 'Connection details' })).toBeVisible();
  await page.locator('#reset-demo').click();
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(page.locator('.group-info')).toContainText('Singapore 02');
});

test('中英文 404 页面在项目子路径下可用', async ({ page }) => {
  for (const root of ['zh/', '']) {
    const missing = await page.goto('./' + root + 'missing/page/');
    expect(missing?.status()).toBe(404);
    await expectTabIcon(page);
    await expect(page.locator('h1:visible')).toContainText(root === '' ? 'Page not found' : '找不到这个页面');
    await expect(page.locator('img[src$="/lake.png"]')).toHaveJSProperty('naturalWidth', 1200);
    await page.locator('.primary:visible').click();
    expect(new URL(page.url()).pathname).toBe('/lazyclash/' + root);
  }
});

test.describe('英文窄屏', () => {
  test.use({ isMobile: true, hasTouch: true, viewport: { width: 320, height: 568 } });

  test('长英文结果为右侧工具留出实际宽度，播放结束后仍可放大', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.clock.install();
    await page.goto('./#demo/start');
    await page.clock.runFor(18500);
    for (const width of [320, 375, 390, 393, 430, 480]) {
      await page.setViewportSize({ width, height: 844 });
      const result = (await page.locator('.tour-result p').boundingBox())!;
      const tools = (await page.locator('.tools').boundingBox())!;
      expect(result.x + result.width).toBeLessThanOrEqual(tools.x);
      await page.locator('#expand').tap({ trial: true });
    }
  });

  test('手机文档无需展开菜单即可切换语言', async ({ page }) => {
    await page.goto('./guide/proxy/#current-shell');
    const link = page.getByRole('link', { name: '简体中文' });
    await expect(link).toBeInViewport({ ratio: 1 });
    await link.tap();
    await expect(page.locator('#当前终端')).toBeInViewport();
    await expect(page.getByRole('link', { name: 'English' })).toBeInViewport({ ratio: 1 });
  });

  test('七个演示页面、结果和安装区在手机上可操作', async ({ page }) => {
    await page.clock.install();
    await page.goto('./#demo');
    for (const width of [320, 390, 600, 768]) {
      await page.setViewportSize({ width, height: width === 320 ? 568 : 844 });
      await page.locator('#demo').focus();
      for (let i = 1; i <= 7; i++) {
        await page.keyboard.press(String(i));
        await expect(page.locator('.terminal')).toHaveAttribute('data-page', String(i));
        const overflow = await page.locator('html, .terminal, .screen, .window-bar, .hero, .actions').evaluateAll(
          elements => elements.filter(el => el.scrollWidth > el.clientWidth + 1).map(el => el.className));
        expect(overflow).toEqual([]);
        await expect(page.locator('.pane:visible')).not.toContainText(/[\u4e00-\u9fff]/);
      }
      await page.locator('[data-tour=trace]').tap();
      await page.clock.runFor(8000);
      const result = page.locator('.tour-result');
      await expect(result).toBeInViewport({ ratio: .99 });
      const controls = await result.locator('a, button').evaluateAll(els => els.map(el => el.getBoundingClientRect().top));
      expect(Math.max(...controls) - Math.min(...controls), String(width)).toBeLessThan(4);
      await result.locator('[data-dismiss]').tap();
      await page.goto('./#install');
      await expect(page.locator('#install')).toBeInViewport({ ratio: .99 });
    }
  });
});

test.describe('英文无脚本预览', () => {
  test.use({ javaScriptEnabled: false });
  test('语言链接、终端截图和源码说明无需脚本', async ({ page }) => {
    await page.goto('./');
    await expect(page.getByRole('link', { name: '简体中文' })).toHaveAttribute('href', '/lazyclash/zh/');
    await expect(page.locator('.preview')).toHaveAttribute('src', /overview-en\./);
    await expect(page.locator('.preview')).toBeVisible();
    await expect(page.locator('#install code:visible')).not.toContainText('--lang');
    await expect(page.locator('#install code:visible')).toHaveCount(1);
    await page.locator('.guide-link').click();
    await expect(page.locator('h1')).toHaveText('Get started');
    await expect(page.locator('.methods')).toContainText('--lang en');
  });
});

test('切换语言保留手动演示的页面、订阅、节点和模式，重置仍使用初始示例', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('./zh/#demo');
  const demo = page.locator('#demo');
  await demo.press('3');
  await demo.locator('[data-sub="1"]').click();
  await page.keyboard.press('2');
  await page.getByRole('button', { name: 'PROXY 整组延迟测试', exact: true }).click();
  await page.getByRole('button', { name: '首尔 02', exact: true }).click();
  await demo.locator('button[data-mode="global"]:visible').click();
  await page.keyboard.press('4');
  await page.locator('.topbar [data-site-language]').click();
  await expect(page).toHaveURL(/\/lazyclash\/#demo$/);
  await expect(demo.locator('.terminal')).toHaveAttribute('data-page', '4');
  await expect(demo).toHaveAttribute('data-profile', '1');
  await expect(demo).toHaveAttribute('data-mode', 'global');
  await expect(demo).toHaveAttribute('data-node', 'Seoul 02');
  await expect(demo.locator('[data-subtitle]')).toHaveText('Travel.yaml');
  await demo.locator('#reset-demo').click();
  await expect(demo).toHaveAttribute('data-profile', '0');
  await expect(demo).toHaveAttribute('data-mode', 'rule');
  await expect(demo).toHaveAttribute('data-node', 'Hong Kong 01');
});

test('首页和指南切换语言均保留源码安装，只恢复一次', async ({ page }) => {
  for (const path of ['./zh/#install', './zh/guide/start/#安装-lazyclash']) {
    await page.goto(path);
    await page.getByRole('radio', { name: '源码' }).check();
    await page.locator('header [data-site-language]').click();
    await expect(page.getByRole('radio', { name: 'Source' })).toBeChecked();
    await expect(page.locator('.methods .panel:visible')).toContainText('git clone');
    await page.reload();
    await expect(page.getByRole('radio', { name: 'Online install' })).toBeChecked();
  }
});
