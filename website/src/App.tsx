import { useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import {
  Activity, AppWindow, ArrowRight, ArrowDown, ChevronDown, ChevronLeft, ChevronRight,
  Clipboard, ClipboardCheck, CodeXml, Copy, Download, Expand, FileClock, Files, Gauge,
  Layers, ListChecks, PanelsTopLeft, Rocket, ShieldCheck, Sparkles, Trash2, X, ZoomIn, ZoomOut,
} from 'lucide-react'
import { useLocale, useMessages, type Locale, type SceneId, type ToolId } from './i18n'
import './App.css'

const repository = 'https://github.com/amlun/sweep'
const releases = repository + '/releases/latest'
const commands = [
  'git clone ' + repository + '.git',
  'cd sweep',
  'make release',
  'open build/darwin-arm64/Sweep.app',
].join('\n')

const sceneOrder: SceneId[] = ['overview', 'space', 'cleanup', 'organize', 'ai', 'monitor']
const sceneIcons = {
  overview: Gauge,
  space: PanelsTopLeft,
  cleanup: Sparkles,
  organize: Layers,
  ai: CodeXml,
  monitor: Activity,
} as const

const toolOrder: ToolId[] = [
  'apps', 'large', 'stale', 'duplicates', 'trash', 'launch', 'protect', 'rules',
]
const toolIcons = {
  apps: AppWindow,
  large: Files,
  stale: FileClock,
  duplicates: Copy,
  trash: Trash2,
  launch: Rocket,
  protect: ShieldCheck,
  rules: ListChecks,
} as const

function GitHubMark() {
  return (
    <svg viewBox="0 0 16 16" aria-hidden="true" className="gh-mark">
      <path
        fill="currentColor"
        d="M8 0C3.58 0 0 3.58 0 8a8 8 0 0 0 5.47 7.59c.4.07.55-.17.55-.38v-1.33c-2.23.48-2.7-1.07-2.7-1.07-.36-.92-.89-1.17-.89-1.17-.73-.5.06-.49.06-.49.8.06 1.23.83 1.23.83.72 1.22 1.88.87 2.34.66.07-.52.28-.87.5-1.07-1.78-.2-3.65-.89-3.65-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82a7.6 7.6 0 0 1 4 0c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.66 3.95.29.25.54.73.54 1.48v2.2c0 .21.15.46.55.38A8 8 0 0 0 16 8c0-4.42-3.58-8-8-8Z"
      />
    </svg>
  )
}

type Shot = { id: string; alt: string; title: string }
type Preview = (trigger: HTMLButtonElement, shot: Shot) => void

function LanguageSwitch() {
  const { locale, setLocale, messages } = useLocale()
  const options: Locale[] = ['zh', 'en']
  return (
    <div className="lang" role="group" aria-label={messages.lang.switcher}>
      {options.map((code) => (
        <button
          key={code}
          type="button"
          className={locale === code ? 'active' : undefined}
          aria-pressed={locale === code}
          onClick={() => setLocale(code)}
        >
          {code === 'zh' ? messages.lang.zh : messages.lang.en}
        </button>
      ))}
    </div>
  )
}

function Screenshot({ shot, lazy = false }: { shot: Shot; lazy?: boolean }) {
  const { locale, messages: t } = useLocale()
  const path = '/images/' + (locale === 'en' ? 'en/' : '') + shot.id
  return <ScreenshotImage key={path} path={path} shot={shot} lazy={lazy} unavailable={t.gallery.unavailable} />
}

function ScreenshotImage({ path, shot, lazy, unavailable }: {
  path: string; shot: Shot; lazy: boolean; unavailable: string
}) {
  const [failed, setFailed] = useState(false)
  if (failed) {
    return <span className="unavailable">{unavailable}{shot.alt}</span>
  }
  return (
    <picture>
      <source media="(prefers-color-scheme: dark)" srcSet={path + '-dark.webp'} />
      <img
        src={path + '-light.webp'} width="2000" height="1360" alt={shot.alt}
        fetchPriority={lazy ? 'low' : 'high'} loading={lazy ? 'lazy' : 'eager'} decoding="async"
        onError={() => setFailed(true)}
      />
    </picture>
  )
}

function Gallery({ open }: { open: Preview }) {
  const t = useMessages()
  const [index, setIndex] = useState(0)
  const tabs = useRef<HTMLDivElement>(null)
  const scenes = sceneOrder.map((id) => ({
    id,
    icon: sceneIcons[id],
    ...t.scenes[id],
  }))
  const shot = scenes[index]

  const move = (step: number) => setIndex((n) => (n + step + scenes.length) % scenes.length)
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.metaKey || event.altKey || event.ctrlKey) return
    const next = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: scenes.length - 1 }[event.key]
    if (next === undefined) return
    event.preventDefault()
    const target = (next + scenes.length) % scenes.length
    setIndex(target)
    tabs.current?.querySelectorAll('button')[target]?.focus()
  }

  return (
    <section id="features" className="gallery wrap" aria-label={t.gallery.label}>
      <div className="picker">
        <div ref={tabs} className="scene-tabs" role="tablist" aria-label={t.gallery.features} onKeyDown={onKeyDown}>
          {scenes.map(({ id, title, tabLabel, icon: Icon }, i) => (
            <button type="button" key={id} role="tab" aria-selected={i === index}
              aria-controls="scene" aria-label={title} tabIndex={i === index ? 0 : -1} onClick={() => setIndex(i)}>
              <Icon aria-hidden="true" />{tabLabel}
            </button>
          ))}
        </div>
        <div className="mobile-picker">
          <button type="button" onClick={() => move(-1)} aria-label={t.gallery.prev}><ChevronLeft /></button>
          <label>
            <span aria-hidden="true">{shot.title} <ChevronDown /></span>
            <select value={index} onChange={(e) => setIndex(Number(e.target.value))} aria-label={t.gallery.choose}>
              {scenes.map(({ id, title }, i) => <option key={id} value={i}>{title}</option>)}
            </select>
          </label>
          <button type="button" onClick={() => move(1)} aria-label={t.gallery.next}><ChevronRight /></button>
        </div>
        <span className="position" aria-hidden="true">{index + 1} / {scenes.length}</span>
        <button type="button" className="enlarge" aria-label={t.gallery.enlarge} aria-haspopup="dialog"
          onClick={(e) => open(e.currentTarget, shot)}><Expand />{t.gallery.enlargeShort}</button>
      </div>
      <div id="scene" role="tabpanel" aria-label={shot.title}>
        <button type="button" className={'window ' + shot.id} onClick={(e) => open(e.currentTarget, shot)}
          aria-haspopup="dialog" aria-label={shot.alt + t.gallery.viewLargeSuffix}>
          <span className="lights" aria-hidden="true"><i /><i /><i /></span>
          <Screenshot key={shot.id} shot={shot} />
        </button>
        <p className="caption" aria-live="polite">
          <strong>{shot.title}</strong>{shot.caption}
        </p>
      </div>
    </section>
  )
}

function Source() {
  const t = useMessages()
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const label = status === 'copied' ? t.source.copied : status === 'failed' ? t.source.copyFailed : t.source.copy
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(commands)
      setStatus('copied')
    } catch {
      setStatus('failed')
    }
  }
  return (
    <details className="source" onToggle={() => setStatus('idle')}>
      <summary>{t.source.summary} <ChevronDown aria-hidden="true" /></summary>
      <p>{t.source.body}</p>
      <div className="terminal">
        <button type="button" onClick={copy} aria-live="polite">
          {status === 'copied' ? <ClipboardCheck /> : <Clipboard />}{label}
        </button>
        <pre><code>{commands}</code></pre>
      </div>
    </details>
  )
}

function Viewer({ shot, close }: { shot: Shot; close: () => void }) {
  const t = useMessages()
  const [zoomed, setZoomed] = useState(false)
  const dialog = useRef<HTMLDialogElement>(null)

  // The native focus trap must see both the label and controls when it opens.
  useLayoutEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal()
  }, [])

  const scrollToDetail = (frame: HTMLDivElement | null) => {
    if (!zoomed || !frame) return
    // Start beside the sidebar; the rest of the original remains scrollable.
    frame.scrollLeft = frame.scrollWidth * (shot.id === 'review' ? .13 : .19)
    if (shot.id === 'review') frame.scrollTop = frame.scrollWidth * .19
  }

  return (
    <dialog ref={dialog} className="viewer" onClose={close} aria-label={shot.title + t.viewer.shotSuffix}
      onClick={(e) => { if (e.target === e.currentTarget) e.currentTarget.close() }}>
      <div className="viewer-toolbar">
        <strong>{shot.title}</strong>
        <span>{t.viewer.demo}</span>
        <button type="button" aria-label={zoomed ? t.viewer.fit : t.viewer.zoom} onClick={() => setZoomed(!zoomed)}>
          {zoomed ? <ZoomOut /> : <ZoomIn />}
        </button>
        <button type="button" aria-label={t.viewer.close} onClick={() => dialog.current?.close()}><X /></button>
      </div>
      <div key={String(zoomed)} ref={scrollToDetail} className={'viewer-image' + (zoomed ? ' zoomed' : '')}
        role="region" aria-label={shot.alt} tabIndex={zoomed ? 0 : -1}>
        <Screenshot shot={shot} />
      </div>
    </dialog>
  )
}

function App() {
  const t = useMessages()
  const [preview, setPreview] = useState<Shot | null>(null)
  const open: Preview = (trigger, shot) => {
    trigger.focus({ preventScroll: true })
    setPreview(shot)
  }
  const review: Shot = { id: 'review', title: t.review.title, alt: t.review.alt }
  const utilities = toolOrder.map((id) => ({
    id,
    icon: toolIcons[id],
    title: t.tools[id].title,
    detail: t.tools[id].detail,
  }))

  return (
    <div id="top">
      <header className="mast wrap">
        <a className="brand" href="#top" aria-label={t.brand.home}>
          <img src="/sweep.webp" width="42" height="42" alt="" /> Sweep
        </a>
        <nav aria-label={t.nav.main}>
          <a href="#features">{t.nav.features}</a>
          <a href="#safety">{t.nav.safety}</a>
          <a href="#build">{t.nav.download}</a>
        </nav>
        <div className="mast-end">
          <LanguageSwitch />
          <a className="repo" href={repository} target="_blank" rel="noreferrer" aria-label="GitHub">
            <GitHubMark /><span>GitHub</span>
          </a>
        </div>
      </header>

      <main>
        <div className="stage">
          <div className="wind" aria-hidden="true"><i /><i /><i /></div>
          <section className="intro wrap">
            <h1>{t.hero.titleBefore}{t.hero.titleJoin}<span>{t.hero.titleHighlight}</span></h1>
            <p>{t.hero.body}{t.hero.bodyJoin}<br />{t.hero.bodyLine2}</p>
            <div className="actions">
              <a href="#build" className="button primary"><Download />{t.hero.download}</a>
              <a href="#safety" className="link">{t.hero.example}<ArrowDown /></a>
            </div>
          </section>
          <Gallery open={open} />
        </div>

        <section id="safety" className="safety wrap">
          <div>
            <p className="label">{t.review.label}</p>
            <h2>{t.review.headingBefore}{t.review.headingJoin}<br />{t.review.headingAfter}</h2>
            <p>{t.review.body1}</p>
            <p>{t.review.body2}</p>
          </div>
          <figure>
            <button type="button" className="detail" aria-label={t.review.viewLarge} aria-haspopup="dialog"
              onClick={(e) => open(e.currentTarget, review)}>
              <Screenshot shot={review} lazy />
            </button>
            <figcaption>{t.review.caption}</figcaption>
          </figure>
        </section>

        <section className="toolbox wrap" aria-labelledby="tools-title">
          <h2 id="tools-title">{t.tools.title}</h2>
          <ul>
            {utilities.map(({ id, title, detail, icon: Icon }) => (
              <li key={id}><Icon aria-hidden="true" /><h3>{title}</h3><p>{detail}</p></li>
            ))}
          </ul>
          <p className="boundaries">{t.tools.boundaries}</p>
        </section>

        <section id="build" className="build wrap">
          <img src="/sweep.webp" width="84" height="84" alt="" />
          <h2>{t.download.title}</h2>
          <p>{t.download.body}<br />{t.download.bodyLine2}</p>
          <div className="actions">
            <a className="button primary" href={releases + '/download/Sweep-darwin-arm64.dmg'}><Download />{t.download.apple}</a>
            <a className="button secondary" href={releases + '/download/Sweep-darwin-amd64.dmg'}><Download />{t.download.intel}</a>
          </div>
          <p className="release-note">{t.download.notarized} <a className="link" href={releases} target="_blank" rel="noreferrer">{t.download.releases}<ArrowRight /></a></p>
          <Source />
        </section>
      </main>

      {preview && <Viewer shot={preview} close={() => setPreview(null)} />}

      <footer className="wrap">
        <a className="brand" href="#top"><img src="/sweep.webp" width="30" height="30" alt="" />Sweep</a>
        <nav aria-label={t.nav.footer}>
          <a href={repository} target="_blank" rel="noreferrer">GitHub</a>
          <a href={repository + '/blob/main/LICENSE'} target="_blank" rel="noreferrer">MIT License</a>
        </nav>
      </footer>
    </div>
  )
}

export default App
