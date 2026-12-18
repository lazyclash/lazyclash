export type Locale = 'zh-CN' | 'en';

export function localeOf(url: URL): Locale {
  return url.pathname.startsWith(baseFor('zh-CN')) ? 'zh-CN' : 'en';
}

export function baseFor(lang: Locale) {
  return import.meta.env.BASE_URL + (lang === 'zh-CN' ? 'zh/' : '');
}

export function translator<T extends Record<string, string>>(messages: T, lang: Locale) {
  return (source: keyof T & string, ...values: (string | number)[]): string => {
    const text = lang === 'en' ? messages[source] : source;
    let index = 0;
    return values.length ? text.replaceAll('%s', () => String(values[index++])) : text;
  };
}

// Stable address fragments for the same sections in both editions of the guides.
export const sections = {
  '安装-lazyclash': 'install-lazyclash',
  '安装位置与-path': 'install-location-and-path',
  '升级客户端': 'update-the-client',
  '离线安装': 'offline-installation',
  '安装内核': 'install-the-core',
  '导入订阅': 'import-a-profile',
  '启动并选择节点': 'start-and-select-a-node',
  '验证代理是否生效': 'verify-the-proxy',
  '安装补充说明': 'installation-notes',
  '当前终端': 'current-shell',
  '关闭当前终端代理': 'turn-off-the-shell-proxy',
  '验证请求': 'verify-a-request',
  '桌面应用': 'desktop-apps',
  '常见问题': 'common-questions',
  '终端代理不生效curl-仍显示远端地址': 'why-does-curl-still-connect-directly',
  '端口被占用怎么办': 'what-if-the-port-is-in-use',
  '虚拟网卡会影响其他账号吗': 'does-tun-affect-other-users',
  '添加订阅': 'add-a-profile',
  '选用更新和删除': 'select-update-or-delete-a-profile',
  '订阅地址默认隐藏': 'hidden-subscription-urls',
  '用覆写调整配置': 'customize-a-profile-with-overrides',
  '直接编辑原文': 'edit-the-source',
  '网站连不上怎么办': 'cannot-reach-a-site',
  '站点多久能响应': 'check-site-latency',
  '查看规则和代理链': 'trace-a-connection',
  '规则为什么这样匹配': 'check-the-matching-rule',
  '节点本身通不通': 'test-a-node',
  '查看日志': 'read-the-logs',
  '安装或授权失败': 'installation-or-authorization-fails',
  '内核启动不了': 'the-core-will-not-start',
  '内核由谁托管': 'who-runs-the-core',
  '注销后继续运行': 'keep-running-after-logout',
  '停止重启和自启': 'stop-restart-and-autostart',
  '查看状态': 'check-status',
  '卸载内核': 'uninstall-the-core',
  '用户实例': 'user-instance',
  '系统实例': 'system-instance',
  '虚拟网卡': 'tun',
  '用户首次开启': 'enable-user-tun',
  'root-开启整机-tun': 'enable-host-tun-as-root',
  '生效与排查': 'verify-and-troubleshoot',
  '页面速查': 'page-reference',
  '按延迟选择节点': 'choose-a-node-by-latency',
  '查看状态与诊断': 'status-and-diagnostics',
  '启停内核': 'start-and-stop-the-core',
};

export function guideLink(lang: Locale, guide: string, section?: keyof typeof sections) {
  const slug = section && (lang === 'en' ? sections[section] : section);
  return baseFor(lang) + 'guide/' + guide + '/' + (slug ? '#' + slug : '');
}
