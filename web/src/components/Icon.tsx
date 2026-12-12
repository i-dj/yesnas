import { memo } from 'react'

type Props = {
  d: string
  size?: number
  stroke?: number
  className?: string
  fill?: boolean
}

/** Single-path line icon */
export const Icon = memo(function Icon({ d, size = 20, stroke = 1.6, className, fill = false }: Props) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill={fill ? 'currentColor' : 'none'}
      stroke={fill ? 'none' : 'currentColor'}
      strokeWidth={stroke}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d={d} />
    </svg>
  )
})
