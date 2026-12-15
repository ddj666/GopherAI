import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource/noto-sans-sc/400.css'
import '@fontsource/noto-sans-sc/700.css'
import '@fontsource/barlow-condensed/800.css'
import '@fontsource/jetbrains-mono/400.css'
import { AppProviders } from './app/providers'
import { AppRoutes } from './app/router'
import './styles/global.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AppProviders><AppRoutes /></AppProviders>
  </StrictMode>,
)
