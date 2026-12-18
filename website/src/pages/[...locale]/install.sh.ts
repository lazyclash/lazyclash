import type { APIRoute } from 'astro';
import installer from '../../../scripts/install.sh?raw';

export function getStaticPaths() {
  return [{ params: { locale: undefined } }, { params: { locale: 'zh' } }];
}

export const GET: APIRoute = ({ params }) => {
  const lang = params.locale === 'zh' ? 'zh-Hans' : 'en';
  // Prepend the page language so an explicit --lang still wins.
  const script = installer.replace(/^main "\$@"$/m, `main --lang ${lang} "$@"`);
  if (script === installer) throw new Error('Missing installer entry point');
  return new Response(script, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
};
