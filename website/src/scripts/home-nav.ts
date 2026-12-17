const bar = document.querySelector<HTMLElement>('.topbar')!;
const shortcut = bar.querySelector<HTMLAnchorElement>('.nav-cat')!;
const mascot = document.querySelector<HTMLElement>('.hero .mascot')!;
const demo = document.querySelector<HTMLElement>('#demo')!;
const lake = document.querySelector<HTMLElement>('.lakebed')!;
const quiet = matchMedia('(prefers-reduced-motion: reduce)');
const nativeHandoff = CSS.supports('(timeline-scope: --hero-cat) and (animation-range: exit 0% exit 100%)');

// Ignore finger jitter. On the way back, let the terminal toolbar move
// down from its 12px inset before bringing the navigation over it.
let previous = window.scrollY;
let width = window.innerWidth;
let toolbarAtTop = false;
function syncNavigation() {
  if (width !== innerWidth) {
    width = innerWidth;
    // WebKit can retain the old page offset when the hero changes height
    // on rotation. Only re-anchor if the visitor was watching at the top.
    if (toolbarAtTop && !demo.querySelector('dialog[open]') &&
        demo.querySelector('.tours[data-playing], .tour-result:not([hidden])')) {
      demo.scrollIntoView({ block: 'start', behavior: 'instant' });
    }
  }
  const y = Math.max(0, window.scrollY);
  const height = bar.offsetHeight;
  const cat = mascot.getBoundingClientRect();
  const hidden = quiet.matches ? cat.bottom > height : cat.top >= height;
  const shore = lake.getBoundingClientRect();
  const atEnd = shore.bottom <= window.innerHeight + 1;
  // On a direct task link the demo can already be at its 12px inset
  // before the first scroll event. Keep the toolbar clear in that case too.
  const top = demo.getBoundingClientRect().top;
  const overToolbar = top >= 0 && top < height;
  toolbarAtTop = top >= 0 && top <= height + 16;

  // Older engines use the same exit range as the CSS view timeline.
  if (!nativeHandoff) {
    if (!hidden && cat.bottom > height) bar.style.setProperty('--handoff', String((height - cat.top) / cat.height));
    else bar.style.removeProperty('--handoff');
  }
  if (shortcut.inert !== hidden) shortcut.inert = hidden;
  // Let the glass settle as the hero scrolls away, then pick up the
  // colour of the lake in proportion to how much sky is actually visible.
  const glass = quiet.matches ? Number(y > height) : Math.min(1, y / (height * 2));
  const sky = Math.max(0, Math.min(1, (innerHeight - shore.top) / shore.height));
  bar.style.setProperty('--density', (96 - 10 * glass) + '%');
  bar.style.setProperty('--blur', (6 + 8 * glass) + 'px');
  bar.style.setProperty('--lake-tint', String(.16 * (quiet.matches ? Number(sky > 0) : sky)));
  bar.toggleAttribute('data-lake', shore.top < window.innerHeight);
  if (y <= height || atEnd || overToolbar || y - previous >= 12 || previous - y >= height - 12) {
    bar.toggleAttribute('data-away', y > height && !atEnd && (overToolbar || y > previous));
    if (!overToolbar || y > previous) previous = y;
  }
}

shortcut.addEventListener('pointerenter', event => {
  if (event.pointerType === 'mouse' && !quiet.matches) shortcut.dataset.flick = '';
});
function finishFlick() { delete shortcut.dataset.flick; }
shortcut.addEventListener('animationend', finishFlick);
shortcut.addEventListener('animationcancel', finishFlick);

syncNavigation();
window.addEventListener('scroll', syncNavigation, { passive: true });
window.addEventListener('pageshow', syncNavigation);
window.addEventListener('resize', syncNavigation);
quiet.addEventListener('change', syncNavigation);
new ResizeObserver(syncNavigation).observe(document.body);
