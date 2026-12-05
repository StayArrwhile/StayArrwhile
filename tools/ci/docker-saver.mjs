#!/usr/bin/env node
// Docker Desktop's Resource Saver must be off on the build PC (field notes,
// item 164). With it on, Docker Desktop treats the PC as idle after 5 minutes
// without API calls and stops its VM. A long build stage (the race tests run
// about 12 minutes as one quiet RUN) then dies with "rpc error … EOF", which
// looks like a code failure and isn't.
//
//   node tools/ci/docker-saver.mjs [--settings <settings-store.json>]
//
// Reads Docker Desktop's settings store (default %APPDATA%\Docker\
// settings-store.json) and exits 1 with a plain message unless
// UseResourceSaver is false. A missing key means Docker Desktop's default,
// which is on. Used by .github/actions/docker-up on every build-PC job.
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const HOW_TO_FIX =
  'Turn it off in Docker Desktop: Settings · Resources · Resource Saver (or set "UseResourceSaver": false in settings-store.json and restart Docker Desktop).'

/** The verdict for a settings store's text: { ok, message }. */
export function saverVerdict(text) {
  let settings
  try {
    settings = JSON.parse(text)
  } catch (err) {
    return {
      ok: false,
      message: `Docker Desktop's settings store isn't valid JSON (${err.message}), so Resource Saver can't be checked.`,
    }
  }
  if (settings === null || typeof settings !== 'object' || Array.isArray(settings)) {
    return {
      ok: false,
      message: "Docker Desktop's settings store isn't a JSON object, so Resource Saver can't be checked.",
    }
  }
  if (settings.UseResourceSaver === false) {
    return { ok: true, message: 'Docker Desktop: Resource Saver is off.' }
  }
  const state =
    'UseResourceSaver' in settings
      ? `UseResourceSaver is ${JSON.stringify(settings.UseResourceSaver)}`
      : 'UseResourceSaver is not set, so it is on by default'
  return {
    ok: false,
    message: `Docker Desktop's Resource Saver is on (${state}): it stops Docker's VM after 5 quiet minutes, in the middle of a long build. ${HOW_TO_FIX}`,
  }
}

function main(argv) {
  const at = argv.indexOf('--settings')
  const file = at >= 0 ? argv[at + 1] : join(process.env.APPDATA ?? '', 'Docker', 'settings-store.json')
  if (!file || !existsSync(file)) {
    console.error(`Docker Desktop's settings store wasn't found at ${file}, so Resource Saver can't be checked.`)
    return 1
  }
  const verdict = saverVerdict(readFileSync(file, 'utf8'))
  ;(verdict.ok ? console.log : console.error)(verdict.message)
  return verdict.ok ? 0 : 1
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  process.exitCode = main(process.argv.slice(2))
}
