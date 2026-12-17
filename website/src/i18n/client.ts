import { demoText } from './demo';

export const lang = document.documentElement.lang === 'en' ? 'en' : 'zh-CN';
export const t = demoText(lang);
