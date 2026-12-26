// Avatar palette — deterministic color pairs per operator id (same id, same color).
const PALETTES: [string, string][] = [
  ['#6CA9A8', '#11211c'], // teal
  ['#E8C07A', '#3a2a06'], // warm
  ['#8b5cf6', '#ffffff'], // violet
  ['#5F636C', '#ffffff'], // muted
]

export function avatarPalette(id: string): [string, string] {
  let h = 0
  for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) >>> 0
  return PALETTES[h % PALETTES.length]
}

export function avatarLetter(name: string): string {
  return name.trim().charAt(0).toUpperCase() || '·'
}
