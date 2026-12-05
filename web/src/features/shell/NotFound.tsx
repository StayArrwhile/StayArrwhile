import { Link } from '@tanstack/react-router'
import { buttonClass, Logo, Wordmark } from '@/components/primitives'

export function NotFound() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-5 bg-bg p-6 text-center text-text">
      <span className="flex items-center gap-2.5">
        <Logo />
        <Wordmark />
      </span>
      <h1 className="type-display m-0 text-5xl">Off the chart</h1>
      <p className="m-0 max-w-[480px] text-[15px] leading-normal text-text-2">
        There’s no page at this address. It may have moved, or the link was mistyped.
      </p>
      <Link to="/" className={buttonClass('primary', 'lg')}>
        Back to Home
      </Link>
    </main>
  )
}
