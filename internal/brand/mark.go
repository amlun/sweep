// Package brand shares the lightweight Sweep mark between the UI and app icon.
package brand

// The mark is a tapered brush sweep on a muted gray-green squircle: a soft
// green glow sits behind the stroke, a lighter bristle stroke follows it and
// the sweep throws off a sparkle and fading particles. Everything is vector
// (gradients and opacity only, no filters) so it stays crisp from the 22px
// sidebar lockup up to the 1024px app icon.
const markDefs = `<defs>
    <linearGradient id="sweep-bg" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#6E7873"/>
      <stop offset="1" stop-color="#4A534F"/>
    </linearGradient>
    <radialGradient id="sweep-glow" cx="0.40" cy="0.62" r="0.62">
      <stop offset="0" stop-color="#30D158" stop-opacity="0.22"/>
      <stop offset="0.55" stop-color="#30D158" stop-opacity="0.08"/>
      <stop offset="1" stop-color="#30D158" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="sweep-rim" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#FFFFFF" stop-opacity="0.28"/>
      <stop offset="0.35" stop-color="#FFFFFF" stop-opacity="0.06"/>
      <stop offset="1" stop-color="#FFFFFF" stop-opacity="0.04"/>
    </linearGradient>
    <linearGradient id="sweep-stroke" x1="0.22" y1="0.78" x2="0.78" y2="0.26">
      <stop offset="0" stop-color="#1DB954"/>
      <stop offset="0.55" stop-color="#34D86A"/>
      <stop offset="1" stop-color="#D8FFE8"/>
    </linearGradient>
    <linearGradient id="sweep-bristle" x1="0.3" y1="0.85" x2="0.75" y2="0.45">
      <stop offset="0" stop-color="#34D86A" stop-opacity="0.8"/>
      <stop offset="1" stop-color="#B9F6D0" stop-opacity="0.2"/>
    </linearGradient>
  </defs>`

const markBody = `<rect x="0" y="0" width="1024" height="1024" rx="228" fill="url(#sweep-bg)"/>
  <rect x="0" y="0" width="1024" height="1024" rx="228" fill="url(#sweep-glow)"/>
  <rect x="5" y="5" width="1014" height="1014" rx="223" fill="none" stroke="url(#sweep-rim)" stroke-width="5"/>
  <path d="M 388 820 Q 528 652 748 506 Q 556 676 428 846 A 24 24 0 0 1 388 820 Z" fill="url(#sweep-bristle)"/>
  <path d="M 253 719 Q 410 470 770 300 Q 460 540 327 765 A 44 44 0 0 1 253 719 Z" fill="url(#sweep-stroke)"/>
  <path d="M 812 168 C 819 226 832 239 890 246 C 832 253 819 266 812 324 C 805 266 792 253 734 246 C 792 239 805 226 812 168 Z" fill="#E9FFF2"/>
  <circle cx="882" cy="362" r="17" fill="#34D86A" opacity="0.92"/>
  <circle cx="926" cy="418" r="10" fill="#34D86A" opacity="0.55"/>
  <circle cx="700" cy="206" r="11" fill="#8AF0B4" opacity="0.7"/>
  <circle cx="642" cy="164" r="6" fill="#8AF0B4" opacity="0.4"/>`

// LogoSVG is the shared Sweep artwork in a 1024 by 1024 coordinate space,
// drawn edge to edge for in-app use.
const LogoSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  ` + markDefs + `
  ` + markBody + `
</svg>`

// AppIconSVG places the same mark on the macOS icon grid: an 824px body
// inset by 100px with a layered, filter-free contact shadow.
const AppIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  ` + markDefs + `
  <rect x="76" y="110" width="872" height="872" rx="208" fill="#000000" opacity="0.018"/>
  <rect x="84" y="112" width="856" height="856" rx="200" fill="#000000" opacity="0.028"/>
  <rect x="92" y="114" width="840" height="840" rx="193" fill="#000000" opacity="0.045"/>
  <rect x="100" y="116" width="824" height="824" rx="185" fill="#000000" opacity="0.08"/>
  <g transform="translate(100 100) scale(0.8046875)">
  ` + markBody + `
  </g>
</svg>`

// WebIconSVG is the same chosen artwork drawn full-bleed for the website.
// The canvas is filled so dropping alpha cannot turn the corners black.
const WebIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">
  ` + markDefs + `
  <rect width="1024" height="1024" fill="#5C6662"/>
  ` + markBody + `
</svg>`
