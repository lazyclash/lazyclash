// Keep the terminal's integer pixel grid. Only the browser interpolates
// between its poses, so a faster display doesn't speed up the landscape.
import {
  lake, lakeColors, mix, regions, render, skyColor, starlight, steps, valid, type Options, type Region,
} from './sleepcat';
import { pixelLayer, raster } from './lake-pixels';

const root = document.documentElement;
const shore = document.querySelector<HTMLElement>('.shore')!;
const sky = shore.querySelector<HTMLCanvasElement>('.starlight')!;
const landscape = shore.querySelector<HTMLElement>('.land')!;
const land = landscape.querySelector('canvas')!;
const toggle = shore.querySelector<HTMLButtonElement>('[data-sky-toggle]')!;
const catButton = shore.querySelector<HTMLButtonElement>('[data-pet]')!;
const bar = document.querySelector<HTMLElement>('.topbar')!;
const theme = bar.querySelector<HTMLButtonElement>('.theme-toggle')!;
const water = shore.querySelector<HTMLElement>('.water')!;
const pool = water.querySelector<HTMLCanvasElement>('canvas')!;
const floor = shore.closest<HTMLElement>('.lakebed')!;
const quiet = window.matchMedia('(prefers-reduced-motion: reduce)');

function layer(canvas: HTMLCanvasElement) {
  const pixels = pixelLayer(canvas);
  function resize(width: number, height: number) {
    pixels.resize(width, height);
    canvas.style.width = width * unit + 'px';
    canvas.style.height = height * unit + 'px';
    canvas.style.left = Math.round((shore.clientWidth - width * unit) / 2) + 'px';
  }
  return { resize, paint: pixels.paint };
}

const stars = layer(sky), hills = layer(land), reflection = layer(pool);
let unit = 4, width = 0, waterRows = 0;
let visible = false;
let elapsed = 0;
let petStart = -Infinity;
const duskDuration = 1125; // Nine 125ms intervals in the original transition.
const petDuration = 1000;
let target = root.dataset.theme === 'light' ? 10 : 0;
let daylight = target;
let paintedLight = -1;
let constellation: Uint32Array;
let points: number[] = [];
let animation = 0;
let previous = 0;
let nextPaint = 0;

// At rest, reuse the two neighbouring keyframes across all the intermediate
// refreshes. At dusk the orb moves independently of the palette steps.
function keyframe(frame: number, pet: number, level: number, waterFrame = frame) {
  const options: Options = { width, height: 24, frame, pet, light: level > 0, transition: level % 10 };
  // Ease the disc independently of the colour ramp, in both directions.
  const orb = 5 - 5 * Math.cos(Math.PI * daylight / 10);
  return {
    frame, waterFrame, pet, level,
    land: raster(render(options, orb)),
    water: raster(lake({ ...options, frame: waterFrame }, waterRows, true)),
    options,
  };
}
type Frame = ReturnType<typeof keyframe>;
let first: Frame | undefined;
let second: Frame | undefined;

function sample(frame: number, pet: number, level: number, waterFrame = frame) {
  for (const cached of [first, second]) {
    if (cached?.frame === frame && cached.pet === pet && cached.level === level && cached.waterFrame === waterFrame) return cached;
  }
  return keyframe(frame, pet, level, waterFrame);
}

function twinkle() {
  const opacity = Math.min(1, Math.max(0, (6 - daylight) / 3));
  if (sky.hidden !== (opacity === 0)) sky.hidden = opacity === 0;
  if (!opacity) return;
  // Only touch the sparse, lit pixels in the transparent band above the hills.
  for (const i of points) {
    const pulse = quiet.matches ? 1 : .78 + .22 * Math.sin(elapsed / (550 + i % 620) + i);
    constellation[i] = (constellation[i] & 0xffffff) | (Math.round(255 * pulse * opacity) << 24);
  }
  stars.paint(constellation);
}

// Draw one broken ring directly on the pixel grid of the reflection.
function ripple(t: number) {
  const ctx = pool.getContext('2d')!;
  const radius = 3 + 25 * (1 - (1 - t) ** 2);
  ctx.fillStyle = `rgba(200, 244, 255, ${.45 * Math.sin(Math.PI * t)})`;
  for (let x = 0; x < radius; x++) {
    if (x % 9 === 5) continue;
    const dy = Math.round(.12 * Math.sqrt(radius ** 2 - x ** 2));
    for (const side of [-1, 1]) {
      ctx.fillRect(width / 2 + x, 4 + side * dy, 1, 1);
      ctx.fillRect(width / 2 - x - 1, 4 + side * dy, 1, 1);
    }
  }
}

function draw() {
  if (!width) return;
  const frame = Math.floor(elapsed / 250);
  const gesture = (elapsed - petStart) * 8 / petDuration;
  const pet = gesture < 8 ? Math.floor(gesture) + 1 : 0;
  const level = Math.floor(daylight);
  const dusk = daylight !== target;
  const day = daylight >= 6;
  twinkle();

  const wave = elapsed / 250 - frame;
  let a: Frame, b: Frame;
  if (dusk) {
    first = second = undefined;
    a = keyframe(frame, pet, level);
    b = daylight === level ? a : keyframe(frame, pet, level + 1);
  } else {
    a = sample(frame, pet, level);
    // During a pet, animate the cat twice as fast without replaying the
    // meteor or advancing the ripples twice in the same quarter second.
    if (quiet.matches) b = a;
    else if (pet) b = sample(frame, (pet + 1) % 9, level, frame + 1);
    else b = sample(frame + 1, 0, level);
    first = a;
    second = b;
  }
  const fraction = dusk ? daylight - level : wave;
  hills.paint(a.land, b.land, pet && !dusk ? gesture % 1 : fraction);
  reflection.paint(a.water, b.water, fraction);
  if (pet && !quiet.matches) ripple(gesture / 8);

  if (paintedLight === daylight) return;
  paintedLight = daylight;
  toggle.toggleAttribute('data-moving', dusk);
  const amount = (daylight - level) * steps;
  const tint = mix(skyColor(a.options, 8), skyColor(b.options, 8), amount);
  const from = lakeColors(a.options).water, to = lakeColors(b.options).water;
  shore.style.setProperty('--sky', tint);
  bar.style.setProperty('--lake-sky', tint);
  shore.style.setProperty('--reflection', mix(from[0], to[0], amount));
  floor.style.setProperty('--lake-floor', mix(from[5], to[5], amount));
  const skyName = day ? 'day' : 'night';
  if (floor.dataset.sky !== skyName) floor.dataset.sky = skyName;
}

function tick(now: number) {
  if (!visible || document.hidden || quiet.matches) return;
  animation = requestAnimationFrame(tick);
  if (now < nextPaint - 1) return;
  const delta = Math.max(0, now - previous);
  previous = now;
  elapsed += delta;
  const distance = delta * 10 / duskDuration;
  daylight += Math.max(-distance, Math.min(distance, target - daylight));
  const fps = daylight !== target || elapsed - petStart < petDuration ? 60 : 30;
  const interval = 1000 / fps;
  nextPaint = Math.max(nextPaint + interval, now);
  draw();
}

function schedule() {
  cancelAnimationFrame(animation);
  if (!visible || document.hidden || quiet.matches || !width) return;
  previous = nextPaint = performance.now();
  animation = requestAnimationFrame(tick);
}

function pet() {
  if (elapsed - petStart < petDuration) return;
  petStart = elapsed - (quiet.matches ? 375 : 0);
  draw();
  if (quiet.matches) window.setTimeout(() => { petStart = -Infinity; draw(); }, 900);
}

// Pixel-aligned native buttons work with Tab, Enter, touch and a pointer.
function position(button: HTMLButtonElement, region: Region) {
  button.style.left = land.offsetLeft + (region.x + region.w / 2) * unit + 'px';
  button.style.top = (region.y + region.h / 2) * unit + 'px';
  button.style.width = region.w * unit + 'px';
  button.style.height = region.h * unit + 'px';
  button.hidden = false;
}

function resize() {
  unit = parseFloat(getComputedStyle(shore).getPropertyValue('--px')) || 4;
  width = 2 * Math.ceil(shore.clientWidth / unit / 2);
  const options = { width, height: 24, light: target === 10, frame: 0, pet: 0, transition: 0 };
  if (!valid(options)) {
    toggle.hidden = catButton.hidden = true;
    width = 0;
    schedule();
    return;
  }
  first = second = undefined;

  waterRows = Math.ceil(water.clientHeight / unit / 2) + 4;
  stars.resize(width, Math.max(1, Math.ceil(landscape.offsetTop / unit)));
  constellation = raster(starlight({ ...options, light: false }, sky.height));
  points = [];
  constellation.forEach((color, i) => { if (color) points.push(i); });
  hills.resize(width, options.height * 2);
  reflection.resize(width, waterRows * 2);
  const targets = regions(options);
  position(toggle, targets.sky);
  position(catButton, targets.cat);
  draw();
  schedule();
}

toggle.addEventListener('click', () => theme.click());
catButton.addEventListener('click', pet);
document.addEventListener('lazyclash:copy', pet);

function syncTheme() {
  target = root.dataset.theme === 'light' ? 10 : 0;
  toggle.title = theme.title;
  if (!visible || document.hidden || quiet.matches) daylight = target;
  draw();
  // Restart at the click time, even if motion has just been re-enabled
  // and the media query change event hasn't started the clock yet.
  schedule();
}

new MutationObserver(syncTheme).observe(root, { attributeFilter: ['data-theme'] });
new ResizeObserver(resize).observe(water);
new IntersectionObserver(([entry]) => {
  visible = entry.isIntersecting;
  if (!visible && daylight !== target) {
    daylight = target;
    draw();
  }
  schedule();
}).observe(shore);
document.addEventListener('visibilitychange', schedule);
quiet.addEventListener('change', () => {
  if (quiet.matches) daylight = target;
  petStart = -Infinity;
  draw();
  schedule();
});
syncTheme();
resize();
