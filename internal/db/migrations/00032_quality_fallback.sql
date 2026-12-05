-- v0.4.3 · F16 quality fallback over time: a profile's fallback (what it
-- settles for once a title has waited long enough), and which titles use it.
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- fallback_json '' means the profile has no fallback of its own: the app
-- suggests one from its ladder (decision.SuggestFallback), so it follows the
-- profile's edits.
--
-- quality_fallbacks: one row per title (a film, a series or an album).
--   state 'on'  the fallback applies to the title's releases while it has no
--               file; decided_by says who turned it on ('autopilot', 'owner'
--               on the title page, or 'card': the owner accepted the
--               autopilot's Ask me card).
--   state 'off' the owner said no: 'owner' (the title page: never turned on
--               automatically again) or 'card' (Keep waiting: asked again
--               after another wait).
-- The row goes once the title has a file the profile itself allows, or the
-- title is removed.

-- +goose Up
ALTER TABLE quality_profiles ADD COLUMN fallback_json TEXT NOT NULL DEFAULT '';
CREATE TABLE quality_fallbacks (
    item_kind  TEXT    NOT NULL CHECK (item_kind IN ('film', 'series', 'album')),
    item_id    INTEGER NOT NULL,
    state      TEXT    NOT NULL CHECK (state IN ('on', 'off')),
    decided_by TEXT    NOT NULL CHECK (decided_by IN ('autopilot', 'owner', 'card')),
    since      INTEGER NOT NULL,
    PRIMARY KEY (item_kind, item_id)
);

-- +goose Down
DROP TABLE quality_fallbacks;
ALTER TABLE quality_profiles DROP COLUMN fallback_json;
