import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import {
  Activity,
  AppWindow,
  ArrowDown,
  ArrowRight,
  ArrowUpRight,
  Check,
  ChartPie,
  Clipboard,
  ClipboardCheck,
  CodeXml,
  Copy,
  Eye,
  FileClock,
  Files,
  Layers,
  ListChecks,
  Rocket,
  ScanSearch,
  ShieldCheck,
  Sparkles,
  SquareCheck,
  Trash2,
  Undo2,
} from 'lucide-react'
import './App.css'

const repository = 'https://github.com/amlun/sweep'

type Tone = 'green' | 'amber' | 'violet' | 'blue' | 'rose' | 'teal'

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

/** One app screenshot in a quiet macOS window, switching with the color scheme. */
function Screen({ name, alt, eager = false }: { name: string; alt: string; eager?: boolean }) {
  return (
    <div className="screen">
      <span className="screen-lights" aria-hidden="true">
        <i />
        <i />
        <i />
      </span>
      <picture>
        <source media="(prefers-color-scheme: dark)" srcSet={`/images/${name}-dark.webp`} />
        <img
          src={`/images/${name}-light.webp`}
          alt={alt}
          width={1120}
          height={760}
          loading={eager ? 'eager' : 'lazy'}
          decoding="async"
        />
      </picture>
    </div>
  )
}

/** Reveals marked elements once as they enter the viewport. */
function useReveal() {
  useEffect(() => {
    const nodes = document.querySelectorAll<HTMLElement>('[data-reveal]')
    if (!('IntersectionObserver' in window)) {
      nodes.forEach((node) => node.classList.add('is-in'))
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-in')
            observer.unobserve(entry.target)
          }
        }
      },
      { rootMargin: '0px 0px -8% 0px', threshold: 0.12 },
    )
    nodes.forEach((node) => observer.observe(node))
    return () => observer.disconnect()
  }, [])
}

const chapters: {
  key: string
  tone: Tone
  icon: ReactNode
  title: string
  lead: string
  points: string[]
  shot: string
  alt: string
}[] = [
  {
    key: 'cleanup',
    tone: 'green',
    icon: <Sparkles />,
    title: '日常清理',
    lead: '常用应用缓存、日志与 Xcode 构建缓存，一次列清楚。',
    points: ['最近 7 天内修改的内容默认保留', '保留天数可在设置中调整', '结果按类别分组，默认不勾选'],
    shot: 'cleanup',
    alt: 'Sweep 日常清理页面，按应用缓存和日志文件分组列出可清理候选',
  },
  {
    key: 'organize',
    tone: 'amber',
    icon: <Layers />,
    title: '空间整理',
    lead: '再往深处看：开发工具缓存、项目构建产物和下载的安装包。',
    points: ['项目产物需同时满足闲置期限与源码活动检查', '备份不会只按扩展名判断', '可展开每一组，逐项选择'],
    shot: 'organize',
    alt: 'Sweep 空间整理页面，展开应用缓存分组并勾选其中一项',
  },
  {
    key: 'ai',
    tone: 'violet',
    icon: <CodeXml />,
    title: 'AI 与开发',
    lead: 'Codex、Claude Code、Gemini CLI、Cursor、Ollama 等工具的数据，分开盘点。',
    points: ['会话、模型、运行环境和可重建产物各归其位', '每项标明「可清理」或「仅查看」', '支持自定义各工具的存储位置'],
    shot: 'ai',
    alt: 'Sweep AI 与开发页面，列出工作目录、node_modules、会话记录和本地模型',
  },
  {
    key: 'space',
    tone: 'blue',
    icon: <ChartPie />,
    title: '空间分析',
    lead: '目录列表与矩形图联动，一层层看清空间去了哪里。',
    points: ['一次遍历，钻取和返回不再重扫', '区分逻辑大小与部分可读的目录', '可在 Finder 中直接定位'],
    shot: 'space',
    alt: 'Sweep 空间分析页面，左侧目录列表，右侧矩形图显示各目录占用',
  },
  {
    key: 'monitor',
    tone: 'teal',
    icon: <Activity />,
    title: '状态监控',
    lead: 'CPU、内存、磁盘、网络、电池和最活跃的进程，安静地放在一页。',
    points: ['只在页面可见时每 2 秒采样', '离开页面或最小化窗口即停止', '采样失败与真实零值分开显示'],
    shot: 'monitor',
    alt: 'Sweep 状态监控页面，显示 CPU 与内存趋势、磁盘与网络吞吐、电池和进程列表',
  },
]

const tools: { icon: ReactNode; tone: Tone; title: string; text: string }[] = [
  { icon: <AppWindow />, tone: 'blue', title: '应用管理', text: '查看应用及其关联文件，卸载时个人数据默认保留。' },
  { icon: <Files />, tone: 'amber', title: '大型文件', text: '按 50 / 100 / 500 MB 阈值列出大文件。' },
  { icon: <FileClock />, tone: 'rose', title: '陈旧文件', text: '找出 90、180 或 365 天未修改的文件。' },
  { icon: <Copy />, tone: 'violet', title: '重复文件', text: '按内容比对，把重复的副本放在一起看。' },
  { icon: <Trash2 />, tone: 'rose', title: '废纸篓', text: '查看占用；永久清空需要再次确认。' },
  { icon: <Rocket />, tone: 'amber', title: '启动项目', text: '列出 LaunchAgents 与 LaunchDaemons 配置。' },
  { icon: <ShieldCheck />, tone: 'green', title: '保护清单', text: '受保护路径及其子项始终保留。' },
  { icon: <ListChecks />, tone: 'teal', title: '签名规则', text: '规则以声明式规则包提供，只接受可信签名。' },
]

const flow: { icon: ReactNode; title: string; text: string }[] = [
  { icon: <ScanSearch />, title: '扫描', text: '只读取文件信息，不运行任何清理脚本。' },
  { icon: <SquareCheck />, title: '审阅', text: '结果默认不勾选，路径、大小和原因都摊开给你看。' },
  { icon: <Eye />, title: '复核', text: '执行前再次检查文件变化、属主进程与保护清单。' },
  { icon: <Undo2 />, title: '移入废纸篓', text: '普通清理可在 Finder 中恢复，无法确认的项目会保留。' },
]

const boundaries = ['恶意软件检测', '浏览器历史清理', '软件自动更新', '温度与风扇监控', '后台自动扫描']

const buildSteps = ['git clone https://github.com/amlun/sweep.git', 'cd sweep', 'make release', 'open build/darwin-arm64/Sweep.app']

function Chapters() {
  const [active, setActive] = useState(0)
  const refs = useRef<(HTMLElement | null)[]>([])
  useEffect(() => {
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) setActive(Number((entry.target as HTMLElement).dataset.index))
        }
      },
      { rootMargin: '-45% 0px -45% 0px' },
    )
    refs.current.forEach((node) => node && observer.observe(node))
    return () => observer.disconnect()
  }, [])
  return (
    <div className="chapters">
      <div className="chapter-list">
        {chapters.map((chapter, index) => (
          <article
            key={chapter.key}
            ref={(node) => {
              refs.current[index] = node
            }}
            data-index={index}
            className={`chapter tone-${chapter.tone} ${active === index ? 'is-active' : ''}`}
          >
            <div className="chapter-head">
              <span className="badge">{chapter.icon}</span>
              <span className="chapter-no">{String(index + 1).padStart(2, '0')}</span>
            </div>
            <h3>{chapter.title}</h3>
            <p className="chapter-lead">{chapter.lead}</p>
            <ul>
              {chapter.points.map((point) => (
                <li key={point}>
                  <Check aria-hidden="true" />
                  {point}
                </li>
              ))}
            </ul>
            <div className="chapter-shot-mobile">
              <Screen name={chapter.shot} alt={chapter.alt} />
            </div>
          </article>
        ))}
      </div>
      <div className="chapter-stage" aria-hidden="true">
        <div className="stage-sticky">
          <div className={`stage-glow tone-${chapters[active].tone}`} />
          <div className="stage-frames">
            {chapters.map((chapter, index) => (
              <div key={chapter.key} className={`stage-frame ${active === index ? 'is-active' : ''}`}>
                <Screen name={chapter.shot} alt="" />
              </div>
            ))}
          </div>
          <div className="stage-progress">
            {chapters.map((chapter, index) => (
              <span key={chapter.key} className={active === index ? 'is-active' : ''}>
                {chapter.title}
              </span>
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

function BuildCard() {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(buildSteps.join('\n'))
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      setCopied(false)
    }
  }
  return (
    <div className="terminal" data-reveal>
      <div className="terminal-bar">
        <span className="screen-lights" aria-hidden="true">
          <i />
          <i />
          <i />
        </span>
        <span className="terminal-title">zsh — sweep</span>
        <button type="button" className="copy-button" onClick={copy} aria-label="复制构建命令">
          {copied ? <ClipboardCheck aria-hidden="true" /> : <Clipboard aria-hidden="true" />}
          {copied ? '已复制' : '复制'}
        </button>
      </div>
      <pre>
        {buildSteps.map((step, index) => (
          <code key={step} style={{ '--i': index } as CSSProperties}>
            <span className="prompt">$</span>
            {step}
          </code>
        ))}
      </pre>
    </div>
  )
}

function App() {
  useReveal()
  const [scrolled, setScrolled] = useState(false)
  useEffect(() => {
    const update = () => setScrolled(window.scrollY > 12)
    update()
    window.addEventListener('scroll', update, { passive: true })
    return () => window.removeEventListener('scroll', update)
  }, [])

  return (
    <div className="site">
      <header className={`topbar ${scrolled ? 'is-scrolled' : ''}`}>
        <div className="topbar-inner">
          <a className="brand" href="#top" aria-label="Sweep 首页">
            <img src="/sweep-icon.png" alt="" width={30} height={30} />
            <span>Sweep</span>
          </a>
          <nav aria-label="主导航">
            <a href="#features">功能</a>
            <a href="#safety">安全</a>
            <a href="#build">开源</a>
          </nav>
          <a className="btn btn-ghost btn-sm" href={repository} target="_blank" rel="noreferrer">
            <GitHubMark />
            GitHub
          </a>
        </div>
      </header>

      <main id="top">
        <section className="hero wrap">
          <div className="hero-copy">
            <p className="eyebrow">
              <span className="dot" /> macOS 清理与空间整理 · 开源
            </p>
            <h1>
              清理之前，
              <br />
              先<span className="ink-sweep">看清楚<svg viewBox="0 0 220 24" preserveAspectRatio="none" aria-hidden="true"><path d="M4 17C52 7 120 5 216 12" /></svg></span>。
            </h1>
            <p className="hero-lead">
              Sweep 把缓存、日志、开发工具与 AI 数据整理成一张清单。扫描只读，结果默认不勾选；你确认之后，才移入废纸篓。
            </p>
            <div className="hero-actions">
              <a className="btn btn-primary" href={repository} target="_blank" rel="noreferrer">
                <GitHubMark />
                在 GitHub 获取
                <ArrowUpRight aria-hidden="true" className="btn-arrow" />
              </a>
              <a className="btn btn-quiet" href="#features">
                看看它能做什么
                <ArrowDown aria-hidden="true" />
              </a>
            </div>
            <p className="hero-meta">MIT 许可 · 原生界面 · 从源码构建，需要 Go 1.27.3+</p>
          </div>

          <div className="hero-visual">
            <Screen name="overview" alt="Sweep 概览页面：本机储存、AI 与开发入口和最近执行结果" eager />
          </div>
        </section>

        <section className="facts wrap" aria-label="关键事实">
          {[
            ['0', '次后台自动清理', '不常驻扫描，也不会替你做决定'],
            ['7 天', '默认保留期', '最近修改的缓存与日志不会列为候选'],
            ['8', '款 AI 与开发工具', '已知布局逐一盘点，可自定义位置'],
            ['MIT', '开源许可', '代码、规则包与测试全部公开'],
          ].map(([value, label, note], index) => (
            <div className="fact" key={label} data-reveal style={{ '--d': index } as CSSProperties}>
              <strong>{value}</strong>
              <span>{label}</span>
              <small>{note}</small>
            </div>
          ))}
        </section>

        <section className="features wrap" id="features">
          <header className="section-head" data-reveal>
            <p className="kicker">功能</p>
            <h2>
              每一类文件，
              <br />
              都有自己的入口。
            </h2>
            <p>常用的先整理，需要时再往深处看。不同来源的数据分开列出，不混成一个「一键清理」。</p>
          </header>
          <Chapters />
        </section>

        <section className="toolbox wrap" aria-labelledby="toolbox-title">
          <header className="toolbox-head" data-reveal>
            <h2 id="toolbox-title">还有一些顺手的工具。</h2>
            <p>和清理页面使用同一套审阅与复核流程。</p>
          </header>
          <div className="tool-grid">
            {tools.map((tool, index) => (
              <div className={`tool tone-${tool.tone}`} key={tool.title} data-reveal style={{ '--d': index % 4 } as CSSProperties}>
                <span className="badge">{tool.icon}</span>
                <h3>{tool.title}</h3>
                <p>{tool.text}</p>
              </div>
            ))}
          </div>
        </section>

        <section className="safety" id="safety">
          <div className="wrap">
            <header className="section-head on-dark" data-reveal>
              <p className="kicker">安全</p>
              <h2>
                每一步，
                <br />
                都留有余地。
              </h2>
              <p>文件要不要清理，始终由你决定。文件发生变化、受保护或无法确认时，Sweep 选择保留。</p>
            </header>
            <ol className="flow" data-reveal>
              <svg className="flow-line" viewBox="0 0 1000 8" preserveAspectRatio="none" aria-hidden="true">
                <path d="M0 4H1000" />
              </svg>
              {flow.map((step, index) => (
                <li key={step.title} style={{ '--d': index } as CSSProperties}>
                  <span className="flow-icon">{step.icon}</span>
                  <span className="flow-no">0{index + 1}</span>
                  <h3>{step.title}</h3>
                  <p>{step.text}</p>
                </li>
              ))}
            </ol>
            <div className="boundary" data-reveal>
              <div>
                <h3>Sweep 不做的事</h3>
                <p>把边界说清楚，比承诺更多功能更重要。</p>
              </div>
              <ul>
                {boundaries.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            </div>
          </div>
        </section>

        <section className="build wrap" id="build">
          <div className="build-copy" data-reveal>
            <p className="kicker">开源</p>
            <h2>可以读的代码，可以自己构建的应用。</h2>
            <p>
              Sweep 使用 Go 与 mygo 原生界面开发，无需 cgo。规则以声明式规则包维护，测试只使用合成数据，不触碰你的个人文件。
            </p>
            <ul className="build-notes">
              <li>需要 macOS、Go 1.27.3+ 与 Apple 命令行工具</li>
              <li>本地构建为 arm64 应用，使用临时签名</li>
            </ul>
            <a className="text-link" href={repository} target="_blank" rel="noreferrer">
              阅读 README <ArrowRight aria-hidden="true" />
            </a>
          </div>
          <BuildCard />
        </section>

        <section className="closing wrap" data-reveal>
          <div className="closing-icon">
            <img src="/sweep-icon.png" alt="" width={112} height={112} />
          </div>
          <h2>先检查，再清理。</h2>
          <p>给 Mac 腾出空间，也给自己留一点确定感。</p>
          <a className="btn btn-primary" href={repository} target="_blank" rel="noreferrer">
            <GitHubMark />
            前往 GitHub
            <ArrowUpRight aria-hidden="true" className="btn-arrow" />
          </a>
        </section>
      </main>

      <footer className="footer wrap">
        <a className="brand" href="#top">
          <img src="/sweep-icon.png" alt="" width={24} height={24} />
          <span>Sweep</span>
        </a>
        <p>macOS 清理与空间整理工具</p>
        <nav aria-label="页脚">
          <a href={repository} target="_blank" rel="noreferrer">GitHub</a>
          <a href={`${repository}/blob/main/LICENSE`} target="_blank" rel="noreferrer">MIT License</a>
        </nav>
      </footer>
    </div>
  )
}

export default App
