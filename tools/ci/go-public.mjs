#!/usr/bin/env node
// The public repo's settings, right after its visibility is switched to
// public (F26 gates 3 and 4). A dry run by default: it prints every call it
// would make (gh api …) and changes nothing. --apply makes them, after
// checking that the repo really is public.
//
//   node tools/ci/go-public.mjs [--repo StayArrwhile/StayArrwhile] [--apply]
//        [--delete-readme-overhaul] [--linear-history]
//   node tools/ci/go-public.mjs --merge-queue [--repo …] [--apply]
//
//   --delete-readme-overhaul  also deletes the readme-overhaul branch (it holds
//                             every superseded version of the reel and clips)
//   --linear-history          also requires a linear main (only if merges are
//                             squash or rebase; the project lands work with
//                             merge commits, so it's off by default)
//   --merge-queue             only main's ruleset, with GitHub's merge queue
//                             on (MERGE_QUEUE), and nothing else; a dry run
//                             unless --apply. Without the queue every merge
//                             waits for its branch to be brought up to date
//                             and checked again (Quick and Full, 25 to 30
//                             minutes), one pull request at a time. With it, a
//                             green pull request joins the queue; the queue
//                             checks it (with the ones ahead of it) as main
//                             will be, five at most at once, and merges each
//                             group whose checks pass. The plain --apply
//                             above, whose ruleset has no queue, turns it off:
//                             while it is on, main's ruleset is written again
//                             with --merge-queue.
//
// What it sets, in order:
//   - security: secret scanning and push protection, Dependabot alerts and
//     security updates, private vulnerability reporting (forking needs no
//     call: a public repo can always be forked, and GitHub refuses the
//     setting for one, see PUBLIC_REFUSES);
//   - Actions: on, only GitHub's own actions (and ACTION_PATTERNS), each
//     pinned to a full SHA; GITHUB_TOKEN read-only by default and unable to
//     approve pull requests; workflows from every outside contributor's fork
//     wait for a maintainer's approval;
//   - main: a ruleset: changes through pull requests, Quick and Full (in
//     parts) required (by their job names, from GitHub Actions only) on a
//     branch that is up to date with main, no force-push, no deletion; the
//     organisation's owners may merge a pull request past it, for
//     emergencies only, and never push to main without one;
//   - release tags (v*): only the organisation's owners create one, and no
//     one deletes or moves one;
//   - the variables: FULL_RUNNER=hosted (Full in parts on GitHub's runners),
//     QUICK_RUNNER=hosted, PUBLISH_IMAGES=true (images to ghcr.io and Docker Hub).
// Then it prints what only the owner can do: the build PC's runner group
// (our token has no admin:org), and the steps that are web-only.
//
// It runs `gh api` (signed in as an admin of the repo). Tests stand in a
// fake for it: GO_PUBLIC_GH names a Node script to run instead of gh.
import { spawnSync } from 'node:child_process'
import { pathToFileURL } from 'node:url'

export const DEFAULT_REPO = 'StayArrwhile/StayArrwhile'
export const ACTIONS_APP_ID = 15368 // GitHub Actions, the app that reports the CI checks
// By ci.yml's job names; tools/ci/workflow-guards.mjs checks that only a run
// that ran those jobs can report them.
export const REQUIRED_CHECKS = ["Quick (GitHub's runners)", 'Full (in parts)']
// Actions from outside GitHub's own that the workflows use: only OpenSSF's
// Scorecard (.github/workflows/scorecard.yml; the image publishing runs
// docker, cosign and Trivy itself, each pinned by digest). A new one is
// added here and pinned to a SHA in its workflow (the repo requires it).
export const ACTION_PATTERNS = ['ossf/scorecard-action@*']
export const VARIABLES = { FULL_RUNNER: 'hosted', QUICK_RUNNER: 'hosted', PUBLISH_IMAGES: 'true' }
// Where the build PC may take jobs: the Nightly and the image publishing
// from main and release tags only, never a branch or a pull request's copy.
export const RUNNER_WORKFLOWS = (repo) => [
  `${repo}/.github/workflows/nightly.yml@refs/heads/main`,
]
// Repo fields GitHub refuses to change on a public repo (HTTP 422). One of
// them in a call's body fails the whole call, and the call's other settings
// are lost with it: at the flip, allow_forking took secret scanning and push
// protection down with it. This script only runs on a public repo, so no
// call may carry one (the tests hold every call to it).
export const PUBLIC_REFUSES = ['allow_forking']
// main's merge queue (--merge-queue): merge commits as today, groups of up
// to five, built two at a time, each merged only when every check in it
// passed (ALLGREEN), and a group whose checks haven't reported in an hour
// leaves the queue. ci.yml runs Quick and Full (in parts) for every merge
// group, under the same required names. ALLGREEN is load-bearing: ci.yml
// judges each group on its own diff, so a documentation group behind a
// code one skips Full, which is safe only while every group must pass its
// own checks (rulesetProblem refuses any other grouping). Two at a time because one CI run is
// about fifteen jobs, and the organisation runs at most 20 of GitHub's jobs
// at once: more builds would only wait for runners, and hold up every
// branch's own CI meanwhile.
export const MERGE_QUEUE = {
  merge_method: 'MERGE',
  grouping_strategy: 'ALLGREEN',
  max_entries_to_build: 2,
  max_entries_to_merge: 5,
  min_entries_to_merge: 1,
  min_entries_to_merge_wait_minutes: 5,
  check_response_timeout_minutes: 60,
}

/** The one call --merge-queue makes: main's ruleset, with the queue. */
export function mergeQueuePlan({ repo = DEFAULT_REPO } = {}) {
  return [
    {
      method: 'POST',
      path: `/repos/${repo}/rulesets`,
      body: mainRuleset({ mergeQueue: true }),
      why: `main: as today, and through the merge queue (${MERGE_QUEUE.max_entries_to_build} at a time, merge commits, all checks green, ${MERGE_QUEUE.check_response_timeout_minutes}-minute timeout)`,
      upsert: 'main',
    },
  ]
}

/** Every call, in order: { method, path, body?, why, fallback? }. */
export function plan({ repo = DEFAULT_REPO, deleteReadmeOverhaul = false, linearHistory = false } = {}) {
  const r = `/repos/${repo}`
  const calls = [
    {
      method: 'PATCH',
      path: r,
      body: {
        security_and_analysis: {
          secret_scanning: { status: 'enabled' },
          secret_scanning_push_protection: { status: 'enabled' },
        },
      },
      why: 'secret scanning and push protection',
    },
    { method: 'PUT', path: `${r}/vulnerability-alerts`, why: 'Dependabot alerts' },
    { method: 'PUT', path: `${r}/automated-security-fixes`, why: 'Dependabot security updates' },
    { method: 'PUT', path: `${r}/private-vulnerability-reporting`, why: 'private vulnerability reporting (SECURITY.md points to it)' },
    {
      method: 'PUT',
      path: `${r}/actions/permissions`,
      body: { enabled: true, allowed_actions: 'selected', sha_pinning_required: true },
      why: "Actions on; only allowed actions, each pinned to a full SHA",
    },
    {
      method: 'PUT',
      path: `${r}/actions/permissions/selected-actions`,
      body: { github_owned_allowed: true, verified_allowed: false, patterns_allowed: ACTION_PATTERNS },
      why: "GitHub's own actions (and ACTION_PATTERNS), nothing else",
    },
    {
      method: 'PUT',
      path: `${r}/actions/permissions/workflow`,
      body: { default_workflow_permissions: 'read', can_approve_pull_request_reviews: false },
      why: 'GITHUB_TOKEN read-only by default; it never approves a pull request',
    },
    {
      method: 'PUT',
      path: `${r}/actions/permissions/fork-pr-contributor-approval`,
      body: { approval_policy: 'all_external_contributors' },
      why: "a maintainer approves every outside contributor's fork workflows before they run",
    },
    {
      method: 'POST',
      path: `${r}/rulesets`,
      body: mainRuleset({ linearHistory }),
      why: `main: pull requests, ${REQUIRED_CHECKS.join(', ')} required on an up-to-date branch, no force-push, no deletion${linearHistory ? ', linear history' : ''}`,
      upsert: 'main',
    },
    {
      method: 'POST',
      path: `${r}/rulesets`,
      body: tagRuleset(),
      why: "release tags (v*): created by the organisation's owners only, never deleted or moved",
      upsert: 'release tags',
    },
    ...Object.entries(VARIABLES).map(([name, value]) => ({
      method: 'PATCH',
      path: `${r}/actions/variables/${name}`,
      body: { name, value },
      why: `the variable ${name}=${value}`,
      fallback: { method: 'POST', path: `${r}/actions/variables`, body: { name, value } },
    })),
  ]
  if (deleteReadmeOverhaul) {
    calls.push({ method: 'DELETE', path: `${r}/git/refs/heads/readme-overhaul`, why: 'the readme-overhaul branch (superseded reels and clips)' })
  }
  return calls
}

export function mainRuleset({ linearHistory = false, mergeQueue = false } = {}) {
  const rules = [
    { type: 'deletion' },
    { type: 'non_fast_forward' },
    {
      type: 'pull_request',
      parameters: {
        // One maintainer today: a review can't be required of oneself.
        required_approving_review_count: 0,
        dismiss_stale_reviews_on_push: true,
        require_code_owner_review: false,
        require_last_push_approval: false,
        required_review_thread_resolution: true,
        allowed_merge_methods: ['merge', 'squash', 'rebase'],
      },
    },
    {
      type: 'required_status_checks',
      parameters: {
        // The branch must be up to date with main, so the combination the
        // checks passed is exactly what lands. With the merge queue the
        // queue does that: it checks each group as main will be.
        strict_required_status_checks_policy: !mergeQueue,
        do_not_enforce_on_create: false,
        required_status_checks: REQUIRED_CHECKS.map((context) => ({ context, integration_id: ACTIONS_APP_ID })),
      },
    },
  ]
  if (linearHistory) rules.push({ type: 'required_linear_history' })
  if (mergeQueue) rules.push({ type: 'merge_queue', parameters: { ...MERGE_QUEUE } })
  return {
    name: 'main',
    target: 'branch',
    enforcement: 'active',
    // The owners' bypass works through a pull request only: in an emergency
    // one can merge a pull request past the checks, but nothing reaches main
    // by a plain push, theirs included. ("always" let an owner's push skip
    // the pull request and the checks.)
    bypass_actors: [{ actor_id: null, actor_type: 'OrganizationAdmin', bypass_mode: 'pull_request' }],
    conditions: { ref_name: { include: ['~DEFAULT_BRANCH'], exclude: [] } },
    rules,
  }
}

export function tagRuleset() {
  return {
    name: 'release tags',
    target: 'tag',
    enforcement: 'active',
    // A pushed v* tag publishes signed images (.github/workflows/images.yml,
    // in the registries Environment): only the organisation's owners, who
    // release (tools/release.ps1), may create one, and nobody moves or
    // deletes one. A tag has no pull request, so their bypass is "always".
    bypass_actors: [{ actor_id: null, actor_type: 'OrganizationAdmin', bypass_mode: 'always' }],
    conditions: { ref_name: { include: ['refs/tags/v*'], exclude: [] } },
    rules: [{ type: 'deletion' }, { type: 'non_fast_forward' }, { type: 'update', parameters: { update_allows_fetch_and_merge: false } }, { type: 'creation' }],
  }
}

/** The gh command line for a call, as printed (the body goes on stdin). */
export function commandLine(call) {
  const head = `gh api --method ${call.method} ${call.path}`
  return call.body ? `${head} --input - <<'JSON'\n${JSON.stringify(call.body, null, 2)}\nJSON` : head
}

/** What only the owner can do (no admin:org in our token), and what is web-only. */
export function ownerSteps(repo = DEFAULT_REPO) {
  const [org] = repo.split('/')
  return [
    'Before this script (web only):',
    `  1. Settings → General → Danger Zone → Change visibility → Public, on ${repo}.`,
    '',
    `The build PC's runner (needs admin:org, the owner's own sign-in):`,
    `  2. https://github.com/organizations/${org}/settings/actions/runner-groups → New runner group:`,
    '       name "build-pc"; Repository access: Selected repositories → ' + repo + ';',
    '       tick "Allow public repositories";',
    '       Workflow access: Selected workflows → ' + RUNNER_WORKFLOWS(repo).join(', ') + '.',
    `     Or by API, signed in with admin:org (gh auth refresh -s admin:org):`,
    `       gh api --method POST /orgs/${org}/actions/runner-groups --input - <<'JSON'`,
    JSON.stringify(
      {
        name: 'build-pc',
        visibility: 'selected',
        selected_repository_ids: ['<the id from: gh api /repos/' + repo + ' --jq .id>'],
        allows_public_repositories: true,
        restricted_to_workflows: true,
        selected_workflows: RUNNER_WORKFLOWS(repo),
      },
      null,
      2,
    )
      .split('\n')
      .map((l) => '       ' + l)
      .join('\n'),
    '       JSON',
    `  3. Move the runner: on the build PC, in the runner's folder, as the user it runs as:`,
    '       .\\config.cmd remove --token <removal token from the old repo\'s Settings → Actions → Runners>',
    `       .\\config.cmd --url https://github.com/${org} --token <registration token from the org's`,
    '         Settings → Actions → Runners → New runner> --runnergroup build-pc --labels stayarrwhile',
    '         --name stayarrwhile-build-pc --runasservice',
    '     (or leave it where it is and run the Nightly from the private archive; the public repo then has no',
    '     self-hosted runner at all, which is the safest).',
    `  4. https://github.com/organizations/${org}/settings/actions → Fork pull request workflows from outside`,
    '     collaborators: "Require approval for all outside collaborators" (the org-wide default; this script',
    '     sets the repo\'s own).',
    '',
    'Web only:',
    `  5. ${repo} → Settings → General → Social preview → upload docs/assets/social-preview.png.`,
    '  6. The first image: publish the release again (Actions → Images → Run workflow, its tag), or wait for',
    `     the Nightly. Then https://github.com/orgs/${org}/packages/container/package/stayarrwhile →`,
    '     Package settings → Change visibility → Public (web only: the packages API has no visibility call).',
    `     The image's source label links the package to ${repo}, and its Actions access is the repo's.`,
    '',
    'Docker Hub (the owner did 7 to 9 by 6 Dec 2026; check they are still there):',
    '  7. The account "stayarrwhile"; create its repository stayarrwhile/stayarrwhile, public, before the first',
    '     release: a first push makes it with the account\'s default visibility, which may be private. (Until it',
    '     exists Docker Hub answers a read of it with 401; the release confirms it is absent through Docker',
    '     Hub\'s API: docs/releasing.md, "The first publish".)',
    '  8. Account settings → Personal access tokens: one with Read & Write, for GitHub Actions.',
    `  9. ${repo} → Settings → Environments → "registries" (New environment, if it isn't there): Deployment`,
    '     branches and tags → Selected branches and tags: the branch main and the tag v* (no reviewers, no wait',
    '     timer); Environment secrets: DOCKERHUB_USERNAME and DOCKERHUB_TOKEN. None in Settings → Secrets and',
    '     variables → Actions → Repository secrets: only runs on main and on a release\'s tag can read them',
    '     (docs/releasing.md, "The registries Environment").',
    ' 10. Later: apply to the Docker-Sponsored Open Source programme (no pull rate limits for users).',
    '',
    'The images are signed keyless (Sigstore, the images workflow\'s identity): no key or secret to add.',
  ]
}

function ghExec(args, input) {
  const fake = process.env.GO_PUBLIC_GH
  const r = fake
    ? spawnSync(process.execPath, [fake, ...args], { input, encoding: 'utf8' })
    : spawnSync('gh', args, { input, encoding: 'utf8' })
  return { status: r.status ?? 1, stdout: r.stdout ?? '', stderr: r.stderr ?? (r.error ? String(r.error) : '') }
}

/**
 * Why a ruleset body must not be sent, or ''. A branch ruleset may stop
 * asking for up-to-date branches only in the same body that turns the merge
 * queue on: the queue is what then checks each pull request on main as it
 * will be. Either alone would let main take an untested combination.
 * And the queue groups ALLGREEN only: CI judges each merge group on its own
 * diff (a documentation one skips Full, .github/workflows/ci.yml), which is
 * safe only while every group must pass its own checks to merge.
 */
export function rulesetProblem(body) {
  if (!body || !Array.isArray(body.rules)) return ''
  const checks = body.rules.find((r) => r.type === 'required_status_checks')
  const queue = body.rules.find((r) => r.type === 'merge_queue')
  if (checks && checks.parameters?.strict_required_status_checks_policy === false && !queue) {
    return `the ruleset "${body.name}" would stop requiring up-to-date branches without turning the merge queue on in the same change`
  }
  if (queue && queue.parameters?.grouping_strategy !== 'ALLGREEN') {
    return `the ruleset "${body.name}" would group the merge queue ${queue.parameters?.grouping_strategy ?? 'by default'}, not ALLGREEN: CI judges each group on its own diff, so every group must pass its own checks`
  }
  return ''
}

/**
 * Makes one call. A call with a fallback tries it when the first answers
 * 404 (a variable not yet set); a ruleset (upsert) replaces the one of the
 * same name, so running this again changes nothing.
 */
export function apply(call, exec = ghExec) {
  const unsafe = rulesetProblem(call.body)
  if (unsafe) return { status: 1, stdout: '', stderr: `refused before sending: ${unsafe}` }
  if (call.upsert) {
    const found = exec(['api', call.path, '--jq', `.[] | select(.name == ${JSON.stringify(call.upsert)}) | .id`], undefined)
    const id = found.status === 0 ? found.stdout.trim().split('\n')[0] : ''
    if (/^\d+$/.test(id)) return apply({ ...call, upsert: undefined, method: 'PUT', path: `${call.path}/${id}` }, exec)
  }
  const args = ['api', '--method', call.method, call.path]
  if (call.body) args.push('--input', '-')
  const r = exec(args, call.body ? JSON.stringify(call.body) : undefined)
  if (r.status !== 0 && call.fallback && /\b404\b|Not Found/i.test(r.stderr + r.stdout)) return apply(call.fallback, exec)
  return r
}

/** The repo's visibility, from gh api /repos/<repo>. */
export function visibility(repo, exec = ghExec) {
  const r = exec(['api', `/repos/${repo}`, '--jq', '.visibility'], undefined)
  return r.status === 0 ? r.stdout.trim() : ''
}

export function main(argv = process.argv.slice(2), { exec = ghExec, log = console.log } = {}) {
  const opt = (name) => {
    const i = argv.indexOf(name)
    return i >= 0 ? argv[i + 1] : undefined
  }
  const repo = opt('--repo') ?? DEFAULT_REPO
  const doApply = argv.includes('--apply')
  const queue = argv.includes('--merge-queue')
  const calls = queue
    ? mergeQueuePlan({ repo })
    : plan({ repo, deleteReadmeOverhaul: argv.includes('--delete-readme-overhaul'), linearHistory: argv.includes('--linear-history') })

  if (!doApply) {
    log(`go-public: a dry run for ${repo}. Nothing is changed; --apply makes these ${calls.length} calls:\n`)
    calls.forEach((c, i) => {
      const alt = c.fallback
        ? ` (if it isn't set yet: ${c.fallback.method} ${c.fallback.path})`
        : c.upsert
          ? ` (PUT ${c.path}/<id> instead if a ruleset named "${c.upsert}" exists)`
          : ''
      log(`# ${i + 1}. ${c.why}${alt}`)
      log(commandLine(c) + '\n')
    })
    log(queue ? mergeQueueNotes().join('\n') : ownerSteps(repo).join('\n'))
    return 0
  }

  const vis = visibility(repo, exec)
  if (vis !== 'public') {
    log(`✕ go-public: ${repo} is ${vis || 'unreadable (is gh signed in, as an admin?)'}, not public. Switch it first (step 1 below); nothing was changed.\n`)
    log(ownerSteps(repo).join('\n'))
    return 1
  }
  let failed = 0
  for (const c of calls) {
    const r = apply(c, exec)
    if (r.status === 0) log(`● ${c.method} ${c.path}: ${c.why}`)
    else {
      failed++
      log(`✕ ${c.method} ${c.path}: ${c.why}\n    ${(r.stderr || r.stdout).trim().split('\n').join('\n    ')}`)
    }
  }
  log(failed ? `\n✕ ${failed} of ${calls.length} calls failed (above); the rest are set. Running it again is safe.` : `\n● All ${calls.length} settings are made.`)
  log('\n' + (queue ? mergeQueueNotes() : ownerSteps(repo)).join('\n'))
  return failed ? 1 : 0
}

/** What the merge queue changes, for the maintainers turning it on. */
export function mergeQueueNotes() {
  return [
    'The merge queue, once on:',
    '  - A pull request still needs Quick and Full (in parts) green on its branch to be queued,',
    '    but no longer needs updating with main first: "Merge when ready" puts it in the queue.',
    '  - The queue makes a temporary branch of main plus the queued pull requests (gh-readonly-queue/main/...)',
    `    and runs CI's merge_group checks on it: up to ${MERGE_QUEUE.max_entries_to_build} groups at once, each merged only if all green.`,
    '  - A group that fails leaves the queue; the pull request behind it is checked again without it.',
    '  - The queue merges with merge commits, as today. Organisation owners can still merge a pull request',
    '    past the checks in an emergency, but never push to main without one.',
    '  - To turn it off: node tools/ci/go-public.mjs --apply (the ruleset without the queue).',
  ]
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) process.exit(main())
