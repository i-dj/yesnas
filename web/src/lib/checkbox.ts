import { cn } from './cn'

/** The look of every checkbox: a rounded square, filled blue with a white check when on. Also drawn inside larger pickable cards */
export const checkBox = (on: boolean, onImage = false) =>
  cn(
    'flex shrink-0 items-center justify-center rounded-[5px] border-[1.5px] transition-colors',
    onImage ? 'size-5' : 'size-[18px]',
    on ? 'border-accent bg-accent text-white' : onImage ? 'border-white/80 bg-black/35 hover:border-white' : 'border-dash bg-tint/[0.03] hover:border-sub',
  )
