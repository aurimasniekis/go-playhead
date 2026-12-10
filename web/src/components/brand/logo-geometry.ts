/**
 * Geometry of the PlayHead mark, on a 32 × 32 grid: a rounded play triangle
 * whose left edge is a vertical "playhead" bar, a thin line with a small round
 * cap on top. Shared by the Logo component and scripts/gen-icons.mjs so the
 * favicon and PWA icons are the same drawing. Colours are passed in; none live
 * here.
 */
export const LOGO = {
  size: 32,
  stroke: 2,
  /** x of the playhead bar, which is also the triangle's left edge. */
  barX: 9,
  barTop: 5.5,
  barBottom: 27,
  capR: 2.5,
  triTop: 10,
  triBottom: 24,
  triTipX: 26,
  triTipY: 17,
} as const

const L = LOGO

/** The play triangle; the round line join gives it soft corners. */
export const trianglePath = `M ${L.barX} ${L.triTop} L ${L.triTipX} ${L.triTipY} L ${L.barX} ${L.triBottom} Z`
/** The playhead bar. */
export const barPath = `M ${L.barX} ${L.barTop} L ${L.barX} ${L.barBottom}`

export interface MarkColours {
  from: string
  to: string
}

/**
 * markSvgBody returns the mark's SVG elements (defs + shapes) for a 32 × 32
 * viewBox, for string-built SVGs such as the favicon and PWA icons.
 */
export function markSvgBody(c: MarkColours, id = 'playhead'): string {
  return [
    `<defs>`,
    `<linearGradient id="${id}-stroke" x1="4" y1="28" x2="28" y2="4" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="${c.from}"/><stop offset="1" stop-color="${c.to}"/></linearGradient>`,
    `<linearGradient id="${id}-fill" x1="9" y1="24" x2="26" y2="10" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="${c.from}" stop-opacity="0.12"/><stop offset="1" stop-color="${c.to}" stop-opacity="0.4"/></linearGradient>`,
    `</defs>`,
    `<path d="${trianglePath}" fill="url(#${id}-fill)" stroke="url(#${id}-stroke)" stroke-width="${L.stroke}" stroke-linejoin="round"/>`,
    `<path d="${barPath}" fill="none" stroke="url(#${id}-stroke)" stroke-width="${L.stroke}" stroke-linecap="round"/>`,
    `<circle cx="${L.barX}" cy="${L.barTop}" r="${L.capR}" fill="url(#${id}-stroke)"/>`,
  ].join('')
}
