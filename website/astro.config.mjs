import sitemap from '@astrojs/sitemap';
import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';

const site = 'https://nelvko.github.io';
const base = '/lazyclash';

export default defineConfig({
  site,
  base,
  trailingSlash: 'always',
  devToolbar: { enabled: false },
  // Reuse the README screenshot without exposing the rest of the repository.
  vite: { server: { fs: { allow: ['.', '../docs/images/overview.png'] } } },
  integrations: [
    // Only index localized pages. The root and old guide URLs forward visitors.
    sitemap({
      filter: url => url.startsWith(site + base + '/zh/') || url.startsWith(site + base + '/en/'),
      i18n: { defaultLocale: 'zh', locales: { zh: 'zh-CN', en: 'en' } },
    }),
    starlight({
      title: 'lazyclash',
      disable404Route: true,
      defaultLocale: 'zh',
      locales: { zh: { label: '简体中文', lang: 'zh-CN' }, en: { label: 'English', lang: 'en' } },
      favicon: '/icon.png',
      expressiveCode: { defaultProps: { wrap: true } },
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/nelvko/lazyclash' }],
      sidebar: [
        {
          label: '使用指南',
          translations: { en: 'Guides' },
          items: ['guide/start', 'guide/proxy', 'guide/subscriptions', 'guide/troubleshoot', 'guide/background',
            'guide/permissions', 'guide/shortcuts'],
        },
      ],
      customCss: ['./src/styles/docs.css'],
      components: {
        Head: './src/components/DocsHead.astro',
        LanguageSelect: './src/components/LanguageSwitch.astro',
        MarkdownContent: './src/components/GuideContent.astro',
        Search: './src/components/Search.astro',
        SiteTitle: './src/components/SiteTitle.astro',
        ThemeProvider: './src/components/ThemeProvider.astro',
        ThemeSelect: './src/components/ThemeToggle.astro',
      },
    }),
  ],
});
