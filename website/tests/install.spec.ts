import { expect, test, type Page } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';

const download = 'curl -fsSL https://nelvko.github.io/lazyclash/zh/install.sh | sh';
const downloadEn = 'curl -fsSL https://nelvko.github.io/lazyclash/install.sh | sh';

const launch = 'lazyclash';
const zhFlag = ' --lang zh-Hans';
const clone = 'git clone https://github.com/nelvko/lazyclash.git\ncd lazyclash\n';
const command = clone + 'make build\n./bin/lazyclash';

test.beforeEach(async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('./zh/#install');
});

async function copySource(page: Page) {
  await page.getByRole('radio', { name: '源码' }).check();
  return page.getByRole('button', { name: '复制源码命令' });
}

test('一次复制完整源码命令并保留换行', async ({ page }) => {
  await page.evaluate(() => {
    navigator.clipboard.writeText = async text => { document.body.dataset.copied = text; };
  });
  const button = await copySource(page);
  await button.click();
  await expect(button.getByRole('status')).toHaveText('已复制到剪贴板');
  await expect(page.locator('body')).toHaveAttribute('data-copied', command);
});

test('剪贴板接口不可用或写入被拒绝时，兼容复制保留原始网址和换行', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
    document.execCommand = action => {
      if (action !== 'copy') return false;
      const data = new DataTransfer();
      document.dispatchEvent(new ClipboardEvent('copy', { clipboardData: data, cancelable: true }));
      document.body.dataset.copied = data.getData('text/plain');
      return true;
    };
  });
  await page.getByRole('button', { name: '复制在线安装命令' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-copied', download);
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => { throw new DOMException('Denied'); } } });
  });
  const button = await copySource(page);
  await button.click();
  await expect(page.locator('body')).toHaveAttribute('data-copied', command);
  await expect(button.getByRole('status')).toHaveText('已复制，请在 Linux 终端中运行');
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('');
});

test('两种复制方式均被拒绝时只选中源码命令', async ({ page }) => {
  await page.evaluate(() => {
    navigator.clipboard.writeText = async () => { throw new DOMException('Denied'); };
    document.execCommand = () => false;
  });
  const button = await copySource(page);
  await button.click();
  await expect(button.getByRole('status')).toHaveText('请手动复制');
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe(command);
});

test('稳定版首页默认显示在线安装，支持独立的包管理器入口', async ({ page }) => {
  await page.evaluate(() => {
    navigator.clipboard.writeText = async text => { document.body.dataset.copied = text; };
  });
  const panel = page.getByRole('region', { name: '安装命令' });
  const hero = page.locator('.hero');
  await expect(hero).not.toContainText(/Windows|macOS|即将支持/);
  await expect(page.locator('#install dt')).toHaveText(['Linux', 'Windows', 'macOS']);
  await expect(page.locator('#install dd')).toHaveText(['amd64 / arm64', '即将支持', '即将支持']);
  for (const width of [320, 390, 1440]) {
    await page.setViewportSize({ width, height: 840 });
    await page.locator('#install').evaluate(el => el.scrollIntoView({ block: 'start' }));
    await expect(panel.locator('.methods > label')).toHaveText(['在线安装', 'npm', 'Homebrew', '源码']);
    await expect(panel.locator('code:visible')).toHaveText([download]);
    await expect(panel).not.toContainText(/go install|GOBIN|即将支持|发布后|首个稳定版|验证后开放/);
    await expect(panel).not.toContainText(/在终端中运行|查看安装脚本|安装位置与 PATH|安装后运行/);
    if (width === 390) {
      const lines = await panel.locator('code:visible').first().evaluate(code =>
        Math.round(code.clientHeight / parseFloat(getComputedStyle(code).lineHeight)));
      expect(lines).toBe(2);
      await panel.getByRole('button', { name: '复制在线安装命令' }).click();
      await expect(page.locator('body')).toHaveAttribute('data-copied', download);
    }
    await expect(panel.getByRole('button')).toHaveCount(1);
    await expect(panel.locator('.panel:visible p')).toHaveCount(0);
    await expect(panel.locator('code:visible')).toBeInViewport({ ratio: .99 });
    expect(await page.evaluate(() => [document.documentElement, ...document.querySelectorAll('#install, #install code, .hero, .hero code')]
      .every(item => item.scrollWidth <= item.clientWidth + 1 || getComputedStyle(item).textOverflow === 'ellipsis'))).toBe(true);
  }
  await expect(panel.getByRole('link', { name: '下载发行包' })).toHaveAttribute(
    'href', 'https://github.com/nelvko/lazyclash/releases',
  );
  await expect(hero.locator('code')).toHaveCount(0);
  await expect(hero.getByRole('link', { name: '立即安装' })).toHaveAttribute('href', '#install');
});

test('构建生成两个安装入口，默认提示语言独立于系统语言', async ({ request }) => {
  for (const [path, locale, message] of [
    ['./install.sh', 'zh_CN.UTF-8', 'Expected --lang'],
    ['./zh/install.sh', 'C', '请为 --lang'],
  ]) {
    const script = await request.get(path);
    expect(script.ok()).toBe(true);
    // An invalid option stops at argument parsing, before any network or installation.
    const result = spawnSync('sh', ['-s', '--', '--lang', 'invalid'], {
      input: await script.body(), encoding: 'utf8', env: { LC_ALL: locale, PATH: '/usr/bin:/bin' },
    });
    expect(result.status).toBe(1);
    expect(result.stderr).toContain(message);
  }
});

test('指南支持用键盘切换并单独复制各渠道的安装命令', async ({ page }) => {
  await page.goto('./zh/guide/start/');
  await page.evaluate(() => {
    navigator.clipboard.writeText = async text => { document.body.dataset.copied = text; };
  });
  const panel = page.getByRole('region', { name: '安装命令' });
  const tab = panel.getByRole('radio', { name: '在线安装' });
  await expect(tab).toBeChecked();
  await expect(panel.locator('.after-install code:visible')).toHaveText('lazyclash --lang zh-Hans');
  await expect(panel.getByRole('link', { name: '查看安装脚本' })).toHaveAttribute('href', '/lazyclash/zh/install.sh');
  await panel.getByRole('button', { name: '复制在线安装命令' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-copied', download);
  for (const [name, value] of [['npm', 'npm install -g lazyclash'], ['Homebrew', 'brew install --cask nelvko/tap/lazyclash']]) {
    await panel.locator('input[name=install-method]:checked').press('ArrowRight');
    await expect(panel.getByRole('radio', { name })).toBeChecked();
    await panel.getByRole('button', { name: '复制' + name + '命令' }).click();
    await expect(page.locator('body')).toHaveAttribute('data-copied', value);
    await expect(panel.locator('.after-install code:visible')).toHaveText('lazyclash --lang zh-Hans');
  }
  await panel.locator('input[name=install-method]:checked').press('ArrowRight');
  await expect(panel.getByRole('radio', { name: '源码' })).toBeChecked();
  await expect(panel.locator('.after-install:visible')).toHaveCount(0);
  await panel.getByRole('button', { name: '复制源码命令' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-copied', command + zhFlag);
});

test('窄屏指南只列出可用方式，标签不会折行', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 780 });
  await page.getByRole('link', { name: '安装内核' }).click();
  await expect(page.getByRole('heading', { name: '安装内核' })).toBeInViewport();
  const panel = page.getByRole('region', { name: '安装命令' });
  await expect(panel).toBeVisible();
  await expect(panel.getByRole('radio', { name: '在线安装' })).toBeChecked();
  expect(await panel.locator('code:visible').allTextContents()).toEqual([download, launch + zhFlag]);
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 840 });
    const methods = ['在线安装', 'npm', 'Homebrew', '源码'];
    await expect(panel.locator('.methods > label')).toHaveText(methods);
    for (const name of methods) {
      await panel.getByRole('radio', { name }).check();
      await expect(panel.getByRole('button', { name: '复制' + name + '命令' })).toBeVisible();
    }
    expect(await panel.locator('.methods > label').evaluateAll(items => items.every(el => {
      const range = document.createRange();
      range.selectNodeContents(el.lastChild!);
      return range.getClientRects().length === 1;
    }))).toBe(true);
    await expect(panel.getByRole('link', { name: '下载发行包' })).toHaveAttribute(
      'href', 'https://github.com/nelvko/lazyclash/releases',
    );
    expect(await panel.evaluate(el => [el, ...el.querySelectorAll('code')].every(
      item => item.scrollWidth <= item.clientWidth + 1,
    ))).toBe(true);
  }
  await expect(page.getByRole('heading', { name: '离线安装' })).toBeVisible();
  await expect(page.getByText('./install.sh', { exact: true })).toBeVisible();
});

test('安装区独立于湖景，切换安装方式后所有步骤仍在湖景之前', async ({ page }) => {
  for (const width of [320, 390, 768, 1024, 1440]) {
    await page.setViewportSize({ width, height: 844 });
    for (const name of ['在线安装', 'npm', 'Homebrew', '源码']) {
      await page.getByRole('radio', { name }).check();
      const layout = await page.evaluate(() => {
        const rect = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
        const title = rect('#setup-title');
        const commands = rect('#install .installer');
        const steps = rect('#install .steps');
        const lake = rect('footer .shore');
        return {
          columns: title.right <= commands.left,
          aligned: Math.abs(commands.left - rect('.facts article:nth-child(2)').left) < 1,
          gap: lake.top - steps.bottom,
          height: lake.height,
          overflow: document.documentElement.scrollWidth - innerWidth,
        };
      });
      expect(layout.columns).toBe(width >= 1024);
      if (width >= 1024) expect(layout.aligned).toBe(true);
      expect(layout.gap).toBeGreaterThan(0);
      expect(layout.height).toBeLessThanOrEqual(width <= 640 ? 260 : 352);
      expect(layout.overflow).toBeLessThanOrEqual(0);
    }
  }
});

test('双语首页和指南的发行包链接始终在安装方式右侧，窄屏保留可访问名称', async ({ page }) => {
  for (const path of ['./zh/#install', './#install', './zh/guide/start/', './guide/start/']) {
    await page.goto(path);
    await page.evaluate(() => document.fonts.ready);
    const name = path.startsWith('./zh/') ? '下载发行包' : 'Download a release';
    const link = page.locator('.methods').getByRole('link', { name });
    await expect(link).toHaveAttribute('href', 'https://github.com/nelvko/lazyclash/releases');
    await expect(link).toHaveAttribute('title', name);
    for (const width of [320, 355, 390, 420, 490, 520, 620, 1440]) {
      await page.setViewportSize({ width, height: 844 });
      const aligned = await link.evaluate(el => {
        const methods = el.closest('.methods')!;
        const source = methods.querySelector('label:last-of-type')!.getBoundingClientRect();
        const box = el.getBoundingClientRect();
        return box.left > source.right && box.top < source.bottom && box.bottom > source.top &&
          box.width >= 40 && box.height >= 40 && methods.scrollWidth <= methods.clientWidth + 1;
      });
      expect(aligned, path + ' ' + width).toBe(true);
      if (width === 320) await expect(link.locator('> svg')).toBeVisible();
      if (width === 1440) await expect(link.locator('span')).toBeVisible();
    }
  }
});

test('双语首页和指南共用安装命令，只有指南显示脚本链接、启动命令和 PATH 入口', async ({ page }) => {
  for (const path of ['./zh/#install', './#install', './zh/guide/start/', './guide/start/']) {
    await page.goto(path);
    await page.evaluate(() => {
      navigator.clipboard.writeText = async text => { document.body.dataset.copied = text; };
    });
    const panel = page.locator('.methods .panel:visible');
    const lang = path.startsWith('./zh/') ? 'zh-Hans' : 'en';
    const install = lang === 'en' ? downloadEn : download;
    await expect(panel.getByRole('radio')).toHaveCount(0);
    const guide = path.includes('/guide/');
    const commands = guide ? [install, 'lazyclash --lang ' + lang] : [install];
    await expect(panel.getByRole('button')).toHaveCount(commands.length);
    expect(await panel.locator('code:visible').allTextContents()).toEqual(commands);
    for (const [i, value] of commands.entries()) {
      await panel.getByRole('button').nth(i).click();
      await expect(page.locator('body')).toHaveAttribute('data-copied', value);
    }
    if (!guide) {
      await expect(panel.locator('a, .online-heading, .after-install')).toHaveCount(0);
      continue;
    }
    await expect(panel.locator('.script')).toHaveAttribute('href', lang === 'en' ? '/lazyclash/install.sh' : '/lazyclash/zh/install.sh');
    expect(await panel.locator('.script').evaluate(el => el.getBoundingClientRect().bottom <
      el.closest('.online')!.querySelector('.command')!.getBoundingClientRect().top)).toBe(true);
    await panel.locator('.after-install a').click();
    await expect(page.locator('h3:target')).toContainText('PATH');
  }
});

test('中英文首页和快速开始页可复制与 README 一致的单行全程加速命令', async ({ page }) => {
  for (const path of ['./zh/#install', './#install', './zh/guide/start/', './guide/start/']) {
    const zh = path.startsWith('./zh/');
    const lang = zh ? 'zh-Hans' : 'en';
    const mirrorCommand = 'curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/nelvko/lazyclash/HEAD/website/scripts/install.sh | sh -s -- --lang ' + lang + ' --mirror https://gh-proxy.org/';
    const file = zh ? '../README.zh-CN.md' : '../README.md';
    const lines = readFileSync(file, 'utf8').split(/\r?\n/);
    expect(lines, file).toContain(zh ? download : downloadEn);
    expect(lines, file).toContain(mirrorCommand);
    await page.goto(path);
    await page.setViewportSize({ width: 320, height: 850 });
    await page.evaluate(() => {
      navigator.clipboard.writeText = async text => { document.body.dataset.copied = text; };
    });
    const panel = page.locator('.installer');
    const mirror = panel.locator('.mirror');
    await expect(page.locator('code').filter({ hasText: mirrorCommand })).toHaveCount(1);
    await expect(mirror.locator('code')).toBeHidden();
    await mirror.locator('summary').press('Enter');
    await expect(mirror.locator('.warning')).toHaveCount(0);
    expect(await mirror.locator('code').textContent()).toBe(mirrorCommand);
    await mirror.getByRole('button').click();
    await expect(page.locator('body')).toHaveAttribute('data-copied', mirrorCommand);
    expect(await mirror.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true);
    await panel.getByRole('radio').last().check();
    await expect(mirror).toBeHidden();
  }
});
