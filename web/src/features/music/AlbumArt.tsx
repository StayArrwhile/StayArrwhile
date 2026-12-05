import { useState, type CSSProperties } from 'react'
import { urlBase } from '@/api/client'
import { coverUrl } from '@/api/music'
import { cx } from '@/components/primitives'

/** Placeholder geometry (DESIGN-SYSTEM: the mockups' art is CSS) for an
 * album the Cover Art Archive has no front cover for, or while it loads. */
const SHAPES: Array<{ a: CSSProperties; b: CSSProperties }> = [
  {
    a: { width: '120%', height: '60%', borderRadius: '999px 999px 0 0', top: '34%', left: '-10%' },
    b: { width: '120%', height: '8%', top: '22%', left: '-10%' },
  },
  {
    a: { width: '70%', height: '70%', borderRadius: '50%', top: '8%', left: '15%' },
    b: { width: '22%', height: '22%', borderRadius: '50%', top: '32%', left: '39%' },
  },
  {
    a: { width: '160%', height: '160%', borderRadius: '50%', top: '42%', left: '-30%' },
    b: { width: '160%', height: '160%', borderRadius: '50%', top: '58%', left: '-10%' },
  },
  {
    a: { width: '56%', height: '56%', borderRadius: '50%', top: '10%', left: '34%' },
    b: { width: '40%', height: '40%', borderRadius: '50%', top: '18%', left: '12%' },
  },
]

/** A square album cover from the local cache, or placeholder geometry. */
export function AlbumArt({
  albumId,
  hasCover,
  index = 0,
  dim,
  className,
}: {
  albumId: number
  hasCover: boolean
  index?: number
  /** Desaturated (a missing album, as drawn). */
  dim?: boolean
  className?: string
}) {
  const [failed, setFailed] = useState(false)
  const shape = SHAPES[index % SHAPES.length] ?? SHAPES[0]!
  return (
    <span
      aria-hidden="true"
      className={cx(
        'absolute inset-0 block overflow-hidden bg-hero',
        dim && 'brightness-[0.6] saturate-[0.2]',
        className,
      )}
    >
      {hasCover && !failed ? (
        <img
          src={coverUrl(urlBase(), albumId)}
          alt=""
          loading="lazy"
          onError={() => setFailed(true)}
          className="absolute inset-0 h-full w-full object-cover"
        />
      ) : (
        <>
          <span className="absolute block bg-brass/70" style={shape.a} />
          <span className="absolute block border-2 border-text/60" style={shape.b} />
        </>
      )}
    </span>
  )
}
