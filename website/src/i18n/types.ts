export type Locale = 'zh' | 'en'

export type SceneId = 'overview' | 'space' | 'cleanup' | 'organize' | 'ai' | 'monitor'

export type ToolId =
  | 'apps'
  | 'large'
  | 'stale'
  | 'duplicates'
  | 'trash'
  | 'launch'
  | 'protect'
  | 'rules'

type SceneCopy = { title: string; tabLabel: string; alt: string; caption: string }
type ToolCopy = { title: string; detail: string }

export type Messages = {
  meta: {
    title: string
    description: string
    ogTitle: string
    ogDescription: string
  }
  noscript: {
    title: string
    body: string
    download: string
    overviewAlt: string
  }
  lang: {
    switcher: string
    zh: string
    en: string
  }
  brand: {
    home: string
  }
  nav: {
    main: string
    features: string
    safety: string
    download: string
    footer: string
  }
  hero: {
    titleBefore: string
    /** Separator between titleBefore and titleHighlight when they share a line. */
    titleJoin: string
    titleHighlight: string
    body: string
    bodyLine2: string
    /** Separator between body and bodyLine2 when the line break is hidden. */
    bodyJoin: string
    download: string
    example: string
  }
  gallery: {
    label: string
    features: string
    prev: string
    next: string
    choose: string
    enlarge: string
    enlargeShort: string
    viewLargeSuffix: string
    unavailable: string
  }
  scenes: Record<SceneId, SceneCopy>
  review: {
    title: string
    alt: string
    label: string
    headingBefore: string
    /** Separator between headingBefore and headingAfter when the line break is hidden. */
    headingJoin: string
    headingAfter: string
    body1: string
    body2: string
    viewLarge: string
    caption: string
  }
  tools: {
    title: string
    boundaries: string
  } & Record<ToolId, ToolCopy>
  download: {
    title: string
    body: string
    bodyLine2: string
    apple: string
    intel: string
    notarized: string
    releases: string
  }
  source: {
    summary: string
    body: string
    copy: string
    copied: string
    copyFailed: string
  }
  viewer: {
    demo: string
    fit: string
    zoom: string
    close: string
    shotSuffix: string
  }
}
