import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Decision } from '@/api/films'
import { ReleaseTable } from './ReleaseTable'

const row = (guid: string, title: string, code: string, message: string) =>
  ({
    candidate: {
      guid,
      title,
      indexer: 'Harbour',
      indexerId: 1,
      protocol: 'torrent',
      publishDate: '2026-12-01T10:00:00Z',
      seeders: 40,
      size: 400 << 20,
      grabs: 3,
    },
    quality: { name: 'FLAC' },
    formats: [],
    score: 0,
    recommended: false,
    pendingUntil: '0001-01-01T00:00:00Z',
    fallback: false,
    rejections: [{ code, message, permanent: true }],
  }) as unknown as Decision

describe('the release table', () => {
  // Item 158 Q-4: a reissue whose year could be any of the artist's
  // same-titled albums isn't grabbed by itself, but the owner knows which
  // album it is, so Override stays open; a release for another title doesn't.
  it('leaves Override open for a release it can only not place', async () => {
    const onGrab = vi.fn()
    const unsure = row(
      'a',
      'Peter Gabriel - Peter Gabriel (2010 Remaster) [FLAC]',
      'ambiguous_item',
      "Released 2010, and Peter Gabriel has 4 albums called Peter Gabriel (1977, 1978, 1980, 1982): can't tell which this is. Override takes it for this one",
    )
    const other = row(
      'b',
      'Peter Gabriel - So (1986) [FLAC]',
      'unknown_item',
      'Couldn\'t match "So" to the album Peter Gabriel',
    )
    render(
      <ReleaseTable
        decisions={[unsure, other]}
        loading={false}
        now={Date.parse('2026-12-02T10:00:00Z')}
        grabbedGuid={null}
        onGrab={onGrab}
      />,
    )
    const take = screen.getByRole('button', { name: /^Override: Peter Gabriel - Peter Gabriel/ })
    expect(take).toHaveProperty('disabled', false)
    expect(screen.getByRole('button', { name: /^Override: Peter Gabriel - So/ })).toHaveProperty(
      'disabled',
      true,
    )
    expect(screen.getByText(/can't tell which this is/)).toBeTruthy()
    await userEvent.click(take)
    expect(onGrab).toHaveBeenCalledWith(unsure)
  })

  // A size the indexer didn't give, or gave in words that couldn't be read,
  // says so rather than "0 B", with the reason it isn't taken by itself.
  it('says when a release size is unknown', () => {
    const known = row('k', 'Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX', 'size_unknown', '')
    known.rejections = []
    const unknown = row(
      'u',
      'Northlight.2024.1080p.BluRay.x264-SPARKS',
      'size_unknown',
      "Size unknown: Harbour gave no size that could be read, so it can't be checked against the size limits for Bluray-1080p",
    )
    unknown.candidate.size = 0
    render(
      <ReleaseTable
        decisions={[known, unknown]}
        loading={false}
        now={Date.parse('2026-12-02T10:00:00Z')}
        grabbedGuid={null}
        onGrab={vi.fn()}
      />,
    )
    expect(screen.getAllByText('size unknown')).toHaveLength(1)
    expect(screen.getByText('419.4 MB')).toBeTruthy()
    expect(screen.getByText(/can't be checked against the size limits/)).toBeTruthy()
  })
})
