# Sweep 官网

网站使用 React、Vite、Tailwind CSS 和 shadcn/ui。页面和图片都在这个目录中；站点只展示 Sweep 已有的功能。

文案使用 `src/i18n` 下的稳定 key 目录（`locales/zh.ts`、`locales/en.ts`）。默认跟随浏览器语言：中文浏览器用中文，其他不受支持的语言回退到英文。页头提供显式语言切换，选择会写入 `localStorage`（`sweep.website.locale`）。截图随网站语言切换。

```sh
npm install
npm run dev
```

运行 `npm run build` 会生成 `dist/`。部署到 Vercel 时，把 `website` 设为项目根目录，使用 `npm run build`，输出目录填 `dist`。Vercel 会在每次更新所连接的 Git 分支后重新构建。

提交 PR 或手动运行时，[Website 工作流](../.github/workflows/website.yml) 会运行 `npm run lint` 和 `npm run build`，并上传 `dist/`。推送到分支时不运行。

## 更新官网截图

正常构建直接使用已提交的图片。需要重拍时，在 macOS 上准备好项目要求的 Go 工具链和 `cwebp`，从 `website/` 运行：

```sh
node scripts/screenshots.mjs zh  # 中文截图与原有分享图片、图标
node scripts/screenshots.mjs en  # 仅英文截图（public/images/en/）
```

脚本通过临时 Go overlay 加载 `scripts/gallery_test.go.in`，用合成数据渲染原生界面，不扫描电脑或执行清理。输出为 7 个场景的浅色和深色 2× 无损 WebP（2000 × 1360），中文模式保留社交分享 PNG，并从 `public/sweep-icon.png` 生成小图标。无需改动应用源码。

检查 390px 和桌面宽度下的截图取景、大图和深浅外观。移动端在 `src/App.css` 按场景聚焦局部，应用布局变化后需复核；展开大图始终显示完整窗口。
