-- v0.3.0 · Everyone lands on Home (field notes F25, decision 4).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- The owner's choice on 26 Nov 2026: every user opens on Home. From this
-- release Home ("overview", the page keeps its code and its addresses / and
-- /overview) is one of a member's or kids account's default pages, and
-- their default landing page (internal/users/pages.go). Accounts still on
-- the role's defaults (both columns '') get that with nothing to update.
--
-- This migration is the one-time switch for the accounts the owner had
-- already changed in People: Home is added to their pages, and their
-- landing page becomes Home. It runs once. A landing page the owner sets
-- afterwards is stored like any other and is never touched again, on a
-- restart or by a later upgrade.
--
-- An account with no pages at all ('[]') is left alone: it keeps opening
-- on its account page, as before.

-- +goose Up
UPDATE users
SET pages_json = json_insert(pages_json, '$[#]', 'overview')
WHERE role IN ('member', 'kids')
  AND pages_json <> ''
  AND json_valid(pages_json)
  AND json_type(pages_json) = 'array'
  AND json_array_length(pages_json) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(users.pages_json) WHERE json_each.value = 'overview');

UPDATE users
SET landing_page = 'overview'
WHERE role IN ('member', 'kids')
  AND landing_page <> ''
  AND landing_page <> 'overview'
  AND (
    pages_json = ''
    OR (json_valid(pages_json) AND EXISTS (SELECT 1 FROM json_each(users.pages_json) WHERE json_each.value = 'overview'))
  );

-- +goose Down
-- Which accounts had Home before, and where each landed, isn't recorded, so
-- there is nothing to put back: the pages and landing pages stay as they are.
SELECT 1;
