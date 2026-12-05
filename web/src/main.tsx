import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { urlBase } from './api/client'
import { App } from './app/App'
import './styles/index.css'

const el = document.getElementById('root')
if (!el) throw new Error('missing #root')
createRoot(el).render(
  <StrictMode>
    <App />
  </StrictMode>,
)

// Installable app (PWA): the service worker keeps the app shell for when
// the server is unreachable. Not in development, where Vite serves the app.
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    const base = urlBase()
    navigator.serviceWorker.register(`${base}/sw.js`, { scope: `${base}/` }).catch(() => undefined)
  })
}
