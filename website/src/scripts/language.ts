import { saveLanguageState } from './language-state';
import { sections } from '../i18n/locale';

const links = document.querySelectorAll<HTMLAnchorElement>('[data-site-language]');
const landmarks = [...document.querySelectorAll<HTMLElement>(
  '#demo, #features, #install, #lake, .sl-markdown-content :is(h2, h3)[id]',
)];
const readingKey = 'lazyclash-language-position';

// Keep the requested URL. Offer Chinese in the existing navigation control.
const chinese = document.querySelector<HTMLElement>('.home [data-site-language="zh-CN"]');
if (chinese) {
  try {
    const choice = localStorage.getItem('lazyclash-language');
    const firstVisit = !choice && !localStorage.getItem('lazyclash-language-hint');
    if (choice === 'zh-CN' || (firstVisit && /^zh(-|$)/i.test(navigator.language))) {
      chinese.dataset.suggested = '';
      if (firstVisit) localStorage.setItem('lazyclash-language-hint', 'shown');
    }
  } catch { /* The language link always works without storage. */ }
}

function fragment() {
  try { return decodeURIComponent(location.hash.slice(1)); } catch { return ''; }
}

// A tour may replace the fragment without firing hashchange. Keep the task
// while it's on screen, but don't replay it after the reader has moved on.
function currentSection() {
  const hash = fragment();
  const line = Math.min(innerHeight / 4, 180);
  const linked = document.getElementById(hash);
  // A heading near the end of a short page cannot always reach the top.
  if (linked && scrollY + innerHeight >= document.documentElement.scrollHeight - 1) {
    const top = linked.getBoundingClientRect().top;
    if (top >= 0 && top < innerHeight) return hash;
  }
  const section = landmarks.filter(el => el.getBoundingClientRect().top <= line).at(-1);
  if (section?.id === 'demo' && hash.startsWith('demo/')) {
    if (/^demo\/[1-7]$/.test(hash)) return 'demo';
    return hash;
  }
  return section?.id ?? '';
}

function sync(hash = fragment()) {
  const pair = Object.entries(sections).find(([zh, en]) => hash === zh || hash === en);
  for (const link of links) {
    link.hash = pair ? pair[link.dataset.siteLanguage === 'en' ? 1 : 0] : hash;
  }
}

// Translated paragraphs wrap differently. Remember the fraction read
// between two headings rather than copying the source page's scrollY.
function span(section: HTMLElement) {
  const next = landmarks[landmarks.indexOf(section) + 1];
  return (next?.getBoundingClientRect().top ?? document.body.getBoundingClientRect().bottom)
    - section.getBoundingClientRect().top;
}

sync();
window.addEventListener('hashchange', () => sync());
for (const link of links) {
  const update = () => sync(currentSection());
  link.addEventListener('focus', update);
  link.addEventListener('pointerdown', update);
  link.addEventListener('click', event => {
    const id = currentSection();
    sync(id);
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    saveLanguageState(link.href);
    const section = document.getElementById(id);
    if (!section || !landmarks.includes(section) || id === 'demo') return;
    const progress = -section.getBoundingClientRect().top / span(section);
    if (progress <= 0 || progress >= 1) return;
    try {
      sessionStorage.setItem(readingKey, JSON.stringify({ href: link.href, progress, time: Date.now() }));
    } catch { /* The translated fragment still works without storage. */ }
  });
}

window.addEventListener('pageshow', async event => {
  sync();
  if (event.persisted) return;
  try {
    const raw = sessionStorage.getItem(readingKey);
    if (!raw) return;
    sessionStorage.removeItem(readingKey);
    const { href, progress, time } = JSON.parse(raw);
    const section = landmarks.find(el => el.id === fragment());
    if (!section || href !== location.href || Date.now() - time >= 15000 || !(progress > 0 && progress < 1)) return;
    // Wait for text reflow and WebKit's native fragment jump before measuring.
    await document.fonts.ready;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    if (href !== location.href) return;
    window.scrollBy({ top: section.getBoundingClientRect().top + progress * span(section), behavior: 'instant' });
  } catch { /* Private browsing may disable session storage. */ }
});
