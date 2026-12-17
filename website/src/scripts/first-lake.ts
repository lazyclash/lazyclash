import { pixelLayer, raster } from './lake-pixels';
import { lake, render } from './sleepcat';

// Keep the cat above the walkthrough card. The slower water and starlight
// share the footer's pixel grid and stop with the task, including mid-wave.
export function firstLake(overlay: HTMLElement) {
  const canvas = overlay.querySelector<HTMLCanvasElement>('.first-lake')!;
  const sheet = overlay.querySelector<HTMLElement>('.sheet')!;
  const bar = overlay.closest('.terminal')!.querySelector('.tours')!;
  const root = document.documentElement;
  const quiet = matchMedia('(prefers-reduced-motion: reduce)');
  const pixels = pixelLayer(canvas);
  let visible = false;
  let animation = 0;
  let elapsed = 0;
  let previous = 0;
  let frame = -1;
  let first: Uint32Array, second: Uint32Array;

  function sample(index: number) {
    const options = { width: canvas.width, height: 24, light: root.dataset.theme === 'light',
      frame: index + 16, pet: 0, transition: 0 };
    return raster([...render(options), ...lake(options, (canvas.height - 48) / 2, true)]);
  }

  function draw() {
    const position = elapsed / 360;
    const index = Math.floor(position);
    if (index !== frame) {
      first = frame >= 0 && index === frame + 1 ? second : sample(index);
      second = quiet.matches ? first : sample(index + 1);
      frame = index;
    }
    pixels.paint(first, second, position - index);
  }

  function resize() {
    const height = overlay.clientHeight;
    if (canvas.hidden || !height) return;
    const scale = (height - sheet.offsetHeight - 20) / 48;
    // Very short landscape windows have less than two CSS pixels per row.
    const unit = scale < 2 ? Math.max(1, scale) : Math.min(6, Math.floor(scale));
    const width = Math.max(64, Math.ceil(overlay.clientWidth / unit));
    pixels.resize(width, Math.max(50, 2 * Math.ceil(height / unit / 2)));
    frame = -1;
    draw();
  }

  function tick(now: number) {
    animation = requestAnimationFrame(tick);
    if (now - previous < 1000 / 30 - 1) return;
    elapsed += now - previous;
    previous = now;
    draw();
  }

  function schedule() {
    cancelAnimationFrame(animation);
    if (!visible || canvas.hidden || document.hidden || quiet.matches || bar.hasAttribute('data-paused')) return;
    previous = performance.now();
    animation = requestAnimationFrame(tick);
  }

  const size = new ResizeObserver(resize);
  const theme = new MutationObserver(resize);
  const playback = new MutationObserver(schedule);
  const viewport = new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting;
    schedule();
  });
  quiet.addEventListener('change', () => { resize(); schedule(); });
  document.addEventListener('visibilitychange', schedule);

  return (open: boolean) => {
    if (canvas.hidden === !open) return;
    canvas.hidden = !open;
    overlay.toggleAttribute('data-onboarding', open);
    if (open) {
      size.observe(overlay);
      size.observe(sheet);
      theme.observe(root, { attributeFilter: ['data-theme'] });
      playback.observe(bar, { attributeFilter: ['data-paused'] });
      viewport.observe(canvas);
      resize();
    } else {
      cancelAnimationFrame(animation);
      size.disconnect();
      theme.disconnect();
      playback.disconnect();
      viewport.disconnect();
      visible = false;
    }
  };
}
