const paths = {
  menu: 'M3 5h18v14H3zM10 5v14',
  add: 'M4 12h16M12 4v16',
  search: 'M16 16l5 5M18 10a8 8 0 1 1-16 0 8 8 0 1 1 16 0',
  edit: 'M4 20h4L21 7l-4-4L4 16zM14 6l4 4',
  sync: 'M21 4v6h-6M3 20v-6h6M21 10a9 9 0 0 0-16-4M3 14a9 9 0 0 0 16 4',
  layers: 'M2 8l10-6 10 6-10 6zM2 12l10 6 10-6M2 16l10 6 10-6',
  exit: 'M10 3H4v18h6M9 12h13l-5-5m5 5-5 5',
  down: 'M6 9l6 6 6-6',
  file: 'M5 2h9l5 5v15H5zM14 2v6h5M9 12h6M9 16h5',
  folder: 'M2 5h8l2 3h10v12H2zM2 10h20',
  image: 'M3 3h18v18H3zM3 17l6-6 5 5 3-3 4 4M17 8a1.5 1.5 0 1 1-3 0 1.5 1.5 0 1 1 3 0',
  send: 'M12 21V3M4 11l8-8 8 8',
  stop: 'M6 6h12v12H6z',
  graph: 'M3 3h6v6H3zM15 15h6v6h-6zM3 15h6v6H3zM6 9v6m0-3h12v3',
  close: 'M5 5l14 14M19 5 5 19',
  copy: 'M8 8h13v13H8zM16 5V3H3v13h2',
  check: 'M4 12l5 5L20 6',
  motion: 'M3 7h4m5 0h9M3 17h9m5 0h4M9.5 4.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 1 1 0-5m5 10a2.5 2.5 0 1 1 0 5 2.5 2.5 0 1 1 0-5',
}

export function AppIcon({ name, size = 18 }: { name: keyof typeof paths; size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" focusable="false"
    fill={name === 'stop' ? 'currentColor' : 'none'} stroke="currentColor" strokeWidth="1.5"
    strokeLinejoin="round" strokeLinecap="round"><path d={paths[name]} /></svg>
}
