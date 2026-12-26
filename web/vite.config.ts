import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

// En desarrollo la consola llama a la API por el mismo origen (/v1 → :8080),
// así no hace falta CORS. En producción se sirve detrás del mismo dominio.
export default defineConfig({
  // BASE_PATH: carpeta de la demo en GitHub Pages (/galeno/).
  base: process.env.BASE_PATH ?? '/',
  plugins: [react()],
  server: { port: 5173, proxy: { '/v1': 'http://localhost:8080', '/healthz': 'http://localhost:8080' } },
  preview: { port: 4173, proxy: { '/v1': 'http://localhost:8080' } },
  build: { sourcemap: false },
  test: { environment: 'jsdom', include: ['src/**/*.test.{ts,tsx}'] },
})
