// SPDX-License-Identifier: AGPL-3.0-or-later
import { t } from '../lib/i18n'

const load = (src: string) =>
  new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error(t('look:cannotRead')))
    img.src = src
  })

/** Cuts the middle of a picture to a size and returns it as a data address. */
export async function cropTo(src: string, width: number, height: number, type: 'image/png' | 'image/jpeg') {
  const img = await load(src)
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx || !img.naturalWidth || !img.naturalHeight) throw new Error(t('look:cannotRead'))
  const scale = Math.max(width / img.naturalWidth, height / img.naturalHeight)
  const w = img.naturalWidth * scale
  const h = img.naturalHeight * scale
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(img, (width - w) / 2, (height - h) / 2, w, h)
  return canvas.toDataURL(type, 0.85)
}

/** The same for a file from this device. */
export async function cropFile(file: File, width: number, height: number, type: 'image/png' | 'image/jpeg') {
  const url = URL.createObjectURL(file)
  try {
    return await cropTo(url, width, height, type)
  } finally {
    URL.revokeObjectURL(url)
  }
}

/** The part of a data address that the server wants. */
export const base64 = (dataUrl: string) => dataUrl.slice(dataUrl.indexOf(',') + 1)
