const bar = document.querySelector<HTMLElement>('.topbar')!;
const shortcut = bar.querySelector<HTMLAnchorElement>('.nav-cat')!;
const mascot = document.querySelector<HTMLElement>('.hero .mascot')!;
const flight = mascot.querySelector<HTMLElement>('.flight')!;
const wordmark = mascot.closest<HTMLElement>('.sleepcat')!;
const icon = shortcut.querySelector('img')!;
const demo = document.querySelector<HTMLElement>('#demo')!;
const lake = document.querySelector<HTMLElement>('.lakebed')!;
const quiet = matchMedia('(prefers-reduced-motion: reduce)');

function smoothstep(value: number) {
  const t = Math.max(0, Math.min(1, value));
  return t * t * (3 - 2 * t);
}

let canLand = false;
let lastY = window.scrollY;
let lastMove = performance.now();
let velocity = 0;
const fullBounceSpeed = 1.6; // CSS pixels per millisecond
let relax: number;
let returning = false;

// Include the frame that crosses either endpoint. Smooth over the last few
// frames so a short final step at scrollY = 0 doesn't erase a fast swipe.
function sampleSpeed(y: number) {
  const now = performance.now();
  const elapsed = now - lastMove;
  const speed = (y - lastY) / Math.max(8, Math.min(50, elapsed));
  lastMove = now;
  const sample = Math.max(-fullBounceSpeed, Math.min(fullBounceSpeed, speed));
  if (elapsed > 120 || velocity * sample <= 0) velocity = sample;
  else velocity += (sample - velocity) * (1 - Math.exp(-elapsed / 55));
  return speed;
}

// Freeze both height and timing at contact, even if the page keeps scrolling.
function setBounce(cat: HTMLElement) {
  const speed = smoothstep(Math.abs(velocity) / fullBounceSpeed);
  cat.style.setProperty('--bounce', String(.6 + .75 * speed));
  cat.style.setProperty('--landing-time', `${Math.round(780 - 300 * speed)}ms`);
}

// Keep the path locked to the scroll position. Only the pose carries momentum.
function glide(rate: number, progress: number) {
  const speed = Math.max(-1, Math.min(1, rate * 4));
  mascot.style.setProperty('--drift', String(speed * (1 - smoothstep((progress - .55) / .4))));
  window.clearTimeout(relax);
  relax = window.setTimeout(() => mascot.style.removeProperty('--drift'), 100);
}

function moveCat(cat: DOMRect, y: number, height: number, p: number) {
  const rate = y !== lastY && !quiet.matches ? sampleSpeed(y) : 0;
  // Both endpoints stay in layout. Measure the original pose even on reversal.
  const docked = cat.bottom <= height;
  const moving = !quiet.matches && !docked && y > 0;
  if (moving) {
    const distance = y + cat.bottom - height;
    const target = shortcut.getBoundingClientRect();
    // Travel sideways first, then turn up into the space cleared by the links.
    const across = smoothstep(p / .9);
    const dx = (target.left + target.width / 2 - cat.left - cat.width / 2) * across;
    // Scrolling already lifts the anchor. Limit the arc to clear the headline on tall screens.
    const arc = Math.min(cat.height, distance * .4) * p * (1 - p);
    const dy = (cat.height - height) / 2 * p + arc;
    const scale = 1 - (1 - icon.width / cat.width) * across;
    flight.style.transform = `translate(${dx}px, ${dy}px) scale(${scale})`;
    if (rate) glide(rate, p);
    if (mascot.dataset.glide !== 'move') mascot.dataset.glide = 'move';
    if (p >= .25) returning = true;
    wordmark.style.setProperty('--doze', String(returning ? 0 : 1 - smoothstep(p / .25)));
    bar.style.setProperty('--handoff', String(smoothstep((p - .45) / .4)));
  } else if (flight.style.transform) {
    flight.style.removeProperty('transform');
    delete mascot.dataset.glide;
    window.clearTimeout(relax);
    mascot.style.removeProperty('--drift');
    wordmark.style.removeProperty('--doze');
    bar.style.removeProperty('--handoff');
  }
  if (quiet.matches) {
    velocity = 0;
    returning = false;
    delete mascot.dataset.glide;
  } else if (docked) {
    returning = true;
  } else if (y === 0 && returning) {
    setBounce(wordmark);
    mascot.dataset.glide = 'rest';
    returning = false;
  }
  lastY = y;
  // A few pixels of scroll jitter at the threshold shouldn't replay the hop.
  if (!docked || quiet.matches) delete shortcut.dataset.land;
  if (quiet.matches) canLand = false;
  else if (cat.bottom - height > cat.height / 2) canLand = true;
  if (mascot.inert === docked) return;
  shortcut.inert = !docked;
  mascot.inert = docked;
  if (docked) {
    if (canLand && previous < y) {
      setBounce(shortcut);
      shortcut.dataset.land = '';
    }
    canLand = false;
  }
}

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
  const shore = lake.getBoundingClientRect();
  const atEnd = shore.bottom <= window.innerHeight + 1;
  // On a direct task link the demo can already be at its 12px inset
  // before the first scroll event. Keep the toolbar clear in that case too.
  const top = demo.getBoundingClientRect().top;
  const overToolbar = top >= 0 && top < height;
  toolbarAtTop = top >= 0 && top <= height + 16;

  // The glass reaches full strength exactly as the cat docks, at any height.
  const progress = Math.min(1, y / Math.max(1, y + cat.bottom - height));
  moveCat(cat, y, height, progress);
  const glass = quiet.matches ? Number(y > 0) : smoothstep(progress);
  const sky = Math.max(0, Math.min(1, (innerHeight - shore.top) / shore.height));
  bar.style.setProperty('--glass', String(glass));
  bar.style.setProperty('--lake-tint', String(.16 * (quiet.matches ? Number(sky > 0) : sky)));
  bar.toggleAttribute('data-lake', shore.top < window.innerHeight);
  const keepBar = quiet.matches ? y <= height : cat.bottom > 0;
  if (keepBar || atEnd || overToolbar || y - previous >= 12 || previous - y >= height - 12) {
    bar.toggleAttribute('data-away', !keepBar && !atEnd && (overToolbar || y > previous));
    if (!overToolbar || y > previous) previous = y;
  }
}

shortcut.addEventListener('pointerenter', event => {
  if (event.pointerType === 'mouse' && !quiet.matches) shortcut.dataset.flick = '';
});
function finishGesture(event: AnimationEvent) {
  if (event.pseudoElement === '::before') delete shortcut.dataset.flick;
  if (event.pseudoElement === '::after') delete shortcut.dataset.land;
}
shortcut.addEventListener('animationend', finishGesture);
shortcut.addEventListener('animationcancel', finishGesture);

syncNavigation();
window.addEventListener('scroll', syncNavigation, { passive: true });
window.addEventListener('pageshow', syncNavigation);
window.addEventListener('resize', syncNavigation);
quiet.addEventListener('change', syncNavigation);
new ResizeObserver(syncNavigation).observe(document.body);
