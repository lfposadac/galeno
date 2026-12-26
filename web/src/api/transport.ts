// Por dónde salen las peticiones. En la demo pública (VITE_DEMO=true) las
// responde una API en el navegador con datos ficticios (src/demo); en un build
// normal esta rama no existe: Vite reemplaza la variable y descarta el import.
export const send: typeof fetch =
  import.meta.env.VITE_DEMO === 'true'
    ? (input, init) => import('../demo/server').then((m) => m.demoFetch(new Request(input, init)))
    : (input, init) => fetch(input, init)
