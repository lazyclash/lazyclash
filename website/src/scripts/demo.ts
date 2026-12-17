import { t } from '../i18n/client';
import { demo, terminal, showSheet, dismissSheet, notify } from './demo-ui';
import { initOverview } from './demo-overview';
import { initProxies } from './demo-proxies';
import { initSubscriptions, initConnections } from './demo-records';
import { initTools } from './demo-tools';
import { restoreDemo } from './language-state';
import { initTours } from './tours';

const dialog = demo.querySelector('dialog')!;
const quiet = matchMedia('(prefers-reduced-motion: reduce)');
const settle = 'cubic-bezier(.2, .7, .25, 1)';
const expand = demo.querySelector<HTMLButtonElement>('#expand')!;
const pages = [...demo.querySelectorAll<HTMLButtonElement>('.sections [data-page]')];
const jumps = [...demo.querySelectorAll<HTMLButtonElement>('[data-jump]')];
const panes = [...demo.querySelectorAll<HTMLElement>('[data-pane]')];
const menu = demo.querySelector<HTMLButtonElement>('.menu-toggle')!;
const screen = demo.querySelector<HTMLElement>('.screen')!;
const hints = demo.querySelector<HTMLElement>('.hint')!;
// Let a swipe pass through the preview until the visitor opts into the demo.
// A tap produces a click, a swipe doesn't. Never intercept touchmove.
const activate = () => demo.classList.add('interactive');
demo.addEventListener('click', activate);
demo.addEventListener('keydown', activate);
document.querySelector('.hero [href="#demo"]')!.addEventListener('click', activate);
let inView = false;
new IntersectionObserver(([entry]) => {
  if (inView && !entry.isIntersecting && !dialog.open) demo.classList.remove('interactive');
  inView = entry.isIntersecting;
  demo.toggleAttribute('data-offscreen', !inView);
}).observe(demo);

const returnRule = document.createElement('button');
returnRule.type = 'button';
returnRule.hidden = true;
returnRule.textContent = t('‹ 返回规则');
demo.querySelector('.px-pane .page-actions')!.prepend(returnRule);
let rule: HTMLElement | null = null;
const initialPage = Number(terminal.dataset.page);
let page = initialPage;

const proxies = initProxies(demo, updateHints);
const toolsKey = initTools(demo, showSheet);
const connections = initConnections();
const subscriptions = initSubscriptions(sync, updateHints);
const overview = initOverview(sync, proxies);
overview.update();

function sync() {
  proxies.sync();
  overview.update();
  connections.sync();
}
demo.addEventListener('proxy-change', connections.sync);

function resetDemo() {
  dismissSheet();
  terminal.classList.remove('hints-hidden');
  Object.assign(demo.dataset, { running: 'true', mode: 'rule', profile: '0', proxy: 'false', tun: 'false' });
  rule = null;
  // Each pane owns its sample data, pending measurements and filters.
  demo.dispatchEvent(new Event('demo-reset'));
  connections.reset();
  showPage(initialPage);
  notify(t('演示已重置'));
}

function setMenu(open: boolean) {
  terminal.classList.toggle('menu-open', open);
  menu.setAttribute('aria-expanded', String(open));
  jumps.at(-1)!.setAttribute('aria-expanded', String(open));
  screen.inert = open;
}

function navigate() {
  if (menu.offsetWidth) menu.focus({ preventScroll: true });
  else pages[page - 1].focus({ preventScroll: true });
}

function showPage(number: number, content = true, focus = true) {
  page = number;
  setMenu(!content && !!menu.offsetWidth);
  terminal.dataset.page = String(number);
  jumps.forEach(button => button.setAttribute('aria-pressed',
    String(button.dataset.jump === 'more' ? number > 4 : button.dataset.jump === String(number))));
  returnRule.hidden = true;
  panes.forEach((pane, i) => { pane.hidden = i !== page - 1; });
  pages.forEach((button, i) => {
    button.setAttribute('aria-pressed', String(i === page - 1));
    button.tabIndex = i === page - 1 ? 0 : -1;
  });
  screen.scrollTop = 0;
  if (!focus) return updateHints();
  if (!content) return pages[page - 1].focus({ preventScroll: true });
  if (page === 1) overview.focus();
  if (page === 2) proxies.focus();
  if (page === 3) subscriptions.focus();
  if (page === 4) { connections.sync(); connections.focus(); }
  if (page >= 5) {
    const target = panes[page - 1].querySelector<HTMLElement>(
      '.tool-row:not([hidden]) .demo-rule, .demo-log-list, [data-setting="language"]');
    if (target?.offsetWidth) target.focus();
    else if (panes[page - 1].querySelector('input')?.offsetWidth) panes[page - 1].querySelector('input')!.focus();
    else navigate();
  }
  updateHints();
}

function toggleMenu() {
  const open = !terminal.classList.contains('menu-open');
  setMenu(open);
  if (open) pages[page - 1].focus({ preventScroll: true });
  else navigate();
}
pages.forEach((button, i) => {
  button.tabIndex = i === page - 1 ? 0 : -1;
  button.addEventListener('click', () => showPage(i + 1));
});
menu.addEventListener('click', toggleMenu);
jumps.forEach(button => button.addEventListener('click', () => {
  if (button.dataset.jump === 'more') toggleMenu();
  else showPage(Number(button.dataset.jump));
}));
demo.querySelector('.menu-shade')!.addEventListener('click', toggleMenu);
new ResizeObserver(() => {
  if (!menu.offsetWidth) setMenu(false);
  updateHints();
}).observe(terminal);

demo.addEventListener('show-proxy', event => {
  rule = document.activeElement as HTMLElement;
  showPage(2);
  returnRule.hidden = false;
  proxies.open((event as CustomEvent<string>).detail);
});
returnRule.addEventListener('click', () => {
  showPage(5);
  rule?.focus();
});

function toggleHints() { terminal.classList.toggle('hints-hidden'); }
demo.addEventListener('toggle-hints', toggleHints);
function about(checked = false) {
  const body = ['lazyClash dev', t('在终端里轻松管理 Mihomo'), 'https://github.com/nelvko/lazyclash'];
  if (checked) body.push(t('演示使用开发版，无法与正式版本比较。'));
  showSheet(t('关于 lazyClash'), body.join('\n'), [
    { label: t('返回'), key: 'q' },
    { label: t('检查更新'), key: 'u', run: () => about(true) },
  ]);
}

function help() {
  showSheet(t('演示快捷键'), [
    ['1–7', t('概览、代理、订阅、连接、规则、日志、设置')],
    ['↑ ↓ ← →', t('移动焦点，或进入规则对应的代理组')],
    ['Tab / Shift+Tab', t('下一个或上一个控件')],
    ['Enter / Esc', t('确认或返回')],
    ['/', t('搜索，或在设置中选择分区')],
    ['t / Shift+T', t('测试当前节点或整组的延迟')],
    ['f / s', t('定位当前成员或切换排序')],
    [t('订阅卡片'), t('单击选用，Enter 打开设置，m 打开菜单')],
    ['p / v', t('暂停连接列表或切换已关闭的连接')],
    ['Ctrl+T', t('切换快捷键提示')],
    ['q', t('退出演示，回到首页')],
  ], [{ label: t('返回') }, {
    label: terminal.classList.contains('hints-hidden') ? t('显示底栏') : t('隐藏底栏'), run: toggleHints,
  }]);
}

function quit() {
  if (dialog.open) restore();
  else document.querySelector<HTMLHeadingElement>('.hero h1')!.focus();
}
const actions: Record<string, () => void> = {
  manage: () => { showPage(7); demo.querySelector<HTMLElement>('[data-setting="version"]')!.focus(); },
  network: () => { showPage(7); demo.querySelector<HTMLElement>('[data-setting="proxy"]')!.focus(); },
  profiles: () => showPage(3),
  proxies: () => {
    const group = overview.group();
    showPage(2);
    if (group) proxies.open(group);
  },
  about, help, hints: toggleHints, quit,
};
demo.addEventListener('click', event => {
  const button = (event.target as HTMLElement).closest<HTMLButtonElement>('button[data-action]');
  if (!button) return;
  actions[button.dataset.action!]?.();
});

// Keep the browser window controls outside the simulated terminal's key map.
// Animate the actual dialog so focus, scroll and the active tour stay intact.
let zoom: Animation | undefined;
function windowTransform(from: DOMRect, to: DOMRect) {
  return `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width}, ${from.height / to.height})`;
}

function restore() {
  if (quiet.matches) return dialog.close();
  if (dialog.hasAttribute('data-closing')) return;
  const current = dialog.getBoundingClientRect();
  zoom?.cancel();
  dialog.dataset.closing = '';
  const bounds = dialog.getBoundingClientRect();
  zoom = dialog.animate([current, demo.getBoundingClientRect()].map(rect => ({
    transform: windowTransform(rect, bounds),
  })), { duration: 240, easing: settle });
  zoom.onfinish = () => dialog.close();
}

function setExpanded(value: boolean) {
  const before = terminal.getBoundingClientRect();
  const scrollTop = screen.scrollTop;
  const activeControl = tourFocus();
  const label = value ? t('还原演示') : t('放大演示');
  expand.setAttribute('aria-label', label);
  expand.querySelector('span')!.textContent = value ? t('还原') : t('放大');
  if (value) {
    demo.style.minHeight = demo.offsetHeight + 'px';
    dialog.append(terminal);
    dialog.showModal();
    if (!quiet.matches) {
      const transform = windowTransform(before, dialog.getBoundingClientRect());
      zoom = dialog.animate([{ transform }, { transform: 'none' }], { duration: 360, easing: settle });
    }
  } else {
    zoom?.cancel();
    delete dialog.dataset.closing;
    dialog.before(terminal);
    demo.style.removeProperty('min-height');
  }
  screen.scrollTop = scrollTop;
  if (value || document.activeElement !== document.getElementById('install')) {
    (activeControl ?? expand).focus({ preventScroll: true });
    if (!value) demo.classList.add('engaged');
  }
}
demo.querySelector('[data-tour-install]')!.addEventListener('click', () => {
  if (dialog.open) dialog.close();
});
expand.addEventListener('click', () => dialog.open ? restore() : setExpanded(true));
dialog.addEventListener('cancel', event => {
  event.preventDefault();
  restore();
});
dialog.addEventListener('close', () => setExpanded(false));

const shortcuts = [
  [t('Enter 控件'), t('↑↓ 卡片'), t('←/Esc 返回'), t('Tab 下一项')],
  proxies.hints,
  subscriptions.hints,
  [t('Enter 详情'), t('/ 搜索'), t('↑↓ 选择'), t('Esc 导航'), t('Tab 控件'), t('v 已关闭'), t('s 排序'), t('p 暂停'), t('x 核对目标')],
  [t('/ 搜索'), t('↑↓ 浏览'), t('←/Esc 返回')],
  (current: HTMLElement) => {
    const items = [t('/ 搜索'), t('↑↓ 浏览'), t('Esc 导航'), t('Tab 控件'), t('v 换行')];
    const pause = demo.querySelector<HTMLButtonElement>('[data-pause-logs]')!;
    const key = current === pause ? 'Enter/f' : current.matches('.demo-log-list') ? t('f/空格') : 'f';
    if (!pause.disabled) items.push(key + ' ' + pause.textContent);
    return [...items, t('l 级别')];
  },
  [t('Enter 选择'), t('/ 分区'), t('↑↓ 移动'), t('←→ 换栏'), t('Esc 返回'), t('Tab 下一项')],
];
let previousHints = '';
function updateHints() {
  const current = document.activeElement as HTMLElement;
  const navigation = current === demo || current.closest('.sections, .menu-toggle') ||
    (!terminal.contains(current) && page === 1);
  terminal.classList.toggle('navigating', !!navigation);
  const editing = current instanceof HTMLInputElement;
  terminal.classList.toggle('editing', editing);
  const pageHints = shortcuts[page - 1];
  let items: string[];
  const hovered = page === 1 && demo.querySelector('button.ov-heading:hover');
  const heading = hovered || (page === 1 && current.matches('button.ov-heading') && current);
  if (heading) items = [(hovered ? t('单击') : 'Enter') + ' ' + (heading.getAttribute('data-hint') ?? heading.getAttribute('aria-label')), t('Tab 下一项'), t('Esc 返回')];
  else if (navigation) items = menu.offsetWidth && !terminal.classList.contains('menu-open')
    ? [t('Enter 菜单'), t('Tab 控件'), t('1–7 内容'), t('A 关于')] : [t('↑↓ 切页'), t('→/Enter 内容'), t('A 关于')];
  else if (typeof pageHints === 'function') items = pageHints(current);
  else items = editing ? [t('Enter 结果'), t('Esc 退出搜索')] : pageHints;
  const identity = page + items.join();
  if (identity === previousHints) return;
  previousHints = identity;
  hints.replaceChildren(...items.map(item => {
    const split = item.indexOf(' ');
    const keys = item.slice(0, split);
    const key = keys === '/' ? keys : keys.split('/')[0];
    const label = item.slice(split + 1);
    const clickable = ['/', '?', 'o', 't', 'T', 's', 'f', 'v', 'p', 'm', 'x', 'l', 'Esc', 'Enter'].includes(key);
    const el = document.createElement(clickable ? 'button' : 'span');
    const badge = document.createElement('kbd');
    badge.textContent = keys;
    el.append(badge, ' ' + label);
    if (el instanceof HTMLButtonElement) {
      el.type = 'button';
      el.tabIndex = -1;
      el.dataset.key = key;
      if (label === t('搜索').trim()) el.setAttribute('aria-label', t('搜索') + pages[page - 1].textContent);
      el.addEventListener('mousedown', event => event.preventDefault());
      el.addEventListener('click', () => {
        const target = document.activeElement as HTMLElement;
        if (key === 'Enter' && target instanceof HTMLButtonElement && !hints.contains(target)) target.click();
        else target.dispatchEvent(new KeyboardEvent('keydown', {
          key: key === 'Esc' ? 'Escape' : key, bubbles: true, cancelable: true,
        }));
      });
    }
    return el;
  }));
  hints.scrollLeft = 0;
}
// A pointer focuses on press. Resizing then can move the button before release.
let resizePreview: Animation | undefined;
quiet.addEventListener('change', () => {
  if (!quiet.matches) return;
  resizePreview?.cancel();
  zoom?.cancel();
  if (dialog.hasAttribute('data-closing')) dialog.close();
});
function setEngaged(active: boolean) {
  if (demo.classList.contains('engaged') === active) return;
  const width = terminal.getBoundingClientRect().width;
  resizePreview?.cancel();
  demo.classList.toggle('engaged', active);
  if (quiet.matches || dialog.open || !terminal.clientWidth) return;
  // Only interpolate the difference. Scroll-driven scale stays independent.
  const ratio = width / terminal.getBoundingClientRect().width;
  if (Math.abs(1 - ratio) > .001) {
    resizePreview = terminal.animate([{ transform: `scale(${ratio})` }, { transform: 'none' }],
      { duration: 240, easing: settle });
  }
}
function engage() {
  setEngaged(demo.contains(document.activeElement));
  updateHints();
}
for (const heading of demo.querySelectorAll('button.ov-heading')) {
  heading.addEventListener('pointerenter', updateHints);
  heading.addEventListener('pointerleave', updateHints);
}
demo.addEventListener('focusin', updateHints);
demo.addEventListener('click', engage);
demo.addEventListener('focusout', event => {
  if (!demo.contains(event.relatedTarget as Node | null)) setEngaged(false);
});
updateHints();

function handleKey(event: KeyboardEvent): boolean {
  const key = event.key;
  const target = event.target as HTMLElement;
  if (event.defaultPrevented || event.isComposing || event.metaKey || event.altKey) return false;
  if (event.ctrlKey) {
    if (key !== 't') return false;
    toggleHints();
    return true;
  }
  if (['Tab', ' ', 'Enter'].includes(key) && target.closest('.window-bar, .skip-demo')) return false;
  if (key === 'Tab' && target === demo) return false;
  const editing = target instanceof HTMLInputElement || target instanceof HTMLSelectElement;
  const inMenu = terminal.classList.contains('menu-open');
  // Escape on the restore button should leave the enlarged window without
  // collapsing the selected proxy group underneath it.
  if (key === 'Escape' && dialog.open && target === expand) { restore(); return true; }
  if (!editing) {
    if (/^[1-7]$/.test(key)) { showPage(Number(key)); return true; }
    if (key === '?') { help(); return true; }
    if (key === 'q') { quit(); return true; }
    if (key === 'Backspace' && !returnRule.hidden) { returnRule.click(); return true; }
    if (inMenu && key === 'Escape') { toggleMenu(); return true; }
    if (target === demo || target.closest('.sections, .menu-toggle')) {
      if (key.toLowerCase() === 'a' || (key === 'Enter' && target.matches('.app-name'))) { about(); return true; }
      if (key === 'Tab' && !event.shiftKey && target !== demo) { showPage(page); return true; }
      const step = key === 'ArrowDown' || key === 'j' ? 1 : key === 'ArrowUp' || key === 'k' ? -1 : 0;
      if (step) {
        showPage((page - 1 + step + pages.length) % pages.length + 1, false);
        return true;
      }
      if (key === 'Enter' || key === 'ArrowRight' || key === 'l') {
        if (menu.offsetWidth && !inMenu) toggleMenu();
        else showPage(page);
        return true;
      }
    }
  }
  if (page === 1 && overview.key(event)) return true;
  if (page === 2 && proxies.key(event)) return true;
  if (page === 3 && subscriptions.key(event)) return true;
  if (page === 4 && connections.key(event)) return true;
  if (page >= 5 && toolsKey(page, event)) return true;
  if (editing) return false;
  if (key === 'Escape' && dialog.open) { restore(); return true; }
  if (key === 'Escape' || key === 'ArrowLeft') { navigate(); return true; }
  return false;
}
demo.addEventListener('keydown', event => {
  if (handleKey(event)) {
    event.preventDefault();
    engage();
  }
});

const restored = restoreDemo(demo);
if (restored) {
  subscriptions.sync();
  sync();
  if (restored.group && restored.group !== 'GLOBAL') overview.showSelection(restored.group);
  showPage(restored.page, true, false);
}

const tourFocus = initTours({
  refresh: sync, resetProxies: proxies.reset, resetConnections: connections.reset,
  chooseProfile: subscriptions.choose,
  chooseProxy: name => proxies.choose('PROXY', name), controlMeasurement: proxies.controlMeasurement,
  showSelection: overview.showSelection, resetDemo,
});
