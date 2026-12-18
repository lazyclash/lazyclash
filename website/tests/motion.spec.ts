import { expect, test } from '@playwright/test';

// First contact, rebound, second contact and rest for both cats.
const landingPhases = [.36, .58, .79, 1];

test.describe('首页入场', () => {
  test.beforeEach(async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    // Hold the first frame even when loading outlasts the entrance.
    await page.addInitScript(() => {
      const sheet = new CSSStyleSheet();
      sheet.replaceSync('[data-arriving] :is(.hero *, .demo), [data-arriving] .hero *::after { animation-play-state: paused !important; }');
      document.adoptedStyleSheets.push(sheet);
    });
  });

  test('睡猫、字标、小 Z、文字、按钮和终端依次入场，切换语言跳过，每次刷新重播', async ({ page }) => {
    await page.goto('./zh/');
    const root = page.locator('html');
    await expect(root).toHaveAttribute('data-arriving', '');
    const timing = await page.evaluate(() => {
      const mark = document.querySelector('.sleepcat')!;
      // Both small Zs are pseudo-elements, so sample them through the wordmark subtree.
      for (const a of mark.getAnimations({ subtree: true })) a.currentTime = 280;
      const z = [mark, mark.querySelector('.sleep-z')!].map(el => Number(getComputedStyle(el, '::after').opacity));
      const starts = (selector: string) => document.querySelector(selector)!.getAnimations()
        .filter(a => a instanceof CSSAnimation && a.effect!.getTiming().iterations === 1)
        .map(a => a.effect!.getTiming().delay);
      const demo = document.querySelector('.demo')!.getAnimations()[0];
      return {
        z,
        delays: ['.art', '.letters', '.intro h1', '.intro p', '.actions', '.demo'].flatMap(starts),
        end: demo.effect!.getComputedTiming().endTime,
      };
    });
    expect(timing.z[0]).toBeGreaterThan(0);
    expect(timing.z[1]).toBe(0);
    expect(timing.delays).toEqual([0, 120, 330, 380, 450, 530]);
    expect(timing.end).toBeCloseTo(950);
    await page.keyboard.press('Tab');
    await expect(root).not.toHaveAttribute('data-arriving');
    await expect(page.locator('.demo')).toHaveCSS('opacity', '1');
    await page.locator('header [data-site-language]').click();
    await expect(page).toHaveURL('./');
    await expect(root).not.toHaveAttribute('data-arriving');
    for (let i = 0; i < 2; i++) {
      await page.reload();
      await expect(root).toHaveAttribute('data-arriving', '');
    }
    await page.locator('header [data-site-language]').click();
    await expect(page).toHaveURL('./zh/');
    await expect(root).not.toHaveAttribute('data-arriving');
  });

  test('睡猫入场时前爪落地、回弹、再次落地并趴稳', async ({ page }) => {
    await page.goto('./zh/');
    const [landing, rebound, touch, rest] = await page.locator('.mascot .art').evaluate((art, phases) => {
      const arrival = art.getAnimations().find(a => a.effect!.getTiming().iterations === 1)!;
      return phases.map(phase => {
        arrival.currentTime = phase * 680;
        const { height, bottom } = art.getBoundingClientRect();
        return { height, bottom };
      });
    }, landingPhases);
    expect(landing.height).toBeLessThan(rest.height * .92);
    expect(rebound.bottom).toBeLessThan(rest.bottom - 3);
    expect(rebound.height).toBeGreaterThan(rest.height);
    expect(touch.height).toBeGreaterThan(landing.height);
    expect(touch.height).toBeLessThan(rest.height);
  });

  test('从指南返回首页和点击返回顶部不重播，刷新 #top 重播', async ({ page }) => {
    await page.goto('./zh/#top');
    await expect(page.locator('html')).toHaveAttribute('data-arriving', '');
    await page.locator('.guide-link').click();
    await page.getByRole('link', { name: 'lazyclash 首页' }).click();
    const root = page.locator('html');
    await expect(root).not.toHaveAttribute('data-arriving');
    await page.evaluate(() => scrollTo({ top: 360, behavior: 'instant' }));
    await page.locator('.nav-cat').click();
    await expect(page).toHaveURL('./zh/#top');
    await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
    await expect(root).not.toHaveAttribute('data-arriving');
    await page.reload();
    await expect(root).toHaveAttribute('data-arriving', '');
  });

  test('滚动立即接管睡猫，回到顶部不重播', async ({ page }) => {
    await page.goto('./');
    await expect(page.locator('html')).toHaveAttribute('data-arriving', '');
    await page.evaluate(() => scrollTo({ top: 80, behavior: 'instant' }));
    await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
    await expect(page.locator('.flight')).not.toHaveCSS('transform', 'none');
    await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
    await expect(page.locator('.flight')).toHaveCSS('transform', 'none');
    await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
  });

  test('直接访问和刷新安装区都跳过入场', async ({ page }) => {
    await page.goto('./zh/#install');
    await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
    await expect(page.locator('#install')).toBeInViewport();
    await page.reload();
    await expect(page.locator('html')).not.toHaveAttribute('data-arriving');
    await expect(page.locator('#install')).toBeInViewport();
  });
});

test('页脚返回箭头随视口显现，悬停只移动图标，点击后睡猫归位', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const arrow = page.locator('.back-top');
  const fades = await page.evaluate(() => CSS.supports('animation-timeline: view()'));
  await expect(arrow).toHaveCSS('opacity', fades ? '0' : '1');
  await page.evaluate(() => scrollTo({ top: document.body.scrollHeight, behavior: 'instant' }));
  await expect(arrow).toHaveCSS('opacity', '1');
  const box = await arrow.boundingBox();
  await arrow.hover();
  await expect(arrow.locator('svg')).toHaveCSS('translate', '0px -3px');
  expect(await arrow.boundingBox()).toEqual(box);
  await arrow.click();
  await expect(page.locator('#top')).toBeFocused();
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
  await expect(page.locator('.nav-cat')).toBeHidden();
  await expect(page.locator('.sleepcat button')).toBeVisible();
});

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

for (const [width, height] of [[1280, 800], [390, 844], [320, 568]]) {
  test(`睡猫沿弧线缩入导航，反向滚动沿原路返回（${width}px）`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('./zh/');
    const frames = await page.evaluate(async () => {
      await document.fonts.ready;
      const rect = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
      const end = rect('.mascot').bottom - rect('.topbar').height;
      const frames = [];
      for (const p of [0, .25, .5, .75, .99, 1, .75, .5, .25, 0]) {
        scrollTo({ top: Math.ceil(end * p), behavior: 'instant' });
        await new Promise(requestAnimationFrame);
        const cat = rect('.flight');
        const dock = rect('.nav-cat');
        const bar = getComputedStyle(document.querySelector('.topbar')!);
        frames.push({
          x: cat.left + cat.width / 2, y: cat.top + cat.height / 2, width: cat.width,
          dx: cat.left + cat.width / 2 - (dock.left + dock.width / 2),
          dy: cat.top + cat.height / 2 - (dock.top + dock.height / 2),
          clear: cat.bottom < rect('.intro h1').top,
          docs: rect('.guide-link').left, language: rect('.language').left,
          bar: rect('.topbar').top,
          glass: Number(bar.getPropertyValue('--glass')),
          shadow: bar.boxShadow,
          flying: getComputedStyle(document.querySelector('.flight')!).visibility === 'visible',
          home: getComputedStyle(document.querySelector('.nav-cat')!).visibility === 'visible',
        });
      }
      return frames;
    });
    const [start, first, mid, late, near, docked] = frames;
    expect(frames.slice(6)).toEqual(frames.slice(0, 4).reverse());
    for (const [i, frame] of frames.entries()) {
      expect(frame.bar).toBe(0);
      expect(frame.language).toBe(start.language);
      expect(frame.home).toBe(frame === docked);
      expect(frame.flying).toBe(!frame.home);
      if (frame.flying) expect(frame.clear).toBe(true);
      if (i > 0 && i < 5) {
        expect(frame.x).toBeLessThan(frames[i - 1].x);
        expect(frame.y).toBeLessThan(frames[i - 1].y);
        expect(frame.width).toBeLessThan(frames[i - 1].width);
      }
    }
    expect(mid.dx / start.dx).toBeLessThan(mid.dy / start.dy);
    expect(start.glass).toBe(0);
    expect(mid.glass).toBeCloseTo(.5, 1);
    expect(docked.glass).toBe(1);
    expect(new Set([start.shadow, mid.shadow, docked.shadow]).size).toBe(3);
    expect(first.docs).toBe(start.docs);
    expect(late.docs).toBeGreaterThan(mid.docs);
    expect(near.docs).toBe(docked.docs);
    expect(Math.abs(near.dx)).toBeLessThan(1);
    expect(Math.abs(near.dy)).toBeLessThan(5);
  });
}

test('睡猫落地后轻弹一次并飘出小 Z，反向滚动立即停止，落点附近不反复触发', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const landing = await page.evaluate(async phases => {
    await document.fonts.ready;
    const link = document.querySelector('.nav-cat')!;
    const cat = link.querySelector('span')!;
    const end = Math.ceil(document.querySelector('.mascot')!.getBoundingClientRect().bottom -
      document.querySelector('.topbar')!.clientHeight);
    const scroll = async (top: number) => {
      scrollTo({ top, behavior: 'instant' });
      await new Promise(requestAnimationFrame);
    };
    await scroll(end);
    const animations = cat.getAnimations({ subtree: true });
    const at = (time: number) => {
      for (const a of animations) { a.pause(); a.currentTime = time; }
      const rect = cat.getBoundingClientRect();
      return { top: rect.top, height: rect.height, link: link.getBoundingClientRect().top,
        z: Number(getComputedStyle(cat, '::after').opacity) };
    };
    const duration = Number(cat.getAnimations()[0].effect!.getTiming().duration);
    const frames = [.15, ...phases].map(phase => at(phase * duration));
    await scroll(end - 3);
    const cancelled = cat.getAnimations({ subtree: true }).length === 0;
    await scroll(end);
    const repeated = link.hasAttribute('data-land');
    await scroll(0);
    await scroll(end);
    return { frames, cancelled, repeated, rearmed: link.hasAttribute('data-land') };
  }, landingPhases);
  const [peak, paws, bounce, touch, rest] = landing.frames;
  expect(peak.top).toBeLessThan(bounce.top);
  expect(bounce.top).toBeLessThan(rest.top - 3);
  expect(bounce.height).toBeGreaterThan(rest.height);
  expect(paws.height).toBeLessThan(touch.height);
  expect(touch.height).toBeLessThan(rest.height);
  expect(paws.z).toBe(0);
  expect(rest.z).toBeGreaterThan(.9);
  expect(landing.frames.every(frame => frame.link === rest.link)).toBe(true);
  expect(landing).toMatchObject({ cancelled: true, repeated: false, rearmed: true });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(page.locator('.nav-cat')).not.toHaveAttribute('data-land');
});

test('两只睡猫滑得越快压得越低、弹得越高、归位越快，快速滑动时有上限', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const samples = await page.evaluate(async ([contact, rebound]) => {
    await document.fonts.ready;
    const end = Math.ceil(document.querySelector('.mascot')!.getBoundingClientRect().bottom -
      document.querySelector('.topbar')!.clientHeight);
    const scroll = async (top: number) => {
      scrollTo({ top, behavior: 'instant' });
      await new Promise(requestAnimationFrame);
    };
    const land = async (from: number, to: number, selector: string) => {
      await scroll(from);
      // Let momentum from positioning the page expire before the last step.
      await new Promise(resolve => setTimeout(resolve, 150));
      await scroll(to);
      const cat = document.querySelector(selector)!;
      const animation = cat.getAnimations().find(a => a instanceof CSSAnimation && a.effect!.getTiming().iterations === 1)!;
      const duration = Number(animation.effect!.getTiming().duration);
      animation.pause();
      animation.currentTime = contact * duration;
      const height = new DOMMatrix(getComputedStyle(cat).transform).m22;
      animation.currentTime = rebound * duration;
      const lift = -new DOMMatrix(getComputedStyle(cat).transform).m42;
      return { height, lift, duration };
    };
    const nav = [], hero = [];
    for (const step of [1, 40, 90, 120]) {
      nav.push(await land(end - step, end, '.nav-cat span'));
      hero.push(await land(step, 0, '.mascot .art'));
    }
    return [nav, hero];
  }, landingPhases);
  for (const [slow, medium, fast, capped] of samples) {
    expect(slow.duration).toBeCloseTo(780);
    expect(medium.duration).toBeCloseTo(630);
    expect(fast.duration).toBeCloseTo(480);
    expect(slow.lift).toBeGreaterThan(0);
    expect(slow.lift).toBeLessThan(medium.lift);
    expect(medium.lift).toBeLessThan(fast.lift);
    expect(slow.height).toBeGreaterThan(medium.height);
    expect(medium.height).toBeGreaterThan(fast.height);
    expect(capped).toEqual(fast);
  }
});

test('大睡猫归位时保持可见，复用入场回弹，反向滚动立即接管', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const result = await page.locator('.mascot .art').evaluate(async (art, phases) => {
    await document.fonts.ready;
    const scroll = async (top: number) => {
      scrollTo({ top, behavior: 'instant' });
      await new Promise(requestAnimationFrame);
    };
    await scroll(innerHeight);
    await scroll(0);
    const landing = art.getAnimations().find(a => a instanceof CSSAnimation && a.effect!.getTiming().iterations === 1)!;
    const duration = Number(landing.effect!.getTiming().duration);
    landing.pause();
    const frames = [0, ...phases].map(phase => {
      landing.currentTime = phase * duration;
      const style = getComputedStyle(art);
      const pose = new DOMMatrix(style.transform);
      return { opacity: style.opacity, y: pose.m42, height: pose.m22 };
    });
    landing.currentTime = phases[1] * duration;
    await scroll(20);
    const cancelled = !art.getAnimations().includes(landing);
    await scroll(0);
    return { frames, cancelled, repeated: art.closest('.mascot')!.hasAttribute('data-glide') };
  }, landingPhases);
  const [start, paws, bounce, touch, rest] = result.frames;
  expect(result.frames.every(frame => frame.opacity === '1')).toBe(true);
  expect(start).toEqual(rest);
  expect(paws.height).toBeLessThan(.92);
  expect(bounce.y).toBeLessThan(-3);
  expect(bounce.height).toBeGreaterThan(1);
  expect(touch.height).toBeGreaterThan(paws.height);
  expect(touch.height).toBeLessThan(1);
  expect(result).toMatchObject({ cancelled: true, repeated: false });
});

test('大睡猫随滚动方向倾斜，回到顶部后两个 Z 依次浮现，轻拍接管摆尾', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.goto('./zh/');
  const result = await page.locator('.sleepcat').evaluate(async mark => {
    await document.fonts.ready;
    const cat = mark.querySelector<HTMLElement>('.mascot')!;
    const art = cat.querySelector('.art')!;
    const scroll = async (top: number) => {
      scrollTo({ top, behavior: 'instant' });
      await new Promise(requestAnimationFrame);
      for (const a of art.getAnimations()) if (a instanceof CSSTransition) a.finish();
      return parseFloat(getComputedStyle(art).rotate);
    };
    const down = await scroll(100);
    const up = await scroll(30);
    await scroll(0);
    const landing = art.getAnimations().find(a => a instanceof CSSAnimation && a.effect!.getTiming().iterations === 1)!;
    const duration = Number(landing.effect!.getTiming().duration);
    for (const a of mark.getAnimations({ subtree: true })) a.currentTime = duration * .35;
    const z = [mark, mark.querySelector('.sleep-z')!].map(el => Number(getComputedStyle(el, '::after').opacity));
    const curled = getComputedStyle(cat.querySelector('.tip')!).transform !== 'none';
    cat.querySelector('button')!.click();
    return { down, up, z, curled, sway: cat.dataset.sway, gliding: cat.hasAttribute('data-glide') };
  });
  expect(result.down).toBeGreaterThan(0);
  expect(result.up).toBeLessThan(0);
  expect(result.z[0]).toBeGreaterThan(0);
  expect(result.z[1]).toBe(0);
  expect(result).toMatchObject({ curled: true, sway: 'single', gliding: false });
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
  const flight = page.locator('.flight');
  await expect(shortcut).toBeHidden();
  await expect(flight).not.toHaveCSS('transform', 'none');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect(flight).toHaveCSS('transform', 'none');
  await expect(shortcut).toBeHidden();
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await page.evaluate(() => scrollTo({ top: document.body.scrollHeight, behavior: 'instant' }));
  await expect(shortcut).toBeVisible();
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
