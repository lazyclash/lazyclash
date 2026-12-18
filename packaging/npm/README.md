# lazyclash

A terminal client for [Mihomo](https://github.com/MetaCubeX/mihomo) on Linux x86_64 and ARM64.

```sh
npm install -g lazyclash
lazyclash
```

npm installs the matching Linux binary from the [GitHub Release](https://github.com/nelvko/lazyclash/releases) through a version-pinned optional dependency.
Architecture selection works with installation scripts disabled. If optional dependencies are disabled, run
`npm install -g lazyclash --include=optional`.

On first launch, follow the prompts to install the core and import your subscription.

Update with `npm install -g lazyclash@latest`. Remove the client with `npm uninstall -g lazyclash`.
Removing the client preserves your data.

[Get started](https://nelvko.github.io/lazyclash/en/guide/start/) · [快速开始](https://nelvko.github.io/lazyclash/zh/guide/start/)
