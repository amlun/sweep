// Use a temporary Go overlay: the capture test never enters app builds.
import { execFileSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'

const site = resolve(import.meta.dirname, '..')
const cwd = resolve(site, '..')
const locale = process.argv[2] ?? 'zh'
if (locale !== 'zh' && locale !== 'en') throw new Error('Expected screenshot locale: zh or en')
const output = resolve(site, 'public/images', locale === 'en' ? 'en' : '.')
const captures = mkdtempSync(resolve(tmpdir(), 'sweep-gallery-'))
const overlay = resolve(captures, 'overlay.json')

try {
  mkdirSync(output, { recursive: true })
  const test = resolve(captures, 'web_test.go')
  copyFileSync(resolve(site, 'scripts/gallery_test.go.in'), test)
  writeFileSync(overlay, JSON.stringify({ Replace: { [resolve(cwd, 'internal/ui/web_test.go')]: test } }))
  execFileSync('go', ['test', '-overlay', overlay, './internal/ui', '-run', '^TestWebGallery$', '-count=1'], {
    cwd, stdio: 'inherit', env: { ...process.env, SWEEP_WEB_SHOTS: captures, SWEEP_WEB_LANG: locale },
  })
  for (const name of ['overview', 'space', 'cleanup', 'organize', 'ai', 'monitor', 'review']) {
    for (const theme of ['light', 'dark']) {
      const base = name + '-' + theme
      const png = resolve(captures, base + '.png')
      execFileSync('cwebp', ['-quiet', '-metadata', 'none', '-z', '6', png, '-o', resolve(output, base + '.webp')])
      if (locale === 'zh' && (base === 'overview-dark' || base === 'cleanup-dark')) copyFileSync(png, resolve(output, base + '.png'))
    }
  }
  if (locale === 'zh') execFileSync('cwebp', ['-quiet', '-metadata', 'none', '-resize', '160', '160', '-q', '96',
    resolve(site, 'public/sweep-icon.png'), '-o', resolve(site, 'public/sweep.webp')])
} finally {
  rmSync(captures, { recursive: true, force: true })
}
