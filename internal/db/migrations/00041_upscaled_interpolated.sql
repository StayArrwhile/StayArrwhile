-- v0.4.5 · AI-upscaled releases (a 1080p film blown up to "2160p", often
-- with its frames made up to 60 fps) were taken for true 4K and grabbed as
-- upgrades over real Blu-rays. A new install's profiles score the Upscaled
-- custom format -10000, and its film profiles the Interpolated one, below
-- their minimum of 0, so none grabs one (decision.DefaultVideoFormats and
-- DefaultProfiles). This gives an existing install the same:
--   * the two formats, unless it has a format of either name (say from a
--     TRaSH import), which is then used as it is. Each holds one condition
--     that refers to what the parser reads from a name (implementation
--     ReleaseFlagSpecification, value upscaled or interpolated), not a copy
--     of its patterns, so a better reading reaches every install with the
--     code rather than another migration;
--   * a score of -10000 for Upscaled in every film and series profile
--     (kind film or tv), and for Interpolated in every film profile: one a
--     film uses, whatever its kind, or one of kind film that no series uses
--     and that is neither the series default nor one of the default series
--     profiles by name ("TV HD-1080p", "TV Space Saver", "TV UHD-2160p",
--     "Anime 1080p"). Live TV is broadcast at 50 or 60 fps. A profile that
--     already scores the format keeps its own score;
--   * a one-time Needs you notice naming the profiles each went into, and
--     those whose own score was kept (an autopilot card, area notice);
--   * the library's files scored again at the next start
--     (App.QueueRescoreOnce), so an upscaled or interpolated file already
--     there scores -10000 and shows under Doesn't fit.
-- Music profiles are left alone. A new install (no film or series profile
-- when it migrates) is left to the app, which seeds its profiles with the
-- formats. TestUpscaledFormatMigration checks the conditions are the ones
-- decision.DefaultVideoFormats gives.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
INSERT INTO custom_formats (name, include_when_renaming, specs_json, created_at, updated_at)
SELECT 'Upscaled', 0, '[{"name":"Upscaled","implementation":"ReleaseFlagSpecification","negate":false,"required":false,"value":"upscaled"}]',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE NOT EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Upscaled')
  AND EXISTS (SELECT 1 FROM quality_profiles WHERE kind <> 'music');

INSERT INTO custom_formats (name, include_when_renaming, specs_json, created_at, updated_at)
SELECT 'Interpolated', 0, '[{"name":"Interpolated","implementation":"ReleaseFlagSpecification","negate":false,"required":false,"value":"interpolated"}]',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE NOT EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Interpolated')
  AND EXISTS (SELECT 1 FROM quality_profiles WHERE kind <> 'music');

-- Each profile the format goes into (got = 1), or whose own score for it
-- is kept (got = 0).
CREATE TEMP TABLE altered_scored (profile_id INTEGER NOT NULL, format TEXT NOT NULL, got INTEGER NOT NULL);

INSERT INTO altered_scored (profile_id, format, got)
SELECT p.id, 'Upscaled',
       NOT EXISTS (SELECT 1 FROM profile_format_scores s WHERE s.profile_id = p.id
                   AND s.custom_format_id = (SELECT id FROM custom_formats WHERE name = 'Upscaled'))
FROM quality_profiles p
WHERE p.kind IN ('film', 'tv') AND EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Upscaled');

INSERT INTO altered_scored (profile_id, format, got)
SELECT p.id, 'Interpolated',
       NOT EXISTS (SELECT 1 FROM profile_format_scores s WHERE s.profile_id = p.id
                   AND s.custom_format_id = (SELECT id FROM custom_formats WHERE name = 'Interpolated'))
FROM quality_profiles p
WHERE p.kind IN ('film', 'tv')
  AND EXISTS (SELECT 1 FROM custom_formats WHERE name = 'Interpolated')
  AND (EXISTS (SELECT 1 FROM films WHERE profile_id = p.id)
       OR (p.kind = 'film'
           AND NOT EXISTS (SELECT 1 FROM series WHERE profile_id = p.id)
           AND p.id IS NOT (SELECT json_extract(value_json, '$.seriesProfileId') FROM settings WHERE key = 'profiles.defaults')
           AND p.name NOT IN ('TV HD-1080p', 'TV Space Saver', 'TV UHD-2160p', 'Anime 1080p')));

INSERT OR IGNORE INTO profile_format_scores (profile_id, custom_format_id, score)
SELECT a.profile_id, f.id, -10000 FROM altered_scored a JOIN custom_formats f ON f.name = a.format WHERE a.got = 1;

INSERT OR IGNORE INTO autopilot_cards (card_key, area, title, detail, next_step, href, choices_json, created_at, updated_at)
SELECT 'notice:upscaled', 'notice', 'Upscaled and interpolated releases aren''t grabbed any more',
       'StayArrwhile now recognises AI-upscaled and frame-interpolated releases and scores them -10000, so they''re never grabbed. '
         || 'Upscaled went into ' || COALESCE((SELECT group_concat(name, ', ') FROM (SELECT p.name FROM altered_scored a JOIN quality_profiles p ON p.id = a.profile_id
              WHERE a.format = 'Upscaled' AND a.got = 1 ORDER BY p.name)), 'none of your profiles') || '. '
         || 'Interpolated went into your film profiles, ' || COALESCE((SELECT group_concat(name, ', ') FROM (SELECT p.name FROM altered_scored a JOIN quality_profiles p ON p.id = a.profile_id
              WHERE a.format = 'Interpolated' AND a.got = 1 ORDER BY p.name)), 'none') || ', not your series ones: live TV is 50 or 60 fps. '
         || COALESCE('Your own score was kept in ' || (SELECT group_concat(name, ', ') FROM (SELECT DISTINCT p.name FROM altered_scored a JOIN quality_profiles p ON p.id = a.profile_id
              WHERE a.got = 0 ORDER BY p.name)) || '. ', '')
         || 'Change it in Profiles if you want them. '
         || 'And a 2160p file whose name gives no source now counts below a named Blu-ray 1080p, so the upgrade search may replace it.',
       'Files already in your library are scored again: an upscaled or interpolated one shows under Doesn''t fit, where Replace with a copy that fits swaps it, for a lower quality if that is what fits.',
       '/profiles',
       '[{"action":"open","label":"Open Profiles"},{"action":"dismiss","label":"Got it","primary":true}]',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE EXISTS (SELECT 1 FROM altered_scored WHERE got = 1);

DELETE FROM settings WHERE key = 'files.rescored_v043' AND EXISTS (SELECT 1 FROM altered_scored WHERE got = 1);

DROP TABLE altered_scored;

-- +goose Down
DELETE FROM autopilot_cards WHERE card_key = 'notice:upscaled';
DELETE FROM custom_formats WHERE name = 'Upscaled'
  AND specs_json = '[{"name":"Upscaled","implementation":"ReleaseFlagSpecification","negate":false,"required":false,"value":"upscaled"}]';
DELETE FROM custom_formats WHERE name = 'Interpolated'
  AND specs_json = '[{"name":"Interpolated","implementation":"ReleaseFlagSpecification","negate":false,"required":false,"value":"interpolated"}]';
