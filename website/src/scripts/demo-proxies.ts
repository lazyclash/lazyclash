import { t } from '../i18n/client';
import { schedule } from './demo-timer';
import { showSheet } from './demo-ui';
// The fixture in DemoProxies is the source of membership, selection and latency per profile.
export function initProxies(demo: HTMLElement, updateHints: () => void) {
  const pane = demo.querySelector<HTMLElement>('.px-pane')!;
  const terminal = demo.querySelector<HTMLElement>('.terminal')!;
  const screen = terminal.querySelector<HTMLElement>('.screen')!;
  const sheets = [...pane.querySelectorAll<HTMLElement>('[data-px-profile]')];
  const box = pane.querySelector<HTMLElement>('.px-search')!;
  const input = box.querySelector('input')!;
  const empty = pane.querySelector<HTMLElement>('.px-empty')!;
  const button = (el: HTMLElement, action: string) => el.querySelector<HTMLButtonElement>(`[data-px="${action}"]`)!;
  const members = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>('.px-member')];
  const message = (detail: string) => demo.dispatchEvent(new CustomEvent('demo-message', { detail }));
  type View = {
    group?: HTMLElement;
    // Opening a result changes the visible group, not where the search started.
    filter?: { scope?: HTMLElement; query: string; collapsed: Set<HTMLElement> };
  };
  let view: View = {};
  const path: { view: View; from: HTMLElement | null; scroll: number }[] = [];
  const tests = new Map<HTMLElement, ReturnType<typeof schedule>>();
  let groups: HTMLElement[] = [];
  let previous = '';
  // A tablet has room for a directory even when its sidebar is folded.
  let narrow = terminal.clientWidth < 680;
  const named = (name?: string) => groups.find(g => g.dataset.groupName === name);
  const visible = () => groups.filter(g => !g.hidden);
  const choices = (group: HTMLElement) => members(group).filter(m => !m.hidden)
    .sort((a, b) => Number(a.style.order) - Number(b.style.order));
  const current = (group: HTMLElement) => choices(group).find(m => m.dataset.name === group.dataset.current);
  const selectable = (group: HTMLElement) => group.dataset.kind === 'Selector';
  const searchable = () => demo.dataset.mode !== 'direct' && demo.dataset.running !== 'false';

  function selection(name: string) {
    const via: string[] = [];
    const seen = new Set<string>();
    for (let group = named(name); group; group = named(name)) {
      if (seen.has(name)) return { via, node: t('循环引用') };
      if (seen.size) via.push(name);
      seen.add(name);
      if (!group.dataset.current) return { via, node: t('无固定单一节点') };
      name = group.dataset.current;
    }
    return { via, node: name };
  }
  const resolve = (name: string) => selection(name).node;

  // Quick selection is independent of the proxy page's filter, expansion and sort.
  function options(name: string) {
    const group = named(name);
    if (!group || !selectable(group) || !searchable()) return [];
    return members(group).map(member => ({
      name: member.dataset.name!,
      current: member.dataset.name === group.dataset.current,
      ms: button(member, 'delay').dataset.ms,
    }));
  }

  function choose(name: string, value: string) {
    const group = named(name);
    if (!group || !searchable() || !selectable(group) ||
        !members(group).some(m => m.dataset.name === value)) return;
    group.dataset.current = value;
    sync();
    demo.dispatchEvent(new CustomEvent('proxy-change', { detail: name }));
  }

  function sort(group: HTMLElement) {
    const control = button(group, 'sort');
    const by = control.textContent;
    button(group, 'more').textContent = by === '≡' ? '•••' : by;
    control.title = (by === 'A-Z' ? t('排序 · 名称') : by === 'ms' ? t('排序 · 延迟') : t('排序 · 默认')) + ' (s)';
    const delay = (m: HTMLElement) => Number(button(m, 'delay').dataset.ms ?? Infinity);
    members(group).sort((a, b) => {
      if (by === 'A-Z') return a.dataset.name!.localeCompare(b.dataset.name!, 'zh');
      if (by === 'ms') return delay(a) - delay(b);
      return Number(a.dataset.order) - Number(b.dataset.order);
    }).forEach((m, i) => { m.style.order = String(i); });
  }

  function paintDelay(b: HTMLButtonElement) {
    if (b.disabled) return;
    const ms = b.dataset.ms;
    b.textContent = b.dataset.pending ? '…' : ms ? ms + 'ms' : '⚡︎';
    b.classList.toggle('slow', Number(ms) >= 150);
    b.title = t('延迟测试') + ' (t)';
  }

  function sync() {
    const { mode, profile, running } = demo.dataset;
    const identity = [mode, profile, running].join('/');
    if (identity !== previous) {
      previous = identity;
      for (const group of tests.keys()) stop(group);
      path.length = 0;
      view = {};
      sheets.forEach(sheet => { sheet.hidden = sheet.dataset.pxProfile !== profile; });
      groups = [...sheets[Number(profile)].querySelectorAll<HTMLElement>('.px-group')];
    }
    demo.dataset.node = resolve('PROXY');
    demo.dataset.auto = resolve('AUTO');
    demo.dataset.global = resolve('GLOBAL');
    const unavailable = running === 'false' ? t('启动内核后显示代理组') : mode === 'direct' ? t('所有流量均直接连接。') : '';
    const { group: solo, filter } = view;
    box.hidden = !filter;
    input.value = filter?.query ?? '';
    const term = input.value.trim().toLowerCase();
    const matches = (text: string) => text.toLowerCase().includes(term);
    let count = 0;
    let expanded = false;
    for (const group of groups) {
      const { groupName, current, kind } = group.dataset;
      group.hidden = !!unavailable || (solo ? group !== solo : (groupName === 'GLOBAL') !== (mode === 'global'));
      if (group.hidden) continue;
      const alias = kind === 'URLTest' ? t('url-test 自动选择') : kind === 'LoadBalance' ? 'load-balance' : t('手动选择');
      const all = !filter?.scope && matches(groupName + ' ' + kind + ' ' + alias);
      const result = resolve(groupName!);
      group.querySelector('.px-current')!.textContent = current && current !== result ? current + ' → ' + result : result;
      let size = 0;
      let found = false;
      for (const member of members(group)) {
        const { name, type } = member.dataset;
        member.hidden = !(all || matches(name + ' ' + type));
        if (member.hidden) continue;
        size++;
        const selected = name === current;
        found ||= selected;
        member.classList.toggle('active', selected);
        button(member, 'choose').setAttribute('aria-pressed', String(selected));
        if (name && named(name)) member.querySelector('.px-meta')!.textContent = type + ' · ' + resolve(name);
        paintDelay(button(member, 'delay'));
      }
      group.hidden = !solo && !size;
      if (group.hidden) continue;
      count += size;
      const open = !!solo || (!narrow && (term ? !filter?.collapsed.has(group) : group.dataset.open === 'true'));
      expanded ||= open;
      button(group, 'expand').setAttribute('aria-expanded', String(open));
      group.querySelector<HTMLElement>('.px-grid')!.hidden = !open;
      group.querySelector('.px-count')!.textContent = size + (open ? '  ⌃' : '  ⌄');
      const find = button(group, 'find');
      if (find) find.hidden = !found;
      button(group, 'sort').disabled = size < 2;
      button(group, 'more').disabled = !found && size < 2;
      sort(group);
    }
    const backButton = button(pane, 'back');
    backButton.hidden = !solo;
    if (solo) {
      const previous = path.at(filter?.scope ? -2 : -1)?.view;
      backButton.textContent = previous?.group || previous?.filter ? t('‹ 返回') : t('‹ 代理组');
    }
    button(pane, 'fold').hidden = !!solo || !expanded;
    input.placeholder = filter?.scope ? t('搜索组内节点…') : t('搜索代理组或节点…');
    box.querySelector('span')!.textContent = (solo ? t('本组 · ') + solo.dataset.groupName : t('全部组 · ') + visible().length + t(' 组')) + ' · ' + count + t(' 项');
    empty.textContent = unavailable || (solo ? t('未找到匹配的节点') : t('未找到匹配的代理组或节点'));
    empty.hidden = count > 0;
  }

  function locate(el?: HTMLElement | null) {
    const target = el ?? button(pane, 'providers');
    target.focus({ preventScroll: true });
    (target.closest('.px-member') ?? target).scrollIntoView({ block: 'nearest', container: 'nearest' } as ScrollIntoViewOptions);
  }

  function focus() {
    const first = visible()[0];
    locate(first && button(first, 'expand'));
  }

  function enter(next: View, from: HTMLElement | null) {
    path.push({ view, from, scroll: screen.scrollTop });
    view = next;
    screen.scrollTop = 0;
  }

  function show(group: HTMLElement) {
    if (!view.group) {
      if (narrow) enter({ ...view, group }, button(group, 'expand'));
      else if (view.filter?.query.trim()) view.filter.collapsed.delete(group);
      else group.dataset.open = 'true';
    }
    sync();
  }

  function find(group: HTMLElement) {
    const item = current(group) ?? choices(group)[0];
    locate(item ? button(item, 'choose') : button(group, 'expand'));
  }

  function open(name: string) {
    path.length = 0;
    view = {};
    sync();
    const group = named(name);
    if (!group || group.hidden) return focus();
    show(group);
    find(group);
  }

  function back(leaveGroup = false) {
    if (leaveGroup && view.filter?.scope) path.pop();
    const saved = path.pop();
    if (!saved) return;
    view = saved.view;
    const { from, scroll } = saved;
    const group = from?.closest<HTMLElement>('.px-member')?.closest<HTMLElement>('.px-group');
    if (narrow && group && !view.group) enter({ ...view, group }, button(group, 'expand'));
    sync();
    screen.scrollTop = scroll;
    if (from?.getClientRects().length) locate(from);
    else focus();
  }

  function search() {
    if (!searchable()) return;
    if (!view.filter || view.filter.scope !== view.group) {
      const filter = { scope: view.group, query: '', collapsed: new Set<HTMLElement>() };
      enter({ ...view, filter }, pane.querySelector(':focus'));
    }
    sync();
    locate(input);
  }

  input.addEventListener('input', () => {
    if (!view.filter) return;
    view.filter.query = input.value;
    view.filter.collapsed.clear();
    screen.scrollTop = 0;
    sync();
    updateHints();
  });

  function stop(group: HTMLElement) {
    tests.get(group)?.cancel();
    tests.delete(group);
    const test = button(group, 'test');
    test.removeAttribute('aria-busy');
    test.textContent = '⚡︎';
    test.setAttribute('aria-label', group.dataset.groupName + t(' 整组延迟测试'));
    for (const b of group.querySelectorAll<HTMLButtonElement>('[data-pending]')) {
      delete b.dataset.pending;
      paintDelay(b);
    }
    updateHints();
  }

  function measure(group: HTMLElement, single?: HTMLButtonElement) {
    if (tests.has(group)) {
      if (!single) stop(group);
      return;
    }
    if (!single) show(group);
    const queue = (single ? [single] : members(group).map(m => button(m, 'delay'))).filter(b => !b.disabled);
    for (const b of queue) {
      b.dataset.pending = 'true';
      paintDelay(b);
    }
    const test = button(group, 'test');
    let done = 0;
    function next() {
      if (done === queue.length) return stop(group);
      if (!single) {
        test.setAttribute('aria-busy', 'true');
        test.setAttribute('aria-label', group.dataset.groupName + t(' 取消延迟测试'));
        test.textContent = t('取消 %s/%s', done, queue.length);
      }
      tests.set(group, schedule(done ? 200 : 450, () => {
        const b = queue[done++];
        b.dataset.ms = String(Number(b.dataset.delay) + Math.floor(Math.random() * 13) - 6);
        delete b.dataset.pending;
        paintDelay(b);
        sort(group);
        next();
      }));
    }
    next();
  }

  pane.addEventListener('click', event => {
    const control = (event.target as Element).closest<HTMLButtonElement>('[data-px]');
    if (!control) return;
    const group = control.closest<HTMLElement>('.px-group')!;
    const member = control.closest<HTMLElement>('.px-member')!;
    switch (control.dataset.px) {
      case 'back': return back(true);
      case 'providers':
        const body = demo.dataset.running === 'false' ? t('启动内核后显示代理集合') : t('暂无代理集合');
        return demo.dispatchEvent(new CustomEvent('demo-sheet', { detail: { title: t('代理集合'), body } }));
      case 'dismiss': input.value = ''; input.dispatchEvent(new Event('input')); return locate(input);
      case 'fold':
        if (view.filter?.query.trim()) view.filter.collapsed = new Set(groups);
        else for (const g of groups) g.dataset.open = 'false';
        sync();
        return focus();
      case 'expand':
        if (view.group) return back(true);
        if (narrow) { show(group); return find(group); }
        const open = button(group, 'expand').getAttribute('aria-expanded') === 'true';
        if (view.filter?.query.trim()) {
          if (open) view.filter.collapsed.add(group);
          else view.filter.collapsed.delete(group);
        } else group.dataset.open = String(!open);
        sync();
        return locate(button(group, 'expand'));
      case 'test': return measure(group);
      case 'delay': return measure(group, control);
      case 'more': {
        const order = button(group, 'sort');
        const actions: { label: string; run?: () => void }[] = [{ label: t('返回') }];
        if (current(group)) actions.push({ label: t('定位当前节点'), run: () => { show(group); find(group); } });
        if (!order.disabled) {
          for (const [key, label] of [['ms', t('按延迟排序')], ['A-Z', t('按名称排序')], ['≡', t('恢复默认顺序')]]) {
            actions.push({ label, run: () => { order.textContent = key; show(group); } });
          }
        }
        return showSheet(group.dataset.groupName!, t('定位当前成员或切换排序'), actions);
      }
      case 'sort':
        control.textContent = control.textContent === '≡' ? 'A-Z' : control.textContent === 'A-Z' ? 'ms' : '≡';
        return sort(group);
      case 'find': show(group); return find(group);
      case 'jump':
        const target = named(member.dataset.name)!;
        enter({ group: target }, button(member, 'choose'));
        sync();
        return find(target);
      case 'choose':
        if (!selectable(group)) return message(t('该组仅查看，成员由内核决定'));
        choose(group.dataset.groupName!, member.dataset.name!);
    }
  });

  function hints(control: HTMLElement) {
    if (control === input) return input.value.trim() ? [t('Enter 结果'), t('Esc 退出搜索')] : [t('Esc 退出搜索')];
    const group = control.closest<HTMLElement>('.px-group');
    const member = control.closest<HTMLElement>('.px-member');
    const action = control.dataset.px;
    const expanded = group && button(group, 'expand').getAttribute('aria-expanded') === 'true';
    const testing = group && tests.has(group);
    const test = testing ? t('取消延迟测试') : t('整组延迟测试');
    const actions: Record<string, string> = {
      expand: view.group ? t('返回') : expanded ? t('收起组') : t('展开组'),
      choose: group && selectable(group) ? t('选用') : '',
      jump: t('进入组'), delay: testing ? '' : t('延迟测试'), test, find: t('定位'), sort: t('排序'),
      dismiss: t('清空搜索'), fold: t('全部收起'), providers: t('代理集合'), back: t('返回'),
    };
    const label = action ? actions[action] : control.dataset.mode ? t('切换模式') : '';
    const alias = action === 'expand' && !expanded && !view.group ? 'o'
      : action === 'test' ? 'T' : action === 'delay' ? 't' : '';
    const items = label ? [(alias ? 'Enter/' + alias : 'Enter') + ' ' + label] : [];
    if (searchable()) {
      if (narrow) items.unshift(t('/ 搜索'));
      else items.push(t('/ 搜索'));
    }
    if (member && action !== 'jump' && button(member, 'jump')) items.push(t('o 进入组'));
    items.push(expanded && !member && !path.length ? t('Esc 收起组') : t('Esc 返回'), t('? 说明'));
    if (!narrow) items.push(t('↑↓ 移动'));
    if (group) {
      if (member && !testing && !button(member, 'delay').disabled && action !== 'delay') items.push(t('t 延迟测试'));
      if (action !== 'test') items.push('T ' + test);
      if (button(group, 'find')?.hidden === false && action !== 'find') items.push(t('f 定位'));
      if (!button(group, 'sort').disabled && action !== 'sort') items.push(t('s 排序'));
    }
    return items;
  }

  function key(event: KeyboardEvent): boolean {
    const k = event.key;
    const active = document.activeElement as HTMLElement;
    if (event.isComposing || event.ctrlKey || event.altKey || event.metaKey) return false;
    if (active === input) {
      if (k === 'Escape' || (k === 'Enter' && !input.value.trim())) back();
      else if (k === 'Enter' || k === 'ArrowDown') {
        const group = visible()[0];
        if (group) {
          const first = choices(group)[0];
          locate(first && !group.querySelector<HTMLElement>('.px-grid')!.hidden ? button(first, 'choose') : button(group, 'expand'));
        }
      } else return false;
      return true;
    }
    const group = active.closest<HTMLElement>('.px-group') ?? visible()[0];
    const member = active.closest<HTMLElement>('.px-member');
    if (k === '/') search();
    else if (k === 'Escape' && path.length) back();
    else if (!group) return false;
    else if (k === 'Escape' && member) locate(button(group, 'expand'));
    else if (k === 'Escape' && button(group, 'expand').getAttribute('aria-expanded') === 'true') button(group, 'expand').click();
    else if (k === 'T' || (k === 't' && event.shiftKey)) button(group, 'test').click();
    else if (k === 't' && member) button(member, 'delay').click();
    else if (k === 's') button(group, 'sort').click();
    else if (k === 'f' && current(group)) button(group, 'find').click();
    else if (k === 'o' && member) button(member, 'jump')?.click();
    else if (k === 'o') {
      const expand = button(group, 'expand');
      if (expand.getAttribute('aria-expanded') !== 'true') expand.click();
    } else if (['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'k', 'j', 'h', 'l', 'Home', 'End'].includes(k)) {
      const rows: HTMLElement[][] = [];
      for (const g of visible()) {
        rows.push([button(g, 'expand')]);
        const grid = g.querySelector<HTMLElement>('.px-grid')!;
        if (grid.hidden) continue;
        const cols = getComputedStyle(grid).gridTemplateColumns.split(' ').length;
        choices(g).forEach((m, index) => {
          if (!(index % cols)) rows.push([]);
          rows.at(-1)!.push(button(m, 'choose'));
        });
      }
      const item = member ? button(member, 'choose') : button(group, 'expand');
      let row = rows.findIndex(r => r.includes(item));
      if (row < 0) return false;
      let col = rows[row].indexOf(item);
      if (k === 'Home') { focus(); return true; }
      if (k === 'End') { locate(rows.at(-1)!.at(-1)); return true; }
      if (k === 'k' || k === 'ArrowUp') row--;
      if (k === 'j' || k === 'ArrowDown') row++;
      if (k === 'h' || k === 'ArrowLeft') col--;
      if (k === 'l' || k === 'ArrowRight') col++;
      if (rows[row]) locate(rows[row][Math.max(0, Math.min(col, rows[row].length - 1))]);
    } else return false;
    return true;
  }

  // A guided tour starts from the collapsed directory, whatever was open before.
  function reset() {
    for (const group of [...tests.keys()]) stop(group);
    path.length = 0;
    view = {};
    for (const group of pane.querySelectorAll<HTMLElement>('.px-group')) group.dataset.open = 'false';
    sync();
  }

  // Preserve the initial selections and readings from DemoProxies, including
  // groups belonging to the other subscription. A tour only resets the view.
  const initialGroups = [...pane.querySelectorAll<HTMLElement>('.px-group')].map(group => ({
    group, current: group.dataset.current!, delays: members(group).map(item => button(item, 'delay').dataset.ms),
  }));
  demo.addEventListener('demo-reset', () => {
    for (const { group, current, delays } of initialGroups) {
      group.dataset.current = current;
      button(group, 'sort').textContent = '≡';
      members(group).forEach((item, i) => {
        const delay = button(item, 'delay');
        if (delays[i] === undefined) delete delay.dataset.ms;
        else delay.dataset.ms = delays[i];
      });
    }
    reset();
    preview();
  });

  // Keep the introductory groups visible through a resize until the visitor
  // starts using the terminal. Never focus a node on page load.
  function preview() {
    const auto = named('AUTO')!;
    auto.dataset.open = String(!narrow);
    show(named('PROXY')!);
    // Measure the live grid so wrapping, fonts and member counts all count.
    if (!narrow && pane.offsetHeight > screen.clientHeight) {
      auto.dataset.open = 'false';
      sync();
    }
  }
  sync();
  preview();
  let previewing = true;
  demo.addEventListener('focusin', () => { previewing = false; }, { once: true });

  new ResizeObserver(() => {
    const wasNarrow = narrow;
    narrow = terminal.clientWidth < 680;
    if (previewing) {
      path.length = 0;
      view = {};
      preview();
      return;
    }
    if (narrow === wasNarrow) return;
    const active = pane.querySelector<HTMLElement>('.px-member:focus-within')?.closest<HTMLElement>('.px-group');
    if (narrow && active && !view.group) enter({ ...view, group: active }, button(active, 'expand'));
    sync();
  }).observe(screen);

  function controlMeasurement(action: 'pause' | 'resume' | 'cancel') {
    const group = named('PROXY')!;
    if (action === 'cancel') stop(group);
    else tests.get(group)?.[action]();
  }

  return { sync, key, open, focus, hints, reset, selection, options, choose, controlMeasurement };
}
