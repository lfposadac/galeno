import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, HashRouter } from 'react-router'
import { App } from './App'
import { ApiError } from './api/client'
import './styles.css'

const queries = new QueryClient({
  defaultOptions: {
    queries: {
      // Datos clínicos: nada de reintentos ante 4xx ni caché larga.
      retry: (n, err) => !(err instanceof ApiError && err.status < 500) && n < 2,
      staleTime: 30_000,
      refetchOnWindowFocus: false,
    },
  },
})

// La demo vive en una carpeta de GitHub Pages, que no reescribe rutas: ahí
// las rutas van después de #.
const Router = import.meta.env.VITE_DEMO === 'true' ? HashRouter : BrowserRouter

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queries}>
      <Router>
        <App />
      </Router>
    </QueryClientProvider>
  </StrictMode>,
)
