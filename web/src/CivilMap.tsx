import { useEffect, useRef } from 'react'
import * as maplibregl from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import type { Board, Job, Point } from './civil-data'

export default function CivilMap({
  board,
  jobs,
  manager,
  choose,
  point,
}: {
  board: Board
  jobs: Job[]
  manager: boolean
  choose: (id: string) => void
  point?: Point
}) {
  const host = useRef<HTMLDivElement>(null)
  const pins = jobs.filter((j) => j.Lat || j.Lon).map((j) => ({ lat: j.Lat, lon: j.Lon, id: j.ID, title: j.Subject }))
  const positions = manager
    ? Object.entries(board.shifts)
        .filter(([, s]) => s.GPS && s.Duty !== 'Off Duty')
        .map(([name, s]) => ({ name, p: s.GPS! }))
    : point
      ? [{ name: 'You', p: point }]
      : []
  const key = JSON.stringify([pins, positions.map((v) => [v.name, v.p.Lat.toFixed(3), v.p.Lon.toFixed(3)])])
  useEffect(() => {
    if (!host.current || !board.tiles) return
    const map = new maplibregl.Map({
      container: host.current,
      center: [-98, 47.5],
      zoom: 5,
      style: {
        version: 8,
        sources: {
          base: {
            type: 'raster',
            tiles: [location.origin + '/api/' + (manager ? '' : 'civil/') + 'tiles/{z}/{x}/{y}'],
            tileSize: 256,
            maxzoom: 16,
            attribution: board.attribution,
          },
        },
        layers: [{ id: 'base', source: 'base', type: 'raster' }],
      },
    })
    const bounds = new maplibregl.LngLatBounds()
    for (const p of pins) {
      const m = new maplibregl.Marker({ color: '#bc8513' }).setLngLat([p.lon, p.lat]).addTo(map)
      m.getElement().title = p.title
      m.getElement().onclick = () => choose(p.id)
      bounds.extend([p.lon, p.lat])
    }
    for (const { name, p } of positions) {
      new maplibregl.Marker({ color: '#2563eb' })
        .setLngLat([p.Lon, p.Lat])
        .setPopup(new maplibregl.Popup().setText(name))
        .addTo(map)
      bounds.extend([p.Lon, p.Lat])
    }
    if (!bounds.isEmpty()) map.fitBounds(bounds, { padding: 40, maxZoom: 14, duration: 0 })
    map.addControl(new maplibregl.NavigationControl())
    return () => map.remove()
  }, [key, manager, board.tiles])
  return (
    <section className="panel">
      <div className="panel-head">
        Route overview · {pins.length} of {jobs.length} jobs mapped
      </div>
      {board.tiles ? <div className="h-72" ref={host} /> : <p>Map tiles unavailable</p>}
      <div className="p-2 text-xs text-slate-400">
        Gold pins open jobs. Blue pins show reported positions. Addresses without coordinates still have navigation
        links.
      </div>
    </section>
  )
}
