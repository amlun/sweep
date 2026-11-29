import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'

const deploymentURL = process.env.VITE_SITE_URL || process.env.VERCEL_URL
const deploymentOrigin = deploymentURL
  ? new URL(deploymentURL.startsWith('http') ? deploymentURL : `https://${deploymentURL}`).origin
  : ''

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'sweep-open-graph-image',
      transformIndexHtml(html) {
        if (!deploymentOrigin) return html
        return html.replace(
          'content="/images/overview-dark.png"',
          `content="${deploymentOrigin}/images/overview-dark.png"`,
        )
      },
    },
  ],
  resolve: {
    alias: {
      '@': `${import.meta.dirname}/src`,
    },
  },
})
