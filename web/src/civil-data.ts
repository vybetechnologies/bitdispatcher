export type Point = { Lat: number; Lon: number; Accuracy: number; At: string }
export type Entry = {
  Key: string
  Kind: string
  Job?: string
  User?: string
  By?: string
  At?: string
  Note?: string
  Result?: string
  Minutes?: number
  Captured?: string
  GPS?: Point
  Photo?: string
  Miles?: number
  Fuel?: number
  Details?: Partial<Job>
  Revision?: number
}
export type Job = {
  ID: string
  Assigned: string
  IntakeID?: string
  Client?: string
  Documents?: string[]
  Caption: string
  Number: string
  Court: string
  Document: string
  Deadline: string
  Priority: string
  Subject: string
  DOB: string
  Home: string
  Work: string
  Other: string
  Vehicle: string
  Instructions: string
  Safety: string
  Tasks: string
  Photo: string
  Lat: number
  Lon: number
  Fee: number
  Commission: number
  Status: string
  Revision: number
  History: Entry[]
}
export type Shift = { Duty: string; Alert: string; Due: string; Job: string; GPS?: Point; History: Entry[] }
export type Board = {
  staff: Record<string, string>
  jobs: Job[]
  shifts: Record<string, Shift>
  username: string
  admin: boolean
  supervisor: boolean
  tiles: boolean
  attribution: string
}
export type Send = (e: Partial<Entry> & { Kind: string }) => Promise<boolean>
export const stamp = (s?: string) => (s && !s.startsWith('0001') ? new Date(s).toLocaleString() : '')
export const money = (n: number) => n.toLocaleString('en-US', { style: 'currency', currency: 'USD' })
export const pointLabel = (p?: Point) =>
  p ? p.Lat.toFixed(5) + ', ' + p.Lon.toFixed(5) + ' ±' + Math.round(p.Accuracy) + ' m · ' + stamp(p.At) : 'No GPS fix'
export function miles(j: Job, p?: Point) {
  if (!p || (!j.Lat && !j.Lon)) return Infinity
  const rad = Math.PI / 180
  return (
    7918 *
    Math.asin(
      Math.sqrt(
        Math.sin(((j.Lat - p.Lat) * rad) / 2) ** 2 +
          Math.cos(j.Lat * rad) * Math.cos(p.Lat * rad) * Math.sin(((j.Lon - p.Lon) * rad) / 2) ** 2,
      ),
    )
  )
}
export async function photo(file?: File) {
  if (!file) return ''
  const bmp = await createImageBitmap(file)
  const c = document.createElement('canvas')
  const scale = Math.min(1, 1500 / Math.max(bmp.width, bmp.height))
  c.width = bmp.width * scale
  c.height = bmp.height * scale
  c.getContext('2d')!.drawImage(bmp, 0, 0, c.width, c.height)
  bmp.close()
  for (const q of [0.85, 0.7, 0.55, 0.4, 0.25]) {
    const value = c.toDataURL('image/jpeg', q)
    if (value.length < 349000) return value
  }
  throw Error('Choose a smaller image')
}
export const endpoint = (manager: boolean) => (manager ? '/civil/manage' : '/civil/jobs')
export function fresh(p?: Point) {
  return p && Date.now() - Date.parse(p.At) < 90000 ? p : undefined
}
export function sessionName() {
  try {
    return JSON.parse(localStorage.getItem('bd.me') || '{}')?.username || ''
  } catch {
    return ''
  }
}
