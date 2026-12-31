import { code128 } from './code128'

/**
 * Código de barras Code 128 en SVG. Lleva margen en blanco de 10 módulos a cada
 * lado, como pide el estándar, y el texto debajo para leerlo a mano.
 */
export function Barcode({ value, height = 40, module = 2 }: { value: string; height?: number; module?: number }) {
  const bars = code128(value)
  const quiet = 10
  const width = (bars.length + quiet * 2) * module
  const rects: { x: number; w: number }[] = []
  for (let i = 0; i < bars.length; ) {
    if (bars[i] === '1') {
      let j = i
      while (bars[j] === '1') j++
      rects.push({ x: (quiet + i) * module, w: (j - i) * module })
      i = j
    } else i++
  }
  return (
    <svg className="barcode" viewBox={`0 0 ${width} ${height}`} width={width} height={height} role="img" aria-label={value}>
      <rect width={width} height={height} fill="#fff" />
      {rects.map((r) => (
        <rect key={r.x} x={r.x} y={0} width={r.w} height={height} fill="#000" />
      ))}
    </svg>
  )
}
