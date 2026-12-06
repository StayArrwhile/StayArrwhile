-- v0.4.5 · AI-upscaled releases (a 1080p film blown up to "2160p", often
-- with its frames made up to 60 fps) were taken for true 4K and grabbed as
-- upgrades over real Blu-rays. A new install's profiles score the Upscaled
-- custom format -10000, below their minimum of 0, so none grabs one
-- (decision.DefaultVideoFormats and DefaultProfiles). This gives an
-- existing install the same:
--   * the Upscaled format, unless it has a format of that name (say from a
--     TRaSH import), which is then used as it is;
--   * a score of -10000 for it in every film and series profile, except one
--     that already scores a format about upscales (by its name or its
--     conditions): that score is the owner's choice and stays;
--   * a one-time Needs you notice saying so (an autopilot card, area notice);
--   * the library's files scored again at the next start
--     (App.QueueRescoreOnce), so an upscale already there scores -10000 and
--     is replaced when a true copy of its quality turns up.
-- A new install (no film or series profile when it migrates) is left alone:
-- the app seeds its profiles with the format. The format's condition is the
-- one in decision.DefaultVideoFormats (parser.UpscaledPattern) at this
-- release; TestUpscaledFormatMigration checks they match.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
INSERT INTO custom_formats (name, include_when_renaming, specs_json, created_at, updated_at)
SELECT 'Upscaled', 0,
       '[{"name":"Upscaled","implementation":"ReleaseTitleSpecification","negate":false,"required":false,"value":"(?=\\b(?:AI|Upscal))(?<=\\b(?:(?:19|20)\\d{2}|S\\d{1,4}(?:E\\d{1,4})?|\\d{3,4}[pi]|4K|UHD)\\b.{0,200})(?<!\\bno[nt]?[-_. ]?(?:AI[-_. ]?)?)\\b(?:AI[-_. ]?(?:Upscal(?:e[ds]?|ing)|Enhanced?)|Upscal(?:e[ds]?|ing))\\b"}]',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE NOT EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Upscaled')
  AND EXISTS (SELECT 1 FROM quality_profiles WHERE kind <> 'music');

CREATE TEMP TABLE upscaled_scored AS
SELECT p.id AS profile_id FROM quality_profiles p
WHERE p.kind <> 'music'
  AND EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Upscaled')
  AND NOT EXISTS (
      SELECT 1 FROM profile_format_scores s JOIN custom_formats f ON f.id = s.custom_format_id
      WHERE s.profile_id = p.id AND s.score <> 0
        AND (lower(f.name) LIKE '%upscal%' OR lower(f.specs_json) LIKE '%upscal%'));

INSERT OR IGNORE INTO profile_format_scores (profile_id, custom_format_id, score)
SELECT profile_id, (SELECT id FROM custom_formats WHERE name = 'Upscaled'), -10000 FROM upscaled_scored;

INSERT OR IGNORE INTO autopilot_cards (card_key, area, title, detail, next_step, href, choices_json, created_at, updated_at)
SELECT 'notice:upscaled', 'notice', 'Upscaled releases aren''t grabbed any more',
       'StayArrwhile now recognises AI-upscaled releases and scores them -10000 in your profiles, so they''re never grabbed. Change it in Profiles if you want them.',
       'An upscale already in your library is replaced when a true copy of its quality turns up.',
       '/profiles',
       '[{"action":"open","label":"Open Profiles"},{"action":"dismiss","label":"Got it","primary":true}]',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE EXISTS (SELECT 1 FROM upscaled_scored);

DELETE FROM settings WHERE key = 'files.rescored_v043' AND EXISTS (SELECT 1 FROM upscaled_scored);

DROP TABLE upscaled_scored;

-- +goose Down
DELETE FROM autopilot_cards WHERE card_key = 'notice:upscaled';
DELETE FROM custom_formats WHERE name = 'Upscaled'
  AND specs_json = '[{"name":"Upscaled","implementation":"ReleaseTitleSpecification","negate":false,"required":false,"value":"(?=\\b(?:AI|Upscal))(?<=\\b(?:(?:19|20)\\d{2}|S\\d{1,4}(?:E\\d{1,4})?|\\d{3,4}[pi]|4K|UHD)\\b.{0,200})(?<!\\bno[nt]?[-_. ]?(?:AI[-_. ]?)?)\\b(?:AI[-_. ]?(?:Upscal(?:e[ds]?|ing)|Enhanced?)|Upscal(?:e[ds]?|ing))\\b"}]';
