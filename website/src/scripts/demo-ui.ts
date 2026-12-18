import { t } from '../i18n/client';
import { firstLake } from './first-lake';
// Shared by the seven panes of the single, local-only terminal preview.
export const demo = document.querySelector<HTMLElement>('#demo')!;
export const terminal = demo.querySelector<HTMLElement>('.terminal')!;
const overlay = demo.querySelector<HTMLElement>('.demo-overlay')!;
const showLake = firstLake(overlay);
const message = demo.querySelector<HTMLElement>('.demo-message')!;
const workspace = demo.querySelector<HTMLElement>('.workspace')!;
const shortcuts = demo.querySelector<HTMLElement>('.shortcut-bar')!;
const touchNav = demo.querySelector<HTMLElement>('.touch-nav')!;
// Sheets cover the console. Playback, results and window controls stay reachable.
const covered = [workspace, shortcuts, touchNav, ...demo.querySelectorAll<HTMLElement>('.tools [data-action=help]')];
let returnTo: HTMLElement | null;
let timer: number;

export function notify(text: string, duration = 2200) {
  window.clearTimeout(timer);
  message.textContent = text;
  message.hidden = false;
  timer = window.setTimeout(() => { message.hidden = true; }, duration);
}

export function clearMessage() {
  window.clearTimeout(timer);
  message.hidden = true;
}

export type SheetBody = string | [label: string, value: string, emphasize?: boolean][];
type Action = { label: string; key?: string; run?: () => void; danger?: boolean };

function closeSheet() {
  if (overlay.hidden) return;
  overlay.hidden = true;
  showLake(false);
  covered.forEach(element => { element.inert = false; });
  if (returnTo?.matches('[aria-haspopup=dialog][aria-expanded]')) returnTo.ariaExpanded = 'false';
  returnTo?.focus({ preventScroll: true });
}

export function showSheet(title: string, body: SheetBody, actions: Action[] = [{ label: t('返回') }], onboarding = false) {
  if (overlay.hidden) {
    returnTo = document.activeElement as HTMLElement;
    if (returnTo?.matches('[aria-haspopup=dialog][aria-expanded]')) returnTo.ariaExpanded = 'true';
  }
  message.hidden = true;
  overlay.querySelector('#sheet-title')!.textContent = title;
  const content = overlay.querySelector('.sheet-body')!;
  if (typeof body === 'string') content.textContent = body;
  else {
    const list = document.createElement('dl');
    for (const [label, value, emphasize] of body) {
      const term = document.createElement('dt');
      const definition = document.createElement('dd');
      term.textContent = label;
      definition.textContent = value;
      if (emphasize) {
        term.dataset.emphasis = '';
        definition.dataset.emphasis = '';
      }
      list.append(term, definition);
    }
    content.replaceChildren(list);
  }
  const buttons = actions.map(action => {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = action.label;
    button.setAttribute('aria-label', action.label);
    if (action.key) button.dataset.key = action.key;
    if (action.danger) button.dataset.danger = '';
    button.addEventListener('click', () => {
      closeSheet();
      action.run?.();
    });
    return button;
  });
  overlay.querySelector('.sheet-actions')!.replaceChildren(...buttons);
  overlay.hidden = false;
  showLake(onboarding);
  const sheet = overlay.querySelector<HTMLElement>('.sheet')!;
  (onboarding ? sheet : buttons[0]).focus({ preventScroll: true });
  covered.forEach(element => { element.inert = true; });
  content.scrollTop = 0;
  if (!onboarding) sheet.scrollIntoView({ block: 'nearest' });
}

export function dismissSheet() {
  if (!overlay.hidden) closeSheet();
}

overlay.addEventListener('click', event => { if (event.target === overlay) closeSheet(); });
overlay.addEventListener('keydown', event => {
  event.stopPropagation();
  if (event.defaultPrevented) return;
  const { key } = event;
  const shortcut = [...overlay.querySelectorAll<HTMLButtonElement>('button[data-key]')].find(button => button.dataset.key === key.toLowerCase());
  if (shortcut && !event.ctrlKey && !event.metaKey && !event.altKey) {
    event.preventDefault();
    if (!event.repeat) shortcut.click();
    return;
  }
  if (key === 'Escape') {
    event.preventDefault();
    closeSheet();
    return;
  }
  if (key === 'ArrowUp' || key === 'ArrowDown') {
    event.preventDefault();
    overlay.querySelector('.sheet-body')!.scrollTop += key === 'ArrowUp' ? -32 : 32;
    return;
  }
  const direction = key === 'Tab' ? (event.shiftKey ? -1 : 1) :
    key === 'ArrowLeft' ? -1 : key === 'ArrowRight' ? 1 : 0;
  if (!direction) return;
  event.preventDefault();
  const buttons = [...overlay.querySelectorAll('button')];
  const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
  buttons[(index + direction + buttons.length) % buttons.length].focus();
});

demo.addEventListener('demo-message', event => notify((event as CustomEvent<string>).detail));
demo.addEventListener('demo-sheet', event => {
  const { title, body } = (event as CustomEvent<{ title: string; body: SheetBody }>).detail;
  showSheet(title, body);
});
