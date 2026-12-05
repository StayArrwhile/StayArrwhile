import createClient from 'openapi-fetch'
import type { components, paths } from './schema'

export type Schemas = components['schemas']
export type Problem = Schemas['Problem']

/** URL base injected by the Go server (<meta name="stayarr-base">), e.g. "/stay". */
export function urlBase(): string {
  if (typeof document === 'undefined') return ''
  return document.querySelector<HTMLMetaElement>('meta[name="stayarr-base"]')?.content ?? ''
}

export const api = createClient<paths>({ baseUrl: `${urlBase()}/api/v1`, credentials: 'same-origin' })

/** An API error carrying the server's plain-words problem. */
export class ApiError extends Error {
  readonly status: number
  readonly problem: Problem

  constructor(status: number, problem: Partial<Problem> | undefined) {
    const p: Problem = {
      status,
      title: problem?.title ?? 'Something went wrong',
      detail: problem?.detail ?? `The server answered ${status}.`,
      fix: problem?.fix ?? 'Try again in a moment.',
      fields: problem?.fields,
      retryAt: problem?.retryAt,
      step: problem?.step,
    }
    super(p.detail)
    this.name = 'ApiError'
    this.status = status
    this.problem = p
  }

  /** Message for one field, if the server flagged it. */
  field(name: string): string | undefined {
    return this.problem.fields?.find((f) => f.field === name)?.message
  }
}

/** Turn an openapi-fetch result into data or a thrown ApiError. */
export async function unwrap<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let res: { data?: T; error?: unknown; response: Response }
  try {
    res = await p
  } catch {
    throw new ApiError(0, {
      title: "Can't reach StayArrwhile",
      detail: 'The server did not answer.',
      fix: 'Check that StayArrwhile is running, then try again.',
    })
  }
  if (!res.response.ok) {
    throw new ApiError(res.response.status, (res.error as Partial<Problem>) ?? undefined)
  }
  return res.data as T
}
