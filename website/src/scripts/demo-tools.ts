import { lang, t } from '../i18n/client';
import { saveLanguageState } from './language-state';
import { baseFor } from '../i18n/locale';
import type { showSheet } from './demo-ui';

export function searchPattern(query: string, sensitive: boolean, word: boolean, regex: boolean): RegExp | undefined {
  const pattern = regex ? query : query.replace(/[.*+?^$()|[\]{}\\]/g, '\\$&');
  try {
    const match = new RegExp(pattern, sensitive ? 'u' : 'iu');
    if (!word || !pattern) return match;
    return new RegExp('(?<![\\p{L}\\p{N}_])(?:' + match.source + ')(?![\\p{L}\\p{N}_])', match.flags);
  } catch { return undefined; }
}

function bindSearch(demo: HTMLElement, pane: HTMLElement, list: HTMLElement, level?: HTMLSelectElement) {
  const input = pane.querySelector('input')!;
  const toggles = [...pane.querySelectorAll<HTMLButtonElement>('.tool-search button')];
  const empty = pane.querySelector<HTMLElement>('.tool-empty')!;
  const count = pane.querySelector<HTMLElement>('[data-total]')!;

  function refresh() {
    const [sensitive, word, regex] = toggles.map(button => button.getAttribute('aria-pressed') === 'true');
    const query = input.value.trim();
    const match = searchPattern(query, sensitive, word, regex);
    input.setAttribute('aria-invalid', String(!match));
    const rows = [...list.children] as HTMLElement[];
    let shown = 0;
    rows.forEach((row, i) => {
      if (level) {
        const severity = row.dataset.level!;
        const raw = severity === 'WARN' ? 'warning' : severity.toLowerCase();
        const message = ' ' + row.lastElementChild!.textContent;
        row.hidden = !!(level.value && level.value !== severity) ||
          !(match?.test(raw + message) || (!regex && match?.test(severity + message)));
      } else {
        const rule = row.querySelector<HTMLButtonElement>('.demo-rule')!;
        const fields = ['#' + (i + 1), 'index:' + i, rule.children[1].textContent!, row.dataset.type!, rule.dataset.group!];
        row.hidden = !fields.some(field => match?.test(field));
      }
      if (!row.hidden) shown++;
    });
    count.textContent = query || level?.value ? shown + ' / ' + rows.length : level ? t('最近 ') + rows.length + t(' 条') : String(rows.length);
    empty.hidden = shown > 0;
    empty.textContent = !match ? t('正则表达式无效') : !rows.length ? t('等待新日志') : level ? t('未找到匹配的日志') : t('未找到匹配的规则');
  }
  const filter = () => {
    refresh();
    list.scrollTop = level ? list.scrollHeight : 0;
    if (!level) selectRule(list, list.querySelector('.tool-row:not([hidden])'));
  };
  input.addEventListener('input', filter);
  demo.addEventListener('demo-reset', () => {
    input.value = '';
    if (level) level.selectedIndex = 0;
    toggles.forEach(button => button.setAttribute('aria-pressed', 'false'));
    list.querySelector('[aria-expanded=true]')?.setAttribute('aria-expanded', 'false');
    filter();
  });
  level?.addEventListener('change', filter);
  for (const button of toggles) button.addEventListener('click', () => {
    button.setAttribute('aria-pressed', String(button.getAttribute('aria-pressed') !== 'true'));
    filter();
  });
  refresh();
  return refresh;
}

// Keep one rule and its target in the tab order. Arrow keys move through the list.
function selectRule(list: HTMLElement, row: Element | null) {
  for (const button of list.querySelectorAll('button')) {
    button.tabIndex = button.parentElement === row ? 0 : -1;
  }
}

function initRules(demo: HTMLElement, pane: HTMLElement) {
  const list = pane.querySelector<HTMLElement>('.demo-rules')!;
  const rules = [...list.querySelectorAll<HTMLButtonElement>('.demo-rule')];
  const targets = [...list.querySelectorAll<HTMLButtonElement>('.tool-target')];
  const collections = pane.querySelector<HTMLButtonElement>('[data-collections]')!;
  bindSearch(demo, pane, list);
  selectRule(list, list.firstElementChild);
  list.addEventListener('focusin', event => selectRule(list, (event.target as HTMLElement).closest('.tool-row')));
  collections.addEventListener('click', () => {
    const body = rules.filter(rule => rule.parentElement!.dataset.type === 'RuleSet')
      .map(rule => [rule.children[1].textContent, '→ ' + rule.dataset.group]);
    demo.dispatchEvent(new CustomEvent('demo-sheet', { detail: { title: t('规则集合'), body } }));
  });
  const sync = () => {
    const running = demo.dataset.running !== 'false';
    list.hidden = !running;
    collections.disabled = !running;
    targets.forEach((target, i) => {
      target.disabled = !running || demo.dataset.mode === 'direct' || rules[i].dataset.group === 'DIRECT';
    });
  };
  new MutationObserver(sync).observe(demo, { attributeFilter: ['data-mode', 'data-running'] });
  sync();
  rules.forEach((rule, index) => {
    rule.addEventListener('click', () => {
      const value = rule.children[1];
      const expand = rule.getAttribute('aria-expanded') !== 'true' && value.scrollWidth > value.clientWidth;
      list.querySelector('[aria-expanded=true]')?.setAttribute('aria-expanded', 'false');
      rule.setAttribute('aria-expanded', String(expand));
    });
    targets[index].addEventListener('click', () => {
      rule.focus({ preventScroll: true });
      demo.dispatchEvent(new CustomEvent('show-proxy', { detail: rule.dataset.group }));
    });
  });

  return (key: string, current: HTMLElement) => {
    const visible = rules.filter(rule => !rule.parentElement!.hidden);
    const rule = current.closest('.tool-row')?.querySelector('button') ?? visible[0];
    if (!rule || list.hidden) return false;
    const index = visible.indexOf(rule);
    if (key === 'ArrowRight') targets[rules.indexOf(rule)].click();
    else if (key === 'ArrowDown' || key === 'j') visible[Math.min(index + 1, visible.length - 1)].focus();
    else if (key === 'ArrowUp' || key === 'k') visible[Math.max(index - 1, 0)].focus();
    else if (key === 'Home') visible[0].focus();
    else if (key === 'End') visible[visible.length - 1].focus();
    else if (key === 'Escape' && list.querySelector('[aria-expanded=true]')) {
      list.querySelector('[aria-expanded=true]')!.setAttribute('aria-expanded', 'false');
    } else return false;
    return true;
  };
}

function initLogs(demo: HTMLElement, pane: HTMLElement) {
  const list = pane.querySelector<HTMLElement>('.demo-log-list')!;
  const pause = pane.querySelector<HTMLButtonElement>('[data-pause-logs]')!;
  const clear = pane.querySelector<HTMLButtonElement>('[data-clear-logs]')!;
  const latest = pane.querySelector<HTMLButtonElement>('.tool-status button')!;
  const status = pane.querySelector<HTMLElement>('.tool-status span')!;
  const level = pane.querySelector('select')!;
  const refresh = bindSearch(demo, pane, list, level);
  const pending: HTMLElement[] = [];
  let paused = false;
  let browsing = false;
  let sequence = 0;

  function append(date: Date) {
    const target = ['api.github.com', 'example.com', 'www.google.com', 'github.com'][sequence % 4];
    const severity = sequence % 11 === 3 ? 'ERROR' : sequence % 5 === 1 ? 'WARN' : 'INFO';
    const direct = demo.dataset.mode === 'direct';
    const group = target.includes('google') ? 'AUTO' : target === 'example.com' ? 'DIRECT' : 'PROXY';
    const route = direct ? 'DIRECT' : demo.dataset.mode === 'global' ? 'GLOBAL' : group;
    const node = route === 'AUTO' ? demo.dataset.auto : route === 'GLOBAL' ? demo.dataset.global : demo.dataset.node;
    const match = group === 'AUTO' ? 'RuleSet(google_domain)' : 'DomainSuffix(' + target.replace(/^api\./, '') + ')';
    const row = document.createElement('div');
    const time = document.createElement('time');
    const label = document.createElement('b');
    const text = document.createElement('span');
    row.dataset.level = severity;
    time.textContent = date.toTimeString().slice(0, 8);
    label.textContent = severity;
    label.className = severity.toLowerCase();
    text.textContent = (target === 'example.com' ? '[UDP]' : '[TCP]') + ' 127.0.0.1:' + (32000 + sequence++ % 10000) + ' --> ' + target + ':443' +
      (demo.dataset.mode === 'rule' ? ' match ' + match : '') + ' using ' +
      (route === 'DIRECT' ? route : route + '[' + node + ']') + (severity === 'ERROR' ? ' timeout' : severity === 'WARN' ? ' retry' : '');
    row.append(time, label, text);
    if (paused) {
      pending.push(row);
      if (pending.length > 200) pending.shift();
    } else list.append(row);
  }
  function showStatus() {
    pause.textContent = paused ? t('恢复') : t('暂停');
    pause.disabled = demo.dataset.running === 'false';
    status.textContent = pause.disabled ? t('采集已结束 · 保留上次观测到的记录') : paused ?
      t('已暂停显示') + (pending.length ? t(' · 新增 ') + pending.length : '') : browsing ? t('浏览历史') : t('实时采集 · 跟随最新');
    latest.hidden = !paused && !browsing;
  }
  function update() {
    while (list.childElementCount > 200) list.firstElementChild!.remove();
    refresh();
    if (!paused && !browsing) list.scrollTop = list.scrollHeight;
    showStatus();
  }
  function resume() {
    paused = browsing = false;
    list.append(...pending.splice(0));
    update();
  }
  function reset() {
    paused = browsing = false;
    pending.length = sequence = 0;
    list.classList.remove('truncate');
    list.replaceChildren();
    for (let i = 63; i >= 0; i--) append(new Date(Date.now() - i * 3000));
    update();
  }
  demo.addEventListener('demo-reset', reset);
  reset();
  pause.addEventListener('click', () => { if (paused) resume(); else { paused = true; showStatus(); } });
  clear.addEventListener('click', () => { pending.length = 0; browsing = false; list.replaceChildren(); update(); });
  latest.addEventListener('click', () => { resume(); list.focus(); });
  list.addEventListener('scroll', () => {
    if (pane.hidden) return;
    browsing = list.scrollTop + list.clientHeight < list.scrollHeight - 1;
    showStatus();
  });
  new ResizeObserver(() => {
    if (!pane.hidden && !browsing && !paused) list.scrollTop = list.scrollHeight;
  }).observe(list);
  new MutationObserver(() => {
    if (pause.disabled !== (demo.dataset.running === 'false')) resume();
  }).observe(demo, { attributeFilter: ['data-running'] });
  setInterval(() => {
    if (pane.hidden || document.hidden || pause.disabled) return;
    append(new Date());
    if (paused) showStatus();
    else update();
  }, 3000);

  return (key: string, current: HTMLElement) => {
    if (key === 'f' || (key === ' ' && current === list)) pause.click();
    else if (key === 'End') resume();
    else if (key === 'v') { list.classList.toggle('truncate'); update(); }
    else if (key === 'l') level.focus();
    else if (key === 'Home') list.scrollTop = 0;
    else if (key === 'ArrowUp' || key === 'k' || key === 'ArrowDown' || key === 'j') {
      list.scrollTop += (key === 'ArrowUp' || key === 'k' ? -1 : 1) * parseFloat(getComputedStyle(list).lineHeight);
    } else return false;
    return true;
  };
}

function initSettings(demo: HTMLElement, pane: HTMLElement, sheet: typeof showSheet) {
  const terminal = demo.querySelector('.terminal')!;
  const select = pane.querySelector('select')!;
  const cards = [...pane.querySelectorAll('article')];
  const tabs = [...pane.querySelectorAll<HTMLButtonElement>('.tool-tabs button')];
  const panels = cards[1].querySelectorAll<HTMLElement>('.tool-fields');
  let terminalDefault = false;

  function sync() {
    const set = (key: string, text: string) => {
      pane.querySelector('[data-setting="' + key + '"]')!.lastElementChild!.textContent = text;
    };
    set('hints', terminal.classList.contains('hints-hidden') ? t('已关闭') : t('已开启'));
    set('theme', document.documentElement.dataset.theme === 'light' ? t('浅色 ▾') : t('深色 ▾'));
    const tun = demo.dataset.tun === 'true' ? demo.dataset.running === 'true' ? t('已开启') : t('启动时开启') : t('已关闭');
    set('tun', tun + ' ❯');
    set('core-status', demo.dataset.running === 'false'
      ? '○ ' + t('已停止') + '  ' + t('启动')
      : '● ' + t('运行中') + '  ' + t('重启'));
    set('proxy', demo.dataset.proxy === 'true' ? t('退出后开启 ❯') : t('已关闭 ❯'));
  }
  const observer = new MutationObserver(sync);
  observer.observe(terminal, { attributeFilter: ['class'] });
  observer.observe(demo, { attributeFilter: ['data-proxy', 'data-tun', 'data-running'] });
  observer.observe(document.documentElement, { attributeFilter: ['data-theme'] });
  sync();
  select.addEventListener('blur', () => select.classList.remove('selecting'));
  select.addEventListener('change', () => {
    if (!select.value) return;
    cards[Number(select.value)].querySelector('button')!.focus();
    select.value = '';
  });
  tabs.forEach((button, i) => button.addEventListener('click', () => {
    tabs.forEach((tab, j) => {
      tab.setAttribute('aria-pressed', String(i === j));
      panels[j].hidden = i !== j;
    });
  }));
  demo.addEventListener('demo-reset', () => {
    terminalDefault = false;
    tabs[0].click();
    sync();
  });
  for (const field of pane.querySelectorAll<HTMLButtonElement>('[data-setting]')) {
    field.addEventListener('click', () => {
      const key = field.dataset.setting;
      if (key === 'theme') document.querySelector<HTMLButtonElement>('.topbar .theme-toggle')?.click();
      else if (key === 'language') {
        const english = lang === 'en';
        sheet(t('语言'), t('切换网站语言将重新载入演示。'), [
          { label: t('返回') },
          { label: english ? '简体中文' : 'English',
            run: () => {
              const url = baseFor(english ? 'zh-CN' : 'en') + '#demo/7';
              saveLanguageState(url);
              location.assign(url);
            } },
        ]);
      }
      else if (key === 'hints') demo.dispatchEvent(new Event('toggle-hints'));
      else if (key === 'proxy') {
        sheet(t('终端代理设置'), [[t('当前终端'), demo.dataset.proxy === 'true' ? t('退出后开启') : t('已关闭')],
          [t('新终端默认启用'), terminalDefault ? t('已开启') : t('已关闭')]], [
          { label: t('取消') },
          { label: terminalDefault ? t('新终端默认关闭') : t('新终端默认开启'), run: () => { terminalDefault = !terminalDefault; } },
        ]);
      } else if (key === 'ports') sheet(t('编辑代理端口'), [[t('混合端口'), '7897'], [t('使用此端口'), t('终端代理、系统代理')]]);
      else if (key === 'desktop') sheet(t('系统代理设置'), [[t('适用范围'), t('跟随当前用户桌面设置的应用')], [t('当前会话'), t('不可用')]]);
      else if (key === 'bypass') sheet(t('绕过规则'), [
        [t('公共规则'), t('终端和系统代理共用')], [t('默认绕过'), 'localhost, 127.0.0.1, ::1'],
        [t('终端代理专用'), t('无 ▸')], [t('系统代理专用'), t('无 ▸')],
      ]);
      else if (key === 'tun') sheet(t('虚拟网卡设置'), t('首次开启需要确认并授权，只影响当前用户的新连接。演示不会更改网络设置。'));
      else demo.dispatchEvent(new CustomEvent('demo-message', { detail: t('此项仅供预览，请在终端中操作。') }));
    });
  }

  return (key: string, current: HTMLElement) => {
    if (key === '/') {
      select.classList.add('selecting');
      select.focus();
      return true;
    }
    const tab = tabs.indexOf(current as HTMLButtonElement);
    const left = key === 'ArrowLeft' || key === 'h';
    const right = key === 'ArrowRight' || key === 'l';
    if (tab !== -1 && (left || right)) {
      const next = tabs[(tab + (left ? -1 : 1) + tabs.length) % tabs.length];
      next.focus();
      next.click();
      return true;
    }
    const buttons = [...pane.querySelectorAll<HTMLButtonElement>('article button')].filter(button => button.offsetWidth);
    const index = buttons.indexOf(current as HTMLButtonElement);
    if (key === 'ArrowDown' || key === 'j') buttons[Math.min(index + 1, buttons.length - 1)].focus();
    else if (key === 'ArrowUp' || key === 'k') buttons[Math.max(index - 1, 0)].focus();
    else if (left || right) {
      const card = current.closest('article');
      const across = left ? card?.previousElementSibling : card?.nextElementSibling;
      if (!card || !across || card.getBoundingClientRect().top !== across.getBoundingClientRect().top) return false;
      across.querySelector('button')!.focus();
    } else return false;
    return true;
  };
}

export function initTools(demo: HTMLElement, sheet: typeof showSheet) {
  const panes = [...demo.querySelectorAll<HTMLElement>('.tool-pane')];
  const handlers = [initRules(demo, panes[0]), initLogs(demo, panes[1]), initSettings(demo, panes[2], sheet)];
  return (page: number, event: KeyboardEvent) => {
    const pane = panes[page - 5];
    const current = event.target as HTMLElement;
    if (!pane || event.isComposing || event.metaKey || event.altKey || event.ctrlKey) return false;
    const input = pane.querySelector('input');
    if (current === input || current instanceof HTMLSelectElement) {
      if (event.key !== 'Escape' && !(current === input && event.key === 'Enter')) return false;
      const target = pane.querySelector<HTMLElement>('.tool-row:not([hidden]) .demo-rule, .demo-log-list, [data-setting="language"]');
      (target ?? pane.querySelector('button'))?.focus();
      return true;
    }
    if (event.key === '/' && input?.offsetWidth) { input.focus(); return true; }
    return handlers[page - 5](event.key, current);
  };
}
