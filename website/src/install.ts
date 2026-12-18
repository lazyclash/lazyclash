export const stable = import.meta.env.LAZYCLASH_STABLE === 'true';

export function mirrorInstaller(lang: string) {
  return `curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/nelvko/lazyclash/HEAD/website/scripts/install.sh | sh -s -- --lang ${lang} --mirror https://gh-proxy.org/`;
}
