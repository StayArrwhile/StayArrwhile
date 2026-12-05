#!/usr/bin/env node
// Extracts parser corpus cases from Sonarr's and Radarr's NUnit parser
// fixtures (GPL-3.0, see testdata/parser/README.md).
//
//   node tools/corpus/extract-arr.mjs radarr <Radarr>/src/NzbDrone.Core.Test/ParserTests > testdata/parser/radarr.jsonl
//   node tools/corpus/extract-arr.mjs sonarr <Sonarr>/src/NzbDrone.Core.Test/ParserTests > testdata/parser/sonarr.jsonl
//
// The C# files are read as text, never built or run. Each [TestCase(...)]
// becomes one corpus line whose expectations come from the test method it
// feeds (the MAP below); methods we don't map are skipped, and a summary of
// what was kept goes to stderr.
import { readFileSync, readdirSync } from 'node:fs'
import { join, basename } from 'node:path'

const [app, dir] = process.argv.slice(2)
if (!['radarr', 'sonarr'].includes(app) || !dir) {
  console.error('usage: extract-arr.mjs radarr|sonarr <ParserTests dir>')
  process.exit(2)
}
const kind = app === 'radarr' ? 'film' : 'tv'

// ---- a small C# literal reader -------------------------------------------

function readArgs(src, i) {
  // src[i] is just after "TestCase(". Returns [args, indexAfterClose].
  const args = []
  let depth = 0
  let cur = ''
  const flush = () => {
    const t = cur.trim()
    if (t !== '') args.push(t)
    cur = ''
  }
  while (i < src.length) {
    const c = src[i]
    if (c === '"' || (c === '@' && src[i + 1] === '"')) {
      const [lit, end] = readString(src, i)
      cur += JSON.stringify(lit) // keep as a JSON string token
      i = end
      continue
    }
    if (c === '(' || c === '{' || c === '[') depth++
    if (c === ')' || c === '}' || c === ']') {
      if (depth === 0 && c === ')') {
        flush()
        return [args, i + 1]
      }
      depth--
    }
    if (c === ',' && depth === 0) {
      flush()
      i++
      continue
    }
    cur += c
    i++
  }
  throw new Error('unterminated TestCase')
}

function readString(src, i) {
  let out = ''
  if (src[i] === '@') {
    i += 2
    for (;;) {
      if (src[i] === '"' && src[i + 1] === '"') {
        out += '"'
        i += 2
      } else if (src[i] === '"') {
        return [out, i + 1]
      } else out += src[i++]
    }
  }
  i++
  for (;;) {
    const c = src[i]
    if (c === '"') return [out, i + 1]
    if (c === '\\') {
      const n = src[i + 1]
      const simple = { n: '\n', t: '\t', r: '\r', '0': '\0', '\\': '\\', '"': '"', "'": "'" }
      if (n in simple) {
        out += simple[n]
        i += 2
      } else if (n === 'u') {
        out += String.fromCharCode(parseInt(src.slice(i + 2, i + 6), 16))
        i += 6
      } else if (n === 'x') {
        const m = /^[0-9a-fA-F]{1,4}/.exec(src.slice(i + 2))
        out += String.fromCharCode(parseInt(m[0], 16))
        i += 2 + m[0].length
      } else {
        out += n
        i += 2
      }
      continue
    }
    out += c
    i++
  }
}

// value turns one argument token into a JS value; named arguments
// (Description = ...) come back as undefined.
function value(tok) {
  if (/^[A-Za-z_]\w*\s*=(?!=)/.test(tok)) return undefined
  if (tok.startsWith('"')) return JSON.parse(tok)
  if (tok === 'true' || tok === 'false') return tok === 'true'
  if (tok === 'null') return null
  if (/^-?\d+(\.\d+)?[dmfDMF]?$/.test(tok)) return Number(tok.replace(/[dmfDMF]$/, ''))
  const arr = /^new\s*[\w.]*\s*\[\s*\]\s*\{([\s\S]*)\}$/.exec(tok)
  if (arr) {
    const [items] = readArgs(arr[1] + ')', 0)
    return items.map(value)
  }
  return { ident: tok }
}

// ---- fixtures -------------------------------------------------------------

// stripComments blanks // and /* */ comments (keeping string literals and
// line breaks), so commented-out [TestCase]s, which upstream disabled
// because they fail there too, are not extracted.
function stripComments(src) {
  let out = ''
  for (let i = 0; i < src.length; ) {
    const c = src[i]
    if (c === '@' && src[i + 1] === '"') {
      let j = i + 2
      while (j < src.length && !(src[j] === '"' && src[j + 1] !== '"')) j += src[j] === '"' ? 2 : 1
      out += src.slice(i, j + 1)
      i = j + 1
    } else if (c === '"' || c === "'") {
      let j = i + 1
      while (j < src.length && src[j] !== c) j += src[j] === '\\' ? 2 : 1
      out += src.slice(i, j + 1)
      i = j + 1
    } else if (c === '/' && src[i + 1] === '/') {
      while (i < src.length && src[i] !== '\n') i++
    } else if (c === '/' && src[i + 1] === '*') {
      const end = src.indexOf('*/', i + 2)
      const stop = end < 0 ? src.length : end + 2
      out += src.slice(i, stop).replace(/[^\n]/g, ' ')
      i = stop
    } else {
      out += c
      i++
    }
  }
  return out
}

function* cases(file) {
  const src = stripComments(readFileSync(file, 'utf8'))
  const re = /\[\s*TestCase\s*\(/g
  let pending = []
  let m
  const methodRe = /public\s+(?:async\s+)?\w+\s+(\w+)\s*\(([^)]*)\)/g
  let cursor = 0
  while ((m = re.exec(src))) {
    // Any method declared between the previous TestCase and this one closes
    // the pending group.
    methodRe.lastIndex = cursor
    let md
    while ((md = methodRe.exec(src)) && md.index < m.index) {
      for (const args of pending) yield { method: md[1], args, body: bodyOf(src, md.index) }
      pending = []
    }
    const [args, end] = readArgs(src, m.index + m[0].length)
    pending.push(args.map(value).filter((v) => v !== undefined))
    cursor = end
    re.lastIndex = end
  }
  methodRe.lastIndex = cursor
  const md = methodRe.exec(src)
  if (md) for (const args of pending) yield { method: md[1], args, body: bodyOf(src, md.index) }
}

function bodyOf(src, at) {
  const open = src.indexOf('{', at)
  let depth = 0
  for (let i = open; i < src.length; i++) {
    if (src[i] === '{') depth++
    if (src[i] === '}' && --depth === 0) return src.slice(open, i + 1)
  }
  return ''
}

// ---- mapping to expectations ---------------------------------------------

const ours = new Set([
  'english', 'french', 'spanish', 'german', 'italian', 'danish', 'dutch', 'japanese', 'icelandic',
  'chinese', 'russian', 'polish', 'vietnamese', 'swedish', 'norwegian', 'finnish', 'turkish',
  'portuguese', 'flemish', 'greek', 'korean', 'hungarian', 'hebrew', 'lithuanian', 'czech', 'arabic',
  'hindi', 'thai', 'bulgarian', 'romanian', 'ukrainian', 'persian', 'bengali', 'slovak', 'latvian',
  'catalan', 'tamil', 'telugu', 'estonian', 'malayalam', 'kannada', 'albanian', 'afrikaans', 'marathi',
  'tagalog', 'urdu', 'romansh', 'mongolian', 'georgian', 'unknown', 'portuguese (brazil)',
])
function lang(ident) {
  const n = ident.replace(/^Language\./, '')
  const l = n === 'PortugueseBR' ? 'portuguese (brazil)' : n.toLowerCase()
  return ours.has(l) ? l : null
}

function languagesFromBody(body) {
  const inc = []
  let exact = null
  for (const m of body.matchAll(/Should\(\)\.(Contain|BeEquivalentTo)\(([^;]*)\)\s*;/g)) {
    const names = [...m[2].matchAll(/Language\.\w+/g)].map((x) => lang(x[0]))
    if (names.includes(null)) return null
    if (m[1] === 'Contain') inc.push(...names)
    else exact = names
  }
  if (exact) return { languages: exact }
  if (inc.length) return { languagesInclude: inc }
  return null
}

const radarrQuality = {
  should_parse_ts: 'TELESYNC', should_parse_cam: 'CAM', should_parse_sdtv_quality: 'SDTV',
  should_parse_dvd_quality: 'DVD', should_parse_dvdr_quality: 'DVD-R',
  should_parse_webdl480p_quality: 'WEBDL-480p', should_parse_webrip480p_quality: 'WEBRip-480p',
  should_parse_bluray480p_quality: 'Bluray-480p', should_parse_hdtv720p_quality: 'HDTV-720p',
  should_parse_hdtv1080p_quality: 'HDTV-1080p', should_parse_hdtv2160p_quality: 'HDTV-2160p',
  should_parse_webdl720p_quality: 'WEBDL-720p', should_parse_webrip720p_quality: 'WEBRip-720p',
  should_parse_webdl1080p_quality: 'WEBDL-1080p', should_parse_webrip1080p_quality: 'WEBRip-1080p',
  should_parse_webdl2160p_quality: 'WEBDL-2160p', should_parse_webrip2160p_quality: 'WEBRip-2160p',
  should_parse_bluray720p_quality: 'Bluray-720p', should_parse_bluray1080p_quality: 'Bluray-1080p',
  should_parse_bluray2160p_quality: 'Bluray-2160p', should_parse_bluray576p_quality: 'Bluray-576p',
  should_parse_remux720p_as_bluray720p_quality: 'Bluray-720p',
  should_parse_remux1080p_quality: 'Remux-1080p', should_parse_remux2160p_quality: 'Remux-2160p',
  should_parse_brdisk_1080p_quality: 'BR-DISK', should_parse_raw_quality: 'Raw-HD',
  quality_parse: 'Unknown',
}

function sonarrQualityName(ident) {
  const n = ident.replace(/^Quality\./, '')
  const m = /^(HDTV|WEBDL|WEBRip|Bluray)(\d+p)(Remux)?$/.exec(n)
  if (m) return m[3] ? `Remux-${m[2]}` : `${m[1]}-${m[2]}`
  return { SDTV: 'SDTV', DVD: 'DVD', RAWHD: 'Raw-HD', Unknown: 'Unknown' }[n] ?? null
}

const str = (v) => (typeof v === 'string' ? v : null)
const int = (v) => (typeof v === 'number' && Number.isInteger(v) ? v : null)
const group = (v) => (v === null ? '' : str(v))
const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => a + i)
const date = (y, m, d) => `${y}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`
const mustNotParse = (body) => /Should\(\)\.BeNull\(\)/.test(body)

// Each mapper gets (args, body) and returns [title, expected] or null.
const common = {
  ReleaseGroupParserFixture: {
    should_parse_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_parse_exception_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_not_include_extension_in_release_group: ([t, g]) => (t ? [t, { releaseGroup: group(g) }] : null),
    should_not_include_language_in_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_not_include_bad_suffix_in_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_not_include_repost_in_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_parse_anime_release_groups: ([t, g]) => [t, { releaseGroup: group(g) }],
    should_not_parse_anime_hash_as_release_group: ([t]) => [t, { releaseGroup: '' }],
  },
  AnimeVersionFixture: {
    should_be_able_to_parse_repack: ([t, v]) => [t, { version: int(v) }],
  },
  CrapParserFixture: {
    should_not_parse_crap: ([t], body) => (mustNotParse(body) ? [t, { parsed: false }] : null),
  },
  LanguageParserFixture: Object.fromEntries(
    [], // filled per method below (any should_parse_language_* method)
  ),
  SubGroupParserFixture: {
    should_parse_sub_group_from_title_as_release_group: ([t, g]) => [t, { releaseGroup: group(g) }],
  },
}

const MAP = {
  radarr: {
    ...common,
    ParserFixture: {
      should_parse_movie_title: ([p, t]) => [p, { title: t }],
      should_parse_anime_movie_title: ([p, t, g, y]) => [p, { title: t, releaseGroup: group(g), year: y }],
      should_parse_anime_movie_title_without_year: ([p, t, g]) => [p, { title: t, releaseGroup: group(g) }],
      should_parse_german_movie: ([p, t, e, y]) => [p, { title: t, edition: e ?? '', year: y }],
      should_parse_movie_alternative_titles: ([p, ts]) => (Array.isArray(ts) ? [p, { title: ts[0] }] : null),
      should_parse_movie_folder_name: ([p, t]) => [p, { title: t }],
      should_parse_movie_year: ([p, y]) => [p, { year: y }],
    },
    EditionParserFixture: {
      should_parse_edition: ([p, e]) => [p, { edition: e }],
      should_not_parse_edition: ([p]) => [p, { edition: '' }],
    },
    QualityParserFixture: {
      ...Object.fromEntries(
        Object.entries(radarrQuality).map(([m, q]) => [
          m,
          ([t, proper]) => [t, { quality: q, version: proper === true ? 2 : 1 }],
        ]),
      ),
      should_be_able_to_parse_repack: ([t, repack, v]) => [t, { repack, version: v }],
    },
  },
  sonarr: {
    ...common,
    ParserFixture: {
      should_parse_series_name: ([p, t]) => [p, { title: t }],
      should_remove_request_info_from_title: ([p, t]) => [p, { title: t }],
    },
    SingleEpisodeParserFixture: {
      should_parse_single_episode: ([p, t, s, e]) => [p, { title: t, season: s, episodes: [e] }],
      should_parse_japanese_variety_show_format: ([p, t, s, e]) => [p, { title: t, season: s, episodes: [e] }],
      should_parse_split_episode: ([p, t, s, e]) => [p, { title: t, season: s, episodes: [e] }],
    },
    MultiEpisodeParserFixture: {
      should_parse_multiple_episodes: ([p, t, s, es]) => [p, { title: t, season: s, episodes: es }],
    },
    DailyEpisodeParserFixture: {
      should_parse_daily_episode: ([p, t, y, m, d]) => [p, { title: t, airDate: date(y, m, d) }],
      should_parse_daily_episode_with_multiple_parts: ([p, t, y, m, d]) => [p, { title: t, airDate: date(y, m, d) }],
      should_parse_daily_episode_using_short_month_format: ([p, t, y, m, d]) => [p, { title: t, airDate: date(y, m, d) }],
    },
    AbsoluteEpisodeNumberParserFixture: {
      should_parse_absolute_numbers: ([p, t, a]) => [p, { title: t, absoluteEpisodes: [a] }],
      should_parse_multi_episode_absolute_numbers: ([p, t, a, b]) => [p, { title: t, absoluteEpisodes: range(a, b) }],
      should_parse_anime_season_packs: ([p, t, s]) => [p, { title: t, season: s, fullSeason: true }],
    },
    SeasonParserFixture: {
      should_parse_full_season_release: ([p, t, s]) => [p, { title: t, season: s, fullSeason: true }],
      should_parse_multi_season_release: ([p, t]) => [p, { title: t, multiSeason: true }],
      should_not_be_multi_season_for_a_single_season_release: ([p, s]) => [p, { season: s, multiSeason: false }],
    },
    MiniSeriesEpisodeParserFixture: {
      should_parse_mini_series_episode: ([p, t, e]) => [p, { title: t, episodes: [e] }],
    },
    UnicodeReleaseParserFixture: {
      should_parse_chinese_anime_releases: ([p, t, g, a]) => [p, { title: t, releaseGroup: group(g), absoluteEpisodes: [a] }],
      should_parse_unbracketed_chinese_anime_releases: ([p, t, g, a]) => [p, { title: t, releaseGroup: group(g), absoluteEpisodes: [a] }],
      should_parse_chinese_multiepisode_releases: ([p, t, g, as]) => [p, { title: t, releaseGroup: group(g), absoluteEpisodes: as }],
      should_parse_gm_team_releases_and_files: ([p, t, a]) => [p, { title: t, absoluteEpisodes: [a] }],
      should_parse_unicode_digits: ([p, t, a]) => [p, { title: t, absoluteEpisodes: [a] }],
      should_parse_false_positive_chinese_anime_releases: ([p, t, g, a]) => [p, { title: t, releaseGroup: group(g), absoluteEpisodes: [a] }],
      should_parse_full_season_releases: ([p, t, g, s]) => [p, { title: t, releaseGroup: group(g), season: s, fullSeason: true }],
      should_parse_multi_episode_release: ([p, t, g, s, es]) => [p, { title: t, releaseGroup: group(g), season: s, episodes: es }],
    },
    QualityParserFixture: new Proxy(
      {},
      {
        get: (_, method) => (args, body) => {
          const m = /ParseAndVerifyQuality\(\s*title\s*,\s*(Quality\.\w+)\s*,\s*proper\s*\)/.exec(body)
          if (!m) return null
          const q = sonarrQualityName(m[1])
          return q ? [args[0], { quality: q, version: args[1] === true ? 2 : 1 }] : null
        },
        has: () => true,
      },
    ),
  },
}

const files = readdirSync(dir).filter((f) => f.endsWith('.cs'))
const kept = {}
let skipped = 0
for (const f of files.sort()) {
  const fixture = basename(f, '.cs')
  const table = MAP[app][fixture]
  for (const { method, args, body } of cases(join(dir, f))) {
    let fn = table?.[method]
    if (!fn && fixture === 'LanguageParserFixture' && /^should_parse_language_/.test(method)) {
      fn = ([p], b) => {
        const l = languagesFromBody(b)
        return l ? [p, l] : null
      }
    }
    const res = fn ? fn(args, body) : null
    const ok =
      res &&
      typeof res[0] === 'string' &&
      res[0] !== '' &&
      Object.values(res[1]).every((v) => v !== null && v !== undefined && !(typeof v === 'object' && !Array.isArray(v)))
    if (!ok) {
      skipped++
      continue
    }
    const key = `${fixture}.${method}`
    kept[key] = (kept[key] ?? 0) + 1
    // Run the case the way the upstream test did: language tests that call
    // LanguageParser directly check only that; ParseSeriesName falls back to
    // the cleaned input when nothing parses.
    const only = /LanguageParser\.ParseLanguages\(/.test(body)
      ? { fn: 'languages' }
      : /ParseSeriesName\(/.test(body)
        ? { fn: 'seriesName' }
        : {}
    process.stdout.write(JSON.stringify({ title: res[0], kind, expected: res[1], src: `${app}:${key}`, ...only }) + '\n')
  }
}
const total = Object.values(kept).reduce((a, b) => a + b, 0)
console.error(`${app}: ${total} cases kept, ${skipped} skipped`)
for (const [k, n] of Object.entries(kept)) console.error(`  ${n}\t${k}`)
