import { t } from '../i18n/client';
import type { initProxies } from './demo-proxies';

// Keep focus in the combobox. Only a click or Enter commits the highlighted option.
export function initMemberPicker(trigger: HTMLButtonElement, popup: HTMLElement,
  proxies: Pick<ReturnType<typeof initProxies>, 'options' | 'choose'>) {
  const input = popup.querySelector('input')!;
  const list = popup.querySelector<HTMLElement>('[role=listbox]')!;
  const empty = popup.querySelector<HTMLElement>('[role=status]')!;
  let group = '';
  let active = -1;
  let results: ReturnType<typeof proxies.options> = [];
  const opened = () => popup.matches(':popover-open');
  function close() {
    if (opened()) popup.hidePopover();
  }
  function position() {
    if (!opened()) return;
    const anchor = trigger.getBoundingClientRect();
    if (!anchor.width || anchor.bottom < 0 || anchor.top >= innerHeight) return close();
    const below = innerHeight - anchor.bottom;
    // Choose a side for the full list. A short query must not flip a menu under the pointer.
    const above = below < 288 && anchor.top > below;
    popup.style.maxHeight = Math.max(72, (above ? anchor.top : below) - 10) + 'px';
    const x = anchor.left + (anchor.width - popup.offsetWidth) / 2;
    popup.style.left = Math.max(8, Math.min(x, innerWidth - popup.offsetWidth - 8)) + 'px';
    popup.style.top = (above ? anchor.top - popup.offsetHeight - 2 : anchor.bottom + 2) + 'px';
  }
  function highlight(index: number) {
    list.children[active]?.classList.remove('active');
    active = Math.min(results.length - 1, Math.max(0, index));
    const row = list.children[active] as HTMLElement | undefined;
    if (!row) return input.removeAttribute('aria-activedescendant');
    input.setAttribute('aria-activedescendant', row.id);
    row.classList.add('active');
    if (row.offsetTop < list.offsetTop + list.scrollTop) list.scrollTop = row.offsetTop - list.offsetTop;
    else if (row.offsetTop + row.offsetHeight > list.offsetTop + list.scrollTop + list.clientHeight)
      list.scrollTop = row.offsetTop + row.offsetHeight - list.offsetTop - list.clientHeight;
  }
  function choose(index: number) {
    const item = results[index];
    if (!item || trigger.dataset.group !== group) return;
    close();
    trigger.focus({ preventScroll: true });
    if (!item.current) proxies.choose(group, item.name);
  }
  function filter() {
    const query = input.value.toLowerCase().trim();
    results = proxies.options(group).filter(item => item.name.toLowerCase().includes(query));
    empty.hidden = results.length > 0;
    empty.textContent = empty.hidden ? '' : t('未找到匹配的节点');
    list.replaceChildren(...results.map((item, i) => {
      const row = document.createElement('div');
      row.id = 'route-option-' + i;
      row.setAttribute('role', 'option');
      row.setAttribute('aria-selected', String(item.current));
      row.setAttribute('aria-label', item.name);
      const delay = document.createElement('small');
      delay.textContent = item.ms ? item.ms + 'ms' : '';
      row.append(item.name, delay);
      row.addEventListener('click', () => choose(i));
      return row;
    }));
    position();
    highlight(results.findIndex(item => item.current));
  }
  popup.addEventListener('toggle', () => {
    if (opened()) {
      group = trigger.dataset.group!;
      input.value = '';
      filter();
      input.focus({ preventScroll: true });
      window.addEventListener('resize', position);
      window.addEventListener('scroll', position, true);
    } else {
      empty.textContent = '';
      window.removeEventListener('resize', position);
      window.removeEventListener('scroll', position, true);
    }
  });
  input.addEventListener('input', filter);
  input.addEventListener('keydown', event => {
    event.stopPropagation();
    if (event.isComposing) return;
    switch (event.key) {
      case 'Enter': if (!event.repeat) choose(active); break;
      case 'ArrowDown': highlight(active + 1); break;
      case 'ArrowUp': highlight(active - 1); break;
      case 'Escape': close(); trigger.focus({ preventScroll: true }); break;
      case 'Tab': close(); trigger.focus({ preventScroll: true }); return;
      default: return;
    }
    event.preventDefault();
  });
  return { close };
}
