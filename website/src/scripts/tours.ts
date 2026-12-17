import { lang, t } from '../i18n/client';
import { schedule } from './demo-timer';
import { guideLink } from '../i18n/locale';
// A task reuses the local preview's controls. Only explicit demo links start playback.
import { clearMessage, demo, dismissSheet, notify, showSheet, terminal } from './demo-ui';

interface Hooks {
  refresh(): void;
  resetProxies(): void;
  resetConnections(): void;
  chooseProxy(name: string): void;
  chooseProfile(card: HTMLButtonElement): void;
  controlMeasurement(action: 'pause' | 'resume' | 'cancel'): void;
  showSelection(): void;
  resetDemo(): void;
}

type Task = 'start' | 'nodes' | 'trace' | 'profile' | 'shell';
interface Step {
  keys: string;
  text: string;
  run(): void | Promise<void>;
  target?: string;
  // Preview the control, then mark either the result or the same control.
  control?: () => HTMLElement;
  hold?: number;
}
interface Tour {
  prepare?(): void;
  steps(): Step[];
  summary(): string;
  next: Task;
  guide: string;
}

export function initTours(hooks: Hooks) {
  const find = <T extends HTMLElement>(selector: string) => terminal.querySelector<T>(selector)!;
  const bar = find('.tours');
  const toggle = find<HTMLButtonElement>('.tour-toggle');
  const toolbar = find('.window-bar');
  const pauseButton = find<HTMLButtonElement>('[data-tour-pause]');
  const meter = find('.tour-meter');
  const quiet = window.matchMedia('(prefers-reduced-motion: reduce)');
  let fold: Animation | undefined;
  let fade: Animation | undefined;

  function finishFold() {
    fold?.cancel();
    fade?.cancel();
    fold = fade = undefined;
    delete bar.dataset.folding;
    delete toolbar.dataset.folding;
    bar.inert = false;
  }
  quiet.addEventListener('change', finishFold);

  function showTasks(open: boolean) {
    if (toggle.getAttribute('aria-expanded') === String(open)) return;
    const from = toolbar.offsetHeight;
    const opacity = fade ? getComputedStyle(bar).opacity : open ? '0' : '1';
    finishFold();
    toggle.setAttribute('aria-expanded', String(open));
    const to = toolbar.offsetHeight;
    if (quiet.matches || !toggle.offsetWidth || Math.abs(from - to) < 1) return;
    bar.inert = !open;
    toolbar.dataset.folding = '';
    bar.dataset.folding = '';
    const timing = { duration: 220, easing: 'cubic-bezier(.2, .7, .25, 1)' };
    fold = toolbar.animate({ height: [from + 'px', to + 'px'] }, timing);
    fade = bar.animate({ opacity: [opacity, open ? '1' : '0'] }, timing);
    fold.onfinish = finishFold;
  }
  const revealTasks = () => showTasks(true);
  const buttons = [...bar.querySelectorAll<HTMLButtonElement>('[data-tour]')];
  const buttonFor = (id: Task) => buttons.find(el => el.dataset.tour === id)!;
  const caption = find('.tour-caption');
  const [keys, text, count] = [...caption.children] as HTMLElement[];
  const result = find('.tour-result');
  const next = find<HTMLButtonElement>('[data-next]');
  const guide = find<HTMLAnchorElement>('[data-guide]');
  // The node tour is shared by two articles. Only use the referrer to
  // distinguish them, never as the destination of the link itself.
  const fromSetup = location.hash === '#demo/nodes' && (demo.hasAttribute('data-from-setup') ||
    document.referrer === new URL(guideLink(lang, 'start'), location.origin).href);
  demo.toggleAttribute('data-from-setup', fromSetup);
  let current: AbortController | undefined;
  let timer: ReturnType<typeof schedule> | undefined;
  let progress: Animation | undefined;
  let paused = false;
  let measuring = false;
  let marked: HTMLElement | undefined;
  let playbackFocus: HTMLElement | undefined;
  let suggestionTimer: number;

  // Check the specific run after each wait, including within repeated key presses.
  const pause = async (ms: number) => {
    const signal = current!.signal;
    await new Promise<void>(resolve => {
      function finish() {
        signal.removeEventListener('abort', finish);
        timer?.cancel();
        timer = undefined;
        resolve();
      }
      signal.addEventListener('abort', finish);
      timer = schedule(ms, finish);
      if (paused) timer.pause();
    });
    signal.throwIfAborted();
  };

  function setPaused(value: boolean) {
    if (paused === value) return;
    paused = value;
    if (measuring) hooks.controlMeasurement(paused ? 'pause' : 'resume');
    if (paused) {
      timer?.pause();
      if (progress?.playState === 'running') progress.pause();
    } else {
      timer?.resume();
      if (progress?.playState === 'paused') progress.play();
    }
    bar.toggleAttribute('data-paused', paused);
    pauseButton.classList.toggle('paused', paused);
    pauseButton.setAttribute('aria-label', paused ? t('继续演示') : t('暂停演示'));
    pauseButton.querySelector('span')!.textContent = paused ? t('继续') : t('暂停');
  }
  pauseButton.addEventListener('click', () => setPaused(!paused));

  function press(key: string) {
    // Playback controls and theme toggles may temporarily own keyboard focus.
    if (!terminal.querySelector('.console :focus:not(#toggle-traffic)')) playbackFocus?.focus({ preventScroll: true });
    const active = document.activeElement as HTMLElement | null;
    const target = active?.closest('.console') && terminal.contains(active) ? active : demo;
    if (key === 'Enter' && target instanceof HTMLButtonElement) target.click();
    else target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
  }

  function highlight(target?: HTMLElement) {
    marked?.removeAttribute('data-highlight');
    marked = target;
    if (!target) return;
    target.dataset.highlight = '';
    revealTarget();
    // WebKit may finish scrolling the previously focused card on the next
    // frame. Recheck the target without ever scrolling the document.
    if (target.closest('.screen')) requestAnimationFrame(() => {
      if (marked === target) revealTarget();
    });
  }

  function revealTarget() {
    const target = marked;
    if (!target) return;
    // Only scroll the inner screen. A tour must never pull the page away from install.
    if (target.matches('.sheet-body')) {
      const field = target.querySelector<HTMLElement>('[data-emphasis]');
      if (field && target.scrollHeight > target.clientHeight) {
        target.scrollTop += field.getBoundingClientRect().top - target.getBoundingClientRect().top - 4;
      }
      return;
    }
    const screen = target.closest('.screen');
    if (!screen) return;
    const bounds = screen.getBoundingClientRect();
    // Group headers stay pinned below the page heading as the grid scrolls.
    const group = target.closest('.px-grid')?.closest('.px-group');
    const pinned = group?.querySelector<HTMLElement>('.px-head')?.offsetHeight ?? 0;
    const top = bounds.top + find('.pane:not([hidden]) .page-heading').offsetHeight + pinned;
    // Keep the card title visible alongside the selected node on a phone.
    const card = target.closest('.ov-card')?.getBoundingClientRect();
    const rect = card && card.height <= bounds.bottom - top ? card : target.getBoundingClientRect();
    if (rect.bottom > bounds.bottom || rect.top < top) {
      screen.scrollTop += rect.top - top - Math.max(0, (bounds.bottom - top - rect.height) / 2);
    }
  }

  // Expanding or rotating a phone reflows the cards and can move the result off screen.
  new ResizeObserver(revealTarget).observe(find('.screen'));

  async function search(value: string) {
    press('/');
    const input = document.activeElement;
    if (!(input instanceof HTMLInputElement)) return;
    highlight(input);
    for (const letter of value) {
      input.value += letter;
      input.dispatchEvent(new Event('input', { bubbles: true }));
      if (!quiet.matches) await pause(70);
    }
  }

  const rule = () => {
    if (demo.dataset.mode === 'rule') return;
    demo.dataset.mode = 'rule';
    hooks.refresh();
  };
  const proxyPage: Step = { keys: '2', text: t('打开「代理」'), run: () => press('2') };
  const proxyGroup = () => find('[data-px-profile]:not([hidden]) [data-group-name="PROXY"]');
  const nodes = () => [...proxyGroup().querySelectorAll<HTMLElement>('[data-node-option]')];
  const latency = (row: HTMLElement, field = 'ms') =>
    Number(row.querySelector<HTMLElement>('[data-px="delay"]')!.dataset[field]);
  let before: { name: string; ms: number };
  const control = (action: string) => proxyGroup().querySelector<HTMLButtonElement>('[data-px="' + action + '"]')!;
  const sortControl = () => control('sort').offsetWidth ? control('sort') : control('more');
  const fastest = () => nodes().filter(row => latency(row) > 0).sort((a, b) => latency(a) - latency(b))[0];
  const connection = () => find<HTMLButtonElement>('.conn-entry:not([hidden])');
  const shellSwitch = () => find<HTMLButtonElement>('[data-action="proxy"]');
  const testGroup: Step = {
    keys: 'Shift+T', text: t('点击闪电，测试整组延迟'), control: () => control('test'),
    target: '.px-grid:not([hidden])',
    async run() {
      const test = control('test');
      test.click();
      measuring = true;
      highlight(find('.px-grid:not([hidden])'));
      while (test.hasAttribute('aria-busy')) await pause(100);
      measuring = false;
    },
  };
  const tours: Record<Task, Tour> = {
    start: {
      prepare() {
        Object.assign(demo.dataset, { running: 'false', proxy: 'false', mode: 'rule' });
        hooks.refresh();
        hooks.resetProxies();
      },
      steps: () => [
        { keys: t('安装'), text: t('下载并安装 Mihomo'), target: '.sheet-body', hold: 2100, run() {
          press('1');
          showSheet(t('安装 Mihomo'), [
            [t('内核来源'), t('下载并安装 Mihomo')],
            [t('模拟数据'), t('仅演示操作，不下载任何文件')],
          ], [{ label: t('退出引导') }], true);
        } },
        { keys: '3', text: t('导入示例订阅'), target: '.sheet-body', hold: 2100, run() {
          dismissSheet();
          press('3');
          showSheet(t('导入订阅'), [
            [t('本地配置'), find('[data-subtitle]').textContent!],
            [t('校验结果'), t('已通过，自动选用第一份配置')],
          ], [{ label: t('退出引导') }], true);
        } },
        { keys: '1', text: t('回到概览，准备启动'), target: '[data-action="core"]', run() {
          dismissSheet();
          press('1');
        } },
        { keys: t('启动'), text: t('启动内核'), target: '.core-card', run: () => find('[data-action="core"]').click() },
        proxyPage, testGroup,
        { keys: '1', text: t('回到「代理设置」'), target: '.network', run: () => press('1') },
        { keys: t('开启'), text: t('开启当前终端的代理'), target: '.network-row', run: () => find('[data-action="proxy"]').click() },
      ],
      summary: () => t('订阅已导入，示例内核运行中，退出后启用终端代理'),
      next: 'nodes', guide: guideLink(lang, 'start', '安装内核'),
    },
    nodes: {
      prepare() {
        rule();
        hooks.resetProxies();
        // Start with a slow example. Use the completed test for the actual comparison.
        control('sort').textContent = '≡';
        const slow = nodes().sort((a, b) => latency(b, 'delay') - latency(a, 'delay'))[0];
        hooks.chooseProxy(slow.dataset.name!);
      },
      steps() {
        return [
          { ...proxyPage, text: t('打开「代理」，从高延迟节点开始') }, testGroup,
          { keys: 's × 2', text: t('按延迟排序'), control: sortControl, async run() {
            const sort = sortControl();
            sort.click();
            if (sort === control('more')) {
              const byLatency = [...terminal.querySelectorAll<HTMLButtonElement>('.sheet-actions button')]
                .find(button => button.textContent === t('按延迟排序'))!;
              highlight(byLatency);
              await pause(650);
              byLatency.click();
            } else {
              await pause(160);
              sort.click();
            }
          } },
          { keys: '↑ ↓', text: t('在代理节点中选择延迟最低的一个'), control: fastest, run() {
            const selected = nodes().find(row => row.classList.contains('active'))!;
            before = { name: selected.dataset.name!, ms: latency(selected) };
            fastest().querySelector<HTMLElement>('[data-px="choose"]')!.focus({ preventScroll: true });
          } },
          { keys: 'Enter', text: t('点击节点卡片选用'), control: fastest, run() {
            fastest().querySelector<HTMLButtonElement>('[data-px="choose"]')!.click();
          } },
          { keys: '1', text: t('查看当前节点'), target: '.group-info', run() {
            hooks.showSelection();
            press('1');
          } },
        ];
      },
      summary() {
        const after = latency(nodes().find(row => row.classList.contains('active'))!);
        return before.name + ' → ' + demo.dataset.node + ' · ' + before.ms + ' → ' + after + ' ms';
      },
      next: 'trace', guide: fromSetup
        ? guideLink(lang, 'start', '启动并选择节点')
        : guideLink(lang, 'shortcuts', '按延迟选择节点'),
    },
    trace: {
      prepare() {
        rule();
        hooks.resetConnections();
      },
      steps: () => [
        { keys: '4', text: t('打开「连接」'), run: () => press('4') },
        { keys: '/', text: t('搜索 github'), run: () => search('github') },
        { keys: 'Enter', text: t('定位到这条连接'), control: connection, run: () => press('Enter') },
        { keys: 'Enter', text: t('点击连接，查看规则和代理链'), control: connection, target: '.sheet-body',
          run: () => connection().click() },
      ],
      summary() {
        const row = connection();
        return row.dataset.matched + ' → ' + row.querySelector('[data-via]')!.textContent;
      },
      next: 'shell', guide: guideLink(lang, 'troubleshoot', '查看规则和代理链'),
    },
    profile: {
      steps() {
        const other = find<HTMLButtonElement>('[data-sub][aria-pressed="false"]');
        return [
          { keys: '3', text: t('打开「订阅」'), run: () => press('3') },
          { keys: demo.dataset.profile === '0' ? '→' : '←', text: t('选中另一份订阅'), control: () => other,
            run: () => other.focus({ preventScroll: true }) },
          { keys: 'm →×3 Enter', text: t('点击卡片切换订阅'), control: () => other,
            run: () => hooks.chooseProfile(other), hold: 1250 },
          { keys: '1', text: t('查看当前订阅'), target: '.quota-card', run: () => press('1') },
        ];
      },
      summary: () => t('已选用 ') + find('[data-subtitle]').textContent + ' · ' + t('%s 个节点', String(nodes().length)),
      next: 'nodes', guide: guideLink(lang, 'subscriptions', '选用更新和删除'),
    },
    shell: {
      prepare() {
        demo.dataset.proxy = 'false';
        hooks.refresh();
      },
      steps: () => [
        { keys: '1', text: t('打开「概览」'), run: () => press('1') },
        { keys: '↓ × 2', text: t('移到「代理设置」'), control: () => find('.network'),
          run: () => find('.network').closest<HTMLElement>('.ov-card')!.focus({ preventScroll: true }) },
        { keys: 'Enter → Enter', text: t('点击开关，退出后生效'), control: shellSwitch, target: '.network-row',
          run: () => shellSwitch().click(), hold: 1600 },
      ],
      summary: () => t('在 lazyclash 中按 q，按提示激活当前终端代理'),
      next: 'profile', guide: guideLink(lang, 'proxy', '当前终端'),
    },
  };

  function finishPlayback() {
    current = undefined;
    playbackFocus = undefined;
    progress?.cancel();
    progress = undefined;
    setPaused(false);
    pauseButton.hidden = true;
    caption.hidden = true;
    delete bar.dataset.playing;
    bar.style.removeProperty('--progress');
    const active = bar.querySelector('[aria-pressed="true"]');
    active?.removeAttribute('title');
    active?.removeAttribute('aria-label');
    buttonFor('start').hidden = true;
    for (const button of buttons) button.setAttribute('aria-pressed', 'false');
  }

  function stop() {
    current?.abort();
    if (measuring) {
      hooks.controlMeasurement('cancel');
      measuring = false;
    }
    if (bar.dataset.playing === 'start') dismissSheet();
    finishPlayback();
    highlight();
    result.hidden = true;
    delete bar.dataset.startProfile;
    bar.hidden = false;
  }

  // Keep deep links during playback and while reading the result. A manual
  // exit should not start the same tour again on reload or language change.
  function leaveTask() {
    stop();
    if (location.hash.startsWith('#demo/')) history.replaceState(history.state, '', '#demo');
  }

  function complete(tour: Tour) {
    finishPlayback();
    bar.hidden = true;
    result.hidden = false;
    find('.tour-result p span').textContent = tour.summary();
    const label = t('接着看「%s」', buttonFor(tour.next).textContent!);
    next.setAttribute('aria-label', label);
    next.querySelector('span')!.textContent = label;
    next.querySelector('.short-next')!.textContent = {
      nodes: t('测速'), trace: t('追踪连接'), profile: t('订阅'), shell: t('开启代理'), start: t('安装'),
    }[tour.next];
    guide.href = tour.guide;
    const goBack = fromSetup && tour === tours.nodes;
    guide.toggleAttribute('data-return', goBack);
    next.onclick = () => void play(tour.next);
    clearMessage();
    next.focus({ preventScroll: true });
  }

  async function play(id: Task, initial = false) {
    stop();
    delete bar.dataset.suggest;
    finishFold();
    toggle.setAttribute('aria-expanded', 'true');
    dismissSheet();
    clearMessage();
    const run = current = new AbortController();
    const tour = tours[id];
    const button = buttonFor(id);
    pauseButton.hidden = false;
    button.hidden = false;
    button.title = t('退出引导');
    button.setAttribute('aria-label', button.title + ' · ' + button.textContent);
    button.setAttribute('aria-pressed', 'true');
    bar.dataset.playing = id;
    if (id === 'profile') bar.dataset.startProfile = demo.dataset.profile;
    button.focus({ preventScroll: true });
    // Copying the address should replay this task without stacking a history
    // entry for every task in a chain.
    if (location.hash !== '#demo/' + id) history.replaceState(history.state, '', '#demo/' + id);
    if (demo.dataset.running === 'false' && id !== 'start') demo.dispatchEvent(new Event('toggle-core'));
    tour.prepare?.();
    const rect = terminal.getBoundingClientRect();
    const header = document.querySelector<HTMLElement>('.topbar')!;
    if (!terminal.closest('dialog') && (rect.top < header.getBoundingClientRect().bottom || rect.bottom > innerHeight)) {
      // Use the first caption's reading time for the scroll. The first
      // simulated key is delayed by 550 ms and is cancelled on user input.
      demo.scrollIntoView({ block: 'start', behavior: quiet.matches || initial ? 'instant' : 'smooth' });
    }
    const steps = tour.steps();
    try {
      for (const [index, step] of steps.entries()) {
        keys.textContent = step.keys;
        text.textContent = step.text;
        count.textContent = index + 1 + '/' + steps.length;
        progress?.cancel();
        if (!quiet.matches) {
          progress = meter.animate([index, index + 1].map(n => ({ transform: 'scaleX(' + n / steps.length + ')' })),
            { duration: 550 + (step.hold ?? 800), fill: 'forwards' });
        }
        highlight(step.control?.());
        bar.style.setProperty('--progress', String((index + 1) / steps.length));
        caption.hidden = false;
        await pause(550);
        await step.run();
        run.signal.throwIfAborted();
        const target = step.target ? find(step.target) : step.control?.();
        highlight(target || terminal.querySelector<HTMLElement>('.console :focus') || playbackFocus);
        await pause(step.hold ?? 800);
      }
      complete(tour);
    } catch (error) {
      if (run.signal.aborted) return;
      stop();
      throw error;
    }
  }

  for (const button of buttons) button.addEventListener('click', () => {
    if (current) {
      leaveTask();
      dismissSheet();
      if (button.hidden) buttonFor('nodes').focus({ preventScroll: true });
    }
    else void play(button.dataset.tour as Task);
  });
  find('[data-dismiss]').addEventListener('click', () => {
    leaveTask();
    dismissSheet();
    buttonFor('nodes').focus({ preventScroll: true });
  });
  const reset = find('#reset-demo');
  reset.addEventListener('click', () => {
    if (!quiet.matches) {
      const icon = reset.querySelector('svg')!;
      icon.getAnimations().forEach(animation => animation.cancel());
      icon.animate({ rotate: ['0deg', '-360deg'] }, { duration: 360, easing: 'ease-out' });
    }
    leaveTask();
    hooks.resetDemo();
  });

  // Freeze the clock on contact. Folding the toolbar or dismissing a sheet
  // before the browser resolves the click can send a tap to the row above.
  const utilities = '#expand, #reset-demo, [data-tour-pause], #toggle-traffic, .topbar .theme-toggle, [data-sky-toggle], [data-site-language]';
  const controls = 'button, a, input, select, textarea, [role="button"]';
  terminal.addEventListener('pointerdown', event => {
    const target = event.target;
    if (!current || !event.isTrusted || !event.isPrimary || !(target instanceof Element)) return;
    if (target.closest('.console, .touch-nav') && !target.closest(utilities)) setPaused(true);
  }, true);

  function takeOver(event: Event) {
    if (!event.isTrusted) return;
    if (event.type !== 'wheel') delete bar.dataset.suggest;
    if (!current && result.hidden) return;
    const target = event.target;
    if (!(target instanceof Element)) return;
    if (event.type === 'wheel') {
      if (current && !paused) leaveTask();
      return;
    }
    if (paused && event instanceof KeyboardEvent && ['PageUp', 'PageDown'].includes(event.key)) return;
    if (event instanceof KeyboardEvent && (event.metaKey || event.altKey ||
      (event.ctrlKey && event.key !== 't') || ['Control', 'Meta', 'Shift', 'Alt', 'AltGraph'].includes(event.key))) return;
    if (current && event instanceof KeyboardEvent && event.key === 'Escape' &&
      target.closest('[data-tour-pause], [data-tour]')) {
      event.preventDefault();
      leaveTask();
      dismissSheet();
      buttonFor('nodes').focus({ preventScroll: true });
      return;
    }
    // Window controls only change the viewport, not the task or its next key.
    if (target.closest(utilities) &&
      (!(event instanceof KeyboardEvent) || ['Enter', ' ', 'Escape'].includes(event.key))) return;
    if (current && event instanceof KeyboardEvent && event.key === 'Tab' && target.closest('.console')) {
      event.preventDefault();
      pauseButton.focus({ preventScroll: true });
      return;
    }
    if (current && event instanceof KeyboardEvent && event.key === 'Tab' && target.closest('.window-bar')) return;
    // Reading or copying a finished result should not dismiss it.
    if (!demo.contains(target) && (!current || (paused && !target.closest('a[href]')))) return;
    if (event.type === 'click' && !target.closest(controls) && !target.matches('.demo-overlay')) return;
    if (!current && event instanceof KeyboardEvent && event.key === 'Tab') return;
    if (target.closest('.tour-result')) {
      if (!(event instanceof KeyboardEvent) || ['Enter', ' ', 'Tab'].includes(event.key)) return;
      dismissSheet();
      if (event.key === 'Escape') {
        event.preventDefault();
        leaveTask();
        buttonFor('nodes').focus({ preventScroll: true });
        return;
      }
    }
    if (target.closest('[data-tour], .tour-toggle') && (event.type === 'click' ||
      (event instanceof KeyboardEvent && ['Enter', ' '].includes(event.key)))) return;
    // Let the real button (or its shortcut) cancel the running measurement
    // once. Cancelling here as well would turn that click into a new test.
    const activate = event.type === 'click' || (event instanceof KeyboardEvent && ['Enter', ' '].includes(event.key));
    if (measuring && ((activate && target.closest('[data-px="test"][aria-busy], .hint [data-key="T"]')) ||
      (event instanceof KeyboardEvent && event.key.toUpperCase() === 'T' && !event.ctrlKey && (event.shiftKey || event.key === 'T')))) {
      measuring = false;
    }
    leaveTask();
  }
  document.addEventListener('click', takeOver, true);
  document.addEventListener('keydown', takeOver, true);
  document.addEventListener('wheel', takeOver, { capture: true, passive: true });
  document.addEventListener('focusin', event => {
    if (!current || !(event.target instanceof HTMLElement)) return;
    if (event.target.closest('#toggle-traffic, .topbar .theme-toggle, [data-sky-toggle], [data-site-language]')) return;
    if (!demo.contains(event.target) && !paused) leaveTask();
    else if (event.target.closest('.console')) playbackFocus = event.target;
  });
  document.addEventListener('visibilitychange', () => { if (document.hidden && current) setPaused(true); });
  window.addEventListener('pagehide', stop);

  toggle.addEventListener('click', () => {
    leaveTask();
    showTasks(toggle.getAttribute('aria-expanded') !== 'true');
  });

  function startManualDemo(event: MouseEvent) {
    if (terminal.closest('dialog[open]')) event.preventDefault();
    stop();
    dismissSheet();
    revealTasks();
    bar.dataset.suggest = 'nodes';
    window.clearTimeout(suggestionTimer);
    suggestionTimer = window.setTimeout(() => delete bar.dataset.suggest, 3200);
    if (!find('.touch-nav').offsetWidth) {
      notify(t('点击操作或选择演示任务，按 1–7 切页，按 ? 查看快捷键'), 4500);
    }
  }
  find('.demo-title').addEventListener('click', startManualDemo);
  document.querySelector<HTMLAnchorElement>('.hero [href="#demo"]')!.addEventListener('click', startManualDemo);

  function followLink(initial = false) {
    const hash = location.hash;
    if (hash === '#demo' || hash.startsWith('#demo/')) {
      demo.classList.add('interactive');
      revealTasks();
    }
    const button = buttons.find(item => hash === '#demo/' + item.dataset.tour);
    if (button) void play(button.dataset.tour as Task, initial);
    else if (/^#demo\/[1-7]$/.test(hash)) {
      stop();
      dismissSheet();
      demo.scrollIntoView({ block: 'nearest', behavior: 'instant' });
      press(hash.slice(-1));
    } else stop();
  }
  window.addEventListener('hashchange', () => followLink());
  document.querySelector('.walkthrough')?.addEventListener('click', () => {
    if (location.hash === '#demo/start') void play('start');
  });
  followLink(true);
  // Moving the terminal into/out of a modal drops DOM focus. Keep the same
  // input or menu item for the remaining simulated keystrokes.
  return () => current && playbackFocus;
}
