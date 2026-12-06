// node --test tools/ci   (CI's Quick tier runs these)
// tools/ci/docs-check.mjs: the documentation's links, anchors and pictures.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { test } from 'node:test'
import { anchorsOf, checkFile, checkRepo, linksOf, repoAt, slug } from './docs-check.mjs'

test("anchors as GitHub makes them: lower case, punctuation gone, repeats numbered, and HTML's own", () => {
  assert.equal(slug("Where Quick runs: the repo's variable"), 'where-quick-runs-the-repos-variable')
  const a = anchorsOf('# Set up, build and run\n## The `make` targets\n## Notes\n## Notes\n```\n# not a heading\n```\n<a id="kept"></a>\n')
  assert.deepEqual([...a].sort(), ['kept', 'notes', 'notes-1', 'set-up-build-and-run', 'the-make-targets'])
})

test('links and pictures, with their lines; code is skipped', () => {
  const md = ['[a](x.md#y) and `[not](a link)`', '![A ship](assets/s.png)', '```', '[no](code.md)', '```', '[ref]: docs/r.md', '<img src="i.png" alt=""> <a href="h.md">h</a>', '<source srcset="a.webp 1x, b.webp 2x">'].join('\n')
  assert.deepEqual(
    linksOf(md).map((l) => [l.line, l.kind, l.url, l.alt]),
    [
      [1, 'link', 'x.md#y', undefined],
      [2, 'picture', 'assets/s.png', 'A ship'],
      [6, 'link', 'docs/r.md', undefined],
      [7, 'link', 'h.md', undefined],
      [7, 'picture', 'i.png', ''],
      [8, 'source', 'a.webp', undefined],
      [8, 'source', 'b.webp', undefined],
    ],
  )
})

// A small repo on disk: what each kind of link finds.
function fixture(files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-check-'))
  for (const [p, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, p)), { recursive: true })
    fs.writeFileSync(path.join(root, p), text)
  }
  return root
}

test('every finding: a missing file, another case, a missing heading, a picture with no alt text, a climb out', () => {
  const root = fixture({
    'README.md': '# StayArrwhile\n## Install\n',
    'docs/Guide.md': '# Guide\n',
    'assets/hero.png': 'png',
    'docs/x.md': [
      '[fine](../README.md#install) [fine](Guide.md) [fine](../assets/hero.png) [fine](#here) [fine](https://example.org/x)',
      '## Here',
      '[a](../README.md#nope)',
      '![](../assets/hero.png)',
      '<img src="../assets/hero.png">',
      '[b](guide.md)',
      '[c](missing.md)',
      '[d](../../issues) [fine](../../../issues/1)',
      '[e](../../../../../x)',
      '[f](#elsewhere)',
    ].join('\n'),
  })
  const repo = repoAt(root)
  const md = fs.readFileSync(path.join(root, 'docs/x.md'), 'utf8')
  assert.deepEqual(
    checkFile('docs/x.md', md, repo).map((p) => `${p.line}: ${p.what}`),
    [
      '3: no heading for #nope in README.md',
      '4: a picture with no alt text (../assets/hero.png)',
      '5: a picture with no alt text (../assets/hero.png)',
      "6: the case differs from the file's, which GitHub treats as another file (guide.md)",
      '7: no such file (missing.md)',
      '8: no such page of the repository (../../issues)',
      '9: climbs out of the repository (../../../../../x)',
      '10: no heading for #elsewhere in docs/x.md',
    ],
  )
  assert.equal(checkRepo(root).length, 8)
  fs.rmSync(root, { recursive: true, force: true })
})

test("this repo's Markdown passes", () => {
  assert.deepEqual(checkRepo(path.join(import.meta.dirname, '..', '..')), [])
})
