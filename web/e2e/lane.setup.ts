import { test } from '@playwright/test'

// Runs once before each lane but the first (playwright.config.ts). It sets
// the lane's addresses and folders (e2e/lanes.ts laneEnv) in this worker's
// environment; Playwright starts the lane's own workers with what a
// dependency project changed there, so the specs read them when they load.
test('lane environment', () => {
  const env = test.info().project.metadata.env as Record<string, string>
  Object.assign(process.env, env)
})
