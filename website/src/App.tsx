import { useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import {
  Activity, AppWindow, ArrowRight, ArrowDown, ChevronDown, ChevronLeft, ChevronRight,
  Clipboard, ClipboardCheck, CodeXml, Copy, Download, Expand, FileClock, Files, Gauge,
  Layers, ListChecks, PanelsTopLeft, Rocket, ShieldCheck, Sparkles, Trash2, X, ZoomIn, ZoomOut,
} from 'lucide-react'
import './App.css'

const repository = 'https://github.com/amlun/sweep'
const releases = repository + '/releases/latest'
const commands = [
  'git clone ' + repository + '.git',
  'cd sweep',
  'make release',
  'open build/darwin-arm64/Sweep.app',
].join('\n')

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

const scenes = [
  {
    id: 'overview', title: '概览', icon: Gauge,
    alt: 'Sweep 概览：本机可用空间、开始扫描、AI 与开发和最近的清理结果',
    caption: '先看 Mac 还剩多少空间，再决定从哪里开始。',
  },
  {
    id: 'space', title: '空间分析', icon: PanelsTopLeft,
    alt: '目录列表与矩形图并排显示，影片占用的空间最大',
    caption: '图块越大，占用越多。双击进入目录，返回时不用重新扫描。',
  },
  {
    id: 'cleanup', title: '日常清理', icon: Sparkles,
    alt: '按应用缓存、日志文件和构建产物列出扫描结果，未勾选任何一项',
    caption: '一般缓存与日志默认保留最近 7 天的内容。浏览器缓存单独判断。',
  },
  {
    id: 'organize', title: '空间整理', icon: Layers,
    alt: '手动选中 npm 缓存和一个旧安装包后，清单显示已选 460 MB',
    caption: '展开列表，核对路径。这里手动选中了 npm 缓存和一个旧安装包，共 460 MB。',
  },
  {
    id: 'ai', title: 'AI 与开发', icon: CodeXml,
    alt: '分开统计工作目录、会话、模型和运行环境，标明其中可清理的容量',
    caption: '把 Codex、Claude Code 等工具的数据分开看，区分可重建的产物和只读的会话。',
  },
  {
    id: 'monitor', title: '状态监控', icon: Activity,
    alt: 'CPU、内存趋势、磁盘和网络吞吐量、电池及活跃进程',
    caption: '页面可见时，每两秒更新一次系统状态。离开页面，采样就会停止。',
  },
]

const utilities = [
  { icon: AppWindow, title: '应用管理', detail: '卸载应用时，默认保留个人数据。' },
  { icon: Files, title: '大型文件', detail: '按 50、100 或 500 MB 筛选。' },
  { icon: FileClock, title: '陈旧文件', detail: '按 90、180 或 365 天查找旧文件。' },
  { icon: Copy, title: '重复文件', detail: '比对文件内容，找出相同的副本。' },
  { icon: Trash2, title: '废纸篓', detail: '查看占用，永久清空需单独确认。' },
  { icon: Rocket, title: '启动项目', detail: '开关用户启动项，系统项只读。' },
  { icon: ShieldCheck, title: '保护清单', detail: '把重要目录和子项排除在清理范围外。' },
  { icon: ListChecks, title: '签名规则', detail: '只接受通过可信签名验证的规则包。' },
]

type Shot = { id: string; alt: string; title: string }
type Preview = (trigger: HTMLButtonElement, shot: Shot) => void

const review = {
  id: 'review', title: '清理确认',
  alt: '确认移入废纸篓的两项内容：npm 缓存和 Editor.dmg，合计 460 MB',
}

function Screenshot({ shot, lazy = false }: { shot: Shot; lazy?: boolean }) {
  const [failed, setFailed] = useState(false)
  if (failed) {
    return <span className="unavailable">截图暂时无法加载。{shot.alt}</span>
  }
  return (
    <picture>
      <source media="(prefers-color-scheme: dark)" srcSet={'/images/' + shot.id + '-dark.webp'} />
      <img
        src={'/images/' + shot.id + '-light.webp'} width="2000" height="1360" alt={shot.alt}
        fetchPriority={lazy ? 'low' : 'high'} loading={lazy ? 'lazy' : 'eager'} decoding="async"
        onError={() => setFailed(true)}
      />
    </picture>
  )
}

function Gallery({ open }: { open: Preview }) {
  const [index, setIndex] = useState(0)
  const tabs = useRef<HTMLDivElement>(null)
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
    <section id="features" className="gallery wrap" aria-label="Sweep 功能截图">
      <div className="picker">
        <div ref={tabs} className="scene-tabs" role="tablist" aria-label="功能" onKeyDown={onKeyDown}>
          {scenes.map(({ id, title, icon: Icon }, i) => (
            <button type="button" key={id} role="tab" aria-selected={i === index}
              aria-controls="scene" tabIndex={i === index ? 0 : -1} onClick={() => setIndex(i)}>
              <Icon aria-hidden="true" />{title}
            </button>
          ))}
        </div>
        <div className="mobile-picker">
          <button type="button" onClick={() => move(-1)} aria-label="上一张"><ChevronLeft /></button>
          <label>
            <span aria-hidden="true">{shot.title} <ChevronDown /></span>
            <select value={index} onChange={(e) => setIndex(Number(e.target.value))} aria-label="选择功能">
              {scenes.map(({ title }, i) => <option key={title} value={i}>{title}</option>)}
            </select>
          </label>
          <button type="button" onClick={() => move(1)} aria-label="下一张"><ChevronRight /></button>
        </div>
        <span className="position" aria-hidden="true">{index + 1} / {scenes.length}</span>
        <button type="button" className="enlarge" aria-label="查看完整大图" aria-haspopup="dialog"
          onClick={(e) => open(e.currentTarget, shot)}><Expand />大图</button>
      </div>
      <div id="scene" role="tabpanel" aria-label={shot.title}>
        <button type="button" className={'window ' + shot.id} onClick={(e) => open(e.currentTarget, shot)}
          aria-haspopup="dialog" aria-label={shot.alt + '，查看大图'}>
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
  const [status, setStatus] = useState('复制命令')
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(commands)
      setStatus('已复制')
    } catch {
      setStatus('请手动复制')
    }
  }
  return (
    <details className="source" onToggle={() => setStatus('复制命令')}>
      <summary>从源码构建 <ChevronDown aria-hidden="true" /></summary>
      <p>需要 macOS、Go 1.27.3+ 和 Xcode 命令行工具。以下命令构建使用临时签名的 arm64 版。</p>
      <div className="terminal">
        <button type="button" onClick={copy} aria-live="polite">
          {status === '已复制' ? <ClipboardCheck /> : <Clipboard />}{status}
        </button>
        <pre><code>{commands}</code></pre>
      </div>
    </details>
  )
}

function Viewer({ shot, close }: { shot: Shot; close: () => void }) {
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
    <dialog ref={dialog} className="viewer" onClose={close} aria-label={shot.title + '截图'}
      onClick={(e) => { if (e.target === e.currentTarget) e.currentTarget.close() }}>
      <div className="viewer-toolbar">
        <strong>{shot.title}</strong>
        <span>演示数据</span>
        <button type="button" aria-label={zoomed ? '适应窗口' : '放大细节'} onClick={() => setZoomed(!zoomed)}>
          {zoomed ? <ZoomOut /> : <ZoomIn />}
        </button>
        <button type="button" aria-label="关闭大图" onClick={() => dialog.current?.close()}><X /></button>
      </div>
      <div key={String(zoomed)} ref={scrollToDetail} className={'viewer-image' + (zoomed ? ' zoomed' : '')}
        role="region" aria-label={shot.alt} tabIndex={zoomed ? 0 : -1}>
        <Screenshot shot={shot} />
      </div>
    </dialog>
  )
}

function App() {
  const [preview, setPreview] = useState<Shot | null>(null)
  const open: Preview = (trigger, shot) => {
    trigger.focus({ preventScroll: true })
    setPreview(shot)
  }

  return (
    <div id="top">
      <header className="mast wrap">
        <a className="brand" href="#top" aria-label="Sweep 首页">
          <img src="/sweep.webp" width="42" height="42" alt="" /> Sweep
        </a>
        <nav aria-label="主导航">
          <a href="#features">功能</a>
          <a href="#safety">安全</a>
          <a href="#build">下载</a>
        </nav>
        <a className="repo" href={repository} target="_blank" rel="noreferrer" aria-label="GitHub">
          <GitHubMark /><span>GitHub</span>
        </a>
      </header>

      <main>
        <div className="stage">
          <div className="wind" aria-hidden="true"><i /><i /><i /></div>
          <section className="intro wrap">
            <h1>清理之前，<span>先看清楚。</span></h1>
            <p>用 Sweep 给 Mac 腾出空间。<br />只读扫描，由你选择，确认后才移入废纸篓。</p>
            <div className="actions">
              <a href="#build" className="button primary"><Download />下载 Mac 版</a>
              <a href="#safety" className="link">清理示例<ArrowDown /></a>
            </div>
          </section>
          <Gallery open={open} />
        </div>

        <section id="safety" className="safety wrap">
          <div>
            <p className="label">清理确认</p>
            <h2>最后看一眼，<br />再移入废纸篓。</h2>
            <p>扫描结果默认不勾选。移入前，Sweep 会再次核对所选文件，跳过已变化、受保护或无法确认的项目。</p>
            <p>清空废纸篓前，你还可以在 Finder 中恢复文件。</p>
          </div>
          <figure>
            <button type="button" className="detail" aria-label="查看清理确认大图" aria-haspopup="dialog"
              onClick={(e) => open(e.currentTarget, review)}>
              <Screenshot shot={review} lazy />
            </button>
            <figcaption>示例：从 1.4 GB 中选出两项，共 460 MB。</figcaption>
          </figure>
        </section>

        <section className="toolbox wrap" aria-labelledby="tools-title">
          <h2 id="tools-title">还有这些小工具。</h2>
          <ul>
            {utilities.map(({ title, detail, icon: Icon }) => (
              <li key={title}><Icon aria-hidden="true" /><h3>{title}</h3><p>{detail}</p></li>
            ))}
          </ul>
          <p className="boundaries">无遥测，不在后台自动扫描。Sweep 不检测恶意软件、不清除浏览器历史，也不监控温度或风扇。</p>
        </section>

        <section id="build" className="build wrap">
          <img src="/sweep.webp" width="84" height="84" alt="" />
          <h2>下载 Sweep</h2>
          <p>在苹果菜单的“关于本机”里查看芯片类型。<br />打开 DMG，将 Sweep 拖进“应用程序”即可。</p>
          <div className="actions">
            <a className="button primary" href={releases + '/download/Sweep-darwin-arm64.dmg'}><Download />Apple 芯片</a>
            <a className="button secondary" href={releases + '/download/Sweep-darwin-amd64.dmg'}><Download />Intel 芯片</a>
          </div>
          <p className="release-note">发布版已通过 Apple 公证 <a className="link" href={releases} target="_blank" rel="noreferrer">发布记录<ArrowRight /></a></p>
          <Source />
        </section>
      </main>

      {preview && <Viewer shot={preview} close={() => setPreview(null)} />}

      <footer className="wrap">
        <a className="brand" href="#top"><img src="/sweep.webp" width="30" height="30" alt="" />Sweep</a>
        <nav aria-label="页脚">
          <a href={repository} target="_blank" rel="noreferrer">GitHub</a>
          <a href={repository + '/blob/main/LICENSE'} target="_blank" rel="noreferrer">MIT License</a>
        </nav>
      </footer>
    </div>
  )
}

export default App
