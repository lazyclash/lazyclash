export const download = 'curl -fsSL https://nelvko.github.io/lazyclash/install.sh | sh';
export const mirrorInstaller = 'curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/nelvko/lazyclash/HEAD/website/public/install.sh | sh -s -- --mirror https://gh-proxy.org/';
export const stable = import.meta.env.LAZYCLASH_STABLE === 'true';
