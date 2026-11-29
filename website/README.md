# Sweep 官网

网站使用 React、Vite、Tailwind CSS 和 shadcn/ui。页面和图片都在这个目录中；站点只展示 Sweep 已有的功能。

```sh
npm install
npm run dev
```

运行 `npm run build` 会生成 `dist/`。部署到 Vercel 时，把 `website` 设为项目根目录，使用 `npm run build`，输出目录填 `dist`。Vercel 会在每次更新所连接的 Git 分支后重新构建。

推送到 `dev` / `main` 或提交 PR 时，[Website 工作流](../.github/workflows/website.yml) 会运行 `npm run lint` 和 `npm run build`，并上传 `dist/`。

图标来自 `../resources/icon.png`。页面截图由根目录的 `make snapshots` 生成，转成 WebP 后放进 `public/images/`，每张截图都有 `-light` 和 `-dark` 两个版本；`overview-dark.png` 供社交分享卡片（`og:image`）使用。
