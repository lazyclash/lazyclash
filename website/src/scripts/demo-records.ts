import { lang, t } from '../i18n/client';
import { demo, notify, showSheet } from './demo-ui';
import { searchPattern } from './demo-tools';

export function initSubscriptions(onChange: () => void, updateHints: () => void) {
  const pane = demo.querySelector<HTMLElement>('[data-pane="3"]')!;
  const cards = [...pane.querySelectorAll<HTMLButtonElement>('[data-sub]')];
  const active = () => cards[Number(demo.dataset.profile)];
  let hovered: HTMLButtonElement | null = null;

  function sync() {
    const sub = active();
    cards.forEach(card => card.setAttribute('aria-pressed', String(card === sub)));
    for (const [from, to] of [['[data-title]', '[data-subtitle]'], ['[data-title]', '[data-inline-name]'],
      ['.host', '[data-source]'],
      ['[data-updated]', '[data-age]'], ['[data-used]', '[data-usage]'], ['[data-date]', '[data-expires]']]) {
      demo.querySelector(to)!.textContent = sub.querySelector(from)!.textContent;
    }
    demo.querySelector<HTMLProgressElement>('.quota progress')!.value = sub.querySelector('progress')!.value;
  }
  function choose(card: HTMLButtonElement) {
    if (card === active()) return;
    demo.dataset.profile = card.dataset.sub;
    sync();
    onChange();
    notify(t('已选用 ') + card.getAttribute('aria-label'));
  }
  function update(card: HTMLButtonElement) {
    card.querySelector('[data-updated]')!.textContent = t('刚刚');
    sync();
    notify(t('示例订阅已更新'));
  }
  function settings(card: HTMLButtonElement) {
    showSheet(t('订阅设置'), [
      [t('名称'), card.getAttribute('aria-label')!], [t('来源'), card.querySelector('.host')!.textContent!],
      [t('更新方式'), t('直连')], [t('自动更新'), t('每 24 小时')], [t('流量'), card.querySelector('[data-used]')!.textContent!],
      [t('有效期'), card.querySelector('[data-date]')!.textContent!],
    ], [{ label: t('返回') }, { label: t('菜单'), run: () => menu(card) }]);
  }
  function menu(card: HTMLButtonElement) {
    showSheet(t('订阅菜单'), card.getAttribute('aria-label')!, [
      { label: t('返回') }, { label: t('设置'), run: () => settings(card) }, { label: t('更新'), run: () => update(card) },
      ...(card === active() ? [] : [{ label: t('选用'), run: () => choose(card) }]),
    ]);
  }
  const sample = () => showSheet(t('导入订阅'), t('点击卡片切换示例订阅，也可以按 m 或点击 ⋯，再选择「选用」。按 Enter 打开订阅设置。\n请在本机终端中导入自己的订阅。'));
  const actions = new Map<HTMLElement, string>();
  function bind(button: HTMLButtonElement, label: string, run: (event: MouseEvent) => void) {
    actions.set(button, label);
    button.addEventListener('click', run);
  }
  pane.querySelectorAll<HTMLButtonElement>('.sub-bar button').forEach(b => bind(b, t('导入说明'), sample));
  bind(pane.querySelector('[data-summary]')!, t('设置'), () => settings(active()));
  bind(pane.querySelector('[data-update-all]')!, t('更新全部'), () => cards.forEach(update));
  for (const card of cards) {
    const [refresh, more] = card.parentElement!.querySelectorAll<HTMLButtonElement>('.sub-actions button');
    // Keyboard and assistive activations have no pointer click count.
    bind(card, t('设置'), event => event.detail ? choose(card) : settings(card));
    card.addEventListener('pointerenter', event => {
      if (event.pointerType !== 'mouse') return;
      hovered = card;
      updateHints();
    });
    card.addEventListener('pointerleave', event => {
      if (event.pointerType !== 'mouse') return;
      hovered = null;
      updateHints();
    });
    bind(refresh, t('更新'), () => update(card));
    bind(more, t('菜单'), () => menu(card));
  }
  const ages = cards.map(card => card.querySelector('[data-updated]')!.textContent);
  demo.addEventListener('demo-reset', () => {
    hovered = null;
    cards.forEach((card, index) => { card.querySelector('[data-updated]')!.textContent = ages[index]; });
    sync();
  });
  sync();

  function key(event: KeyboardEvent) {
    const element = document.activeElement as HTMLElement;
    const card = element.closest('.sub-card')?.querySelector<HTMLButtonElement>('[data-sub]') ?? active();
    if (event.key === 'm') menu(card);
    else if (event.key === 'a') sample();
    else if (['ArrowLeft', 'ArrowUp', 'k', 'h'].includes(event.key)) cards[0].focus();
    else if (['ArrowRight', 'ArrowDown', 'j', 'l'].includes(event.key)) cards[1].focus();
    else return false;
    return true;
  }
  function hints(control: HTMLElement) {
    const action = actions.get(control);
    const items = [t('↑↓←→ 选择'), t('Esc 返回'), t('Tab 操作')];
    if (action) items.unshift('Enter ' + action);
    if (action !== t('菜单')) items.push(t('m 菜单'));
    if (hovered && hovered !== active()) items.unshift(t('单击 选用'));
    return items;
  }
  return { focus: () => active().focus({ preventScroll: true }), key, hints, sync, choose };
}

export function initConnections() {
  const pane = demo.querySelector<HTMLElement>('[data-pane="4"]')!;
  const input = pane.querySelector('input')!;
  const options = [...pane.querySelectorAll<HTMLButtonElement>('.tool-search button')];
  const empty = pane.querySelector<HTMLElement>('.tool-empty')!;
  const rows = [...pane.querySelectorAll<HTMLButtonElement>('.conn-entry')];
  const columns = [...pane.querySelectorAll<HTMLButtonElement>('[data-sort]')];
  const opened = pane.querySelector<HTMLButtonElement>('[data-opened]')!;
  const closed = pane.querySelector<HTMLButtonElement>('[data-closed]')!;
  const pause = pane.querySelector<HTMLButtonElement>('[data-freeze]')!;
  const closeAll = pane.querySelector<HTMLButtonElement>('[data-end-all]')!;
  const finished = new Set<HTMLButtonElement>();
  let history = false;
  let frozen = false;
  let seconds = 1;
  let sortBy = -1;
  let descending = false;
  const visible = () => rows.filter(row => !row.hidden).sort((a, b) => Number(a.style.order) - Number(b.style.order));
  const focus = () => (visible()[0] ?? (history ? closed : opened)).focus();

  function tick() {
    rows.forEach((row, i) => {
      if (finished.has(row)) return;
      row.querySelector('[data-elapsed]')!.textContent = (i + 1 + Math.floor(seconds / 60)) + 'm' + String(seconds % 60).padStart(2, '0') + 's';
    });
    pane.querySelector('[data-rx]')!.textContent = demo.querySelector('#total-down')!.textContent;
    pane.querySelector('[data-tx]')!.textContent = demo.querySelector('#total-up')!.textContent;
  }
  setInterval(() => {
    if (pane.hidden || document.hidden || frozen || demo.dataset.running === 'false') return;
    seconds++;
    tick();
  }, 1000);

  function sync() {
    const { mode, running, node, auto, global } = demo.dataset;
    const stopped = running === 'false';
    const count = stopped ? 0 : rows.length - finished.size;
    demo.dataset.count = String(count);
    opened.textContent = t('活动中 ') + count;
    closed.textContent = t('已关闭 ') + finished.size;
    opened.setAttribute('aria-pressed', String(!history));
    closed.setAttribute('aria-pressed', String(history));
    pause.disabled = stopped || history;
    closeAll.disabled = !count || history;
    pause.textContent = frozen ? t('恢复') : t('暂停');
    const [sensitive, word, regex] = options.map(option => option.getAttribute('aria-pressed') === 'true');
    const query = input.value.trim();
    const pattern = searchPattern(query, sensitive, word, regex);
    input.setAttribute('aria-invalid', String(!pattern));
    for (const row of rows) {
      const info = row.dataset;
      if (!finished.has(row)) {
        const group = mode === 'global' ? 'GLOBAL' : mode === 'direct' ? 'DIRECT' : info.chain;
        const selected = group === 'GLOBAL' ? global : group === 'AUTO' ? auto : node;
        row.querySelector('[data-via]')!.textContent = group === 'DIRECT' ? group : group + ' → ' + selected;
        info.matched = mode === 'direct' ? t('直连模式') : mode === 'global' ? t('全局模式') : info.rule;
      }
      const fields = [row.getAttribute('aria-label'), info.process, info.ip, info.matched, row.children[2].textContent];
      row.hidden = (!history && stopped) || finished.has(row) !== history || !fields.some(field => pattern?.test(field!));
    }
    const size = visible().length;
    pane.querySelector('[data-count-label]')!.textContent = query ? size + ' / ' + (history ? finished.size : count) : '';
    empty.hidden = size > 0;
    empty.textContent = !pattern ? t('正则表达式无效') : stopped && !history ? t('启动内核后显示连接') :
      query ? t('未找到匹配的连接') : history ? t('暂无已关闭的连接') : t('暂无活动连接');
    tick();
  }

  function sort(index: number) {
    descending = sortBy === index ? !descending : index >= 3;
    sortBy = index;
    const value = (row: HTMLButtonElement) => row.children[index].textContent!;
    const compare = (a: HTMLButtonElement, b: HTMLButtonElement) => {
      if (index === 4) {
        const speed = (row: HTMLButtonElement) => parseFloat(value(row)) * (value(row).includes('KiB') ? 1024 : 1);
        return speed(a) - speed(b);
      }
      return value(a).localeCompare(value(b), 'zh', { numeric: true });
    };
    [...rows].sort((a, b) => descending ? compare(b, a) : compare(a, b))
      .forEach((row, i) => { row.style.order = String(i); });
    columns.forEach((column, i) => column.setAttribute('aria-pressed', String(index === i)));
  }
  function confirmClose(entries: HTMLButtonElement[]) {
    if (!entries.length) return;
    showSheet(entries.length === 1 ? t('关闭连接') : t('关闭全部连接'),
      entries.length === 1 ? entries[0].getAttribute('aria-label')! : t('即将关闭 ') + entries.length + t(' 条示例连接。'), [
        { label: t('取消') }, { label: t('确认关闭'), danger: true, run: () => {
          entries.forEach(entry => finished.add(entry));
          sync();
          focus();
        } },
      ]);
  }
  function detail(row: HTMLButtonElement) {
    const [target, protocol, via, down, up, duration] = [...row.children].map(el => el.textContent!);
    showSheet(t('连接详情'), [
      [t('目标'), target], [t('状态'), history ? (lang === 'en' ? 'Closed' : t('已关闭')) : frozen ? t('暂停 · 活动中') : t('实时 · 活动中')],
      [t('代理链'), via, true], [t('规则'), row.dataset.matched!, true], [t('网络 / 入站'), protocol.toLowerCase() + ' / HTTP'],
      [t('进程'), row.dataset.process!], [t('来源'), '127.0.0.1:' + row.dataset.sourcePort], [t('解析 IP'), row.dataset.ip!],
      [t('↓ 速度'), down], [t('↑ 速度'), up], [t('时长'), duration],
    ], [{ label: t('返回') }, ...(history ? [] : [{ label: t('关闭连接'), danger: true, run: () => confirmClose([row]) }])]);
  }
  for (const option of options) option.addEventListener('click', () => {
    option.setAttribute('aria-pressed', String(option.getAttribute('aria-pressed') !== 'true'));
    sync();
  });
  columns.forEach((column, i) => column.addEventListener('click', () => sort(i)));
  rows.forEach(row => row.addEventListener('click', () => detail(row)));
  input.addEventListener('input', sync);
  pause.addEventListener('click', () => { frozen = !frozen; sync(); });
  opened.addEventListener('click', () => { history = false; sync(); focus(); });
  closed.addEventListener('click', () => { history = true; sync(); focus(); });
  closeAll.addEventListener('click', () => confirmClose(rows.filter(row => !finished.has(row))));
  sync();

  function key(event: KeyboardEvent) {
    const k = event.key;
    if (document.activeElement === input) {
      if (k === 'Escape') { input.value = ''; sync(); }
      else if (k !== 'Enter' && k !== 'ArrowDown') return false;
      focus();
      return true;
    }
    const items = visible();
    const pos = Math.max(0, items.indexOf(document.activeElement as HTMLButtonElement));
    if (k === '/') input.focus();
    else if (k === 'v') (history ? opened : closed).click();
    else if (k === 'p') pause.click();
    else if (k === 'x' && !history && items[pos]) confirmClose([items[pos]]);
    else if (k === 's') sort((sortBy + 1) % columns.length);
    else if (k === 'ArrowDown' || k === 'j') items[pos + 1]?.focus();
    else if (k === 'ArrowUp' || k === 'k') items[pos - 1]?.focus();
    else if (k === 'Escape' && input.value) { input.value = ''; sync(); focus(); }
    else return false;
    return true;
  }
  // A guided tour starts from the live, unfiltered list with every sample connection.
  function reset() {
    history = frozen = false;
    sortBy = -1;
    seconds = 1;
    rows.forEach(row => row.style.removeProperty('order'));
    columns.forEach(column => column.removeAttribute('aria-pressed'));
    finished.clear();
    input.value = '';
    options.forEach(option => option.setAttribute('aria-pressed', 'false'));
    sync();
  }
  return { focus, key, sync, reset };
}
