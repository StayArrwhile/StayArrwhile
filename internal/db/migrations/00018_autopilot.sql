-- v0.4.0 · The autopilot: stalled-download rescue (F8), a self-healing
-- Needs you (F13) and the VPN guard (F15), all from one remediation engine.
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- Downloads remember what the rescue rules saw:
--   private     1 when the torrent is private (its .torrent says so, the
--               client says so, or its indexer is a private site): "never for
--               private trackers" leaves it alone;
--   stall_kind  the rule a download is breaking now (no_seeders, metadata,
--               slow; '' = none) and stall_since since when, so a restart
--               doesn't start the clock again;
--   rescue      '' (the rules apply), asked (a Needs you card asks the
--               owner), kept (the owner said keep waiting: left alone) or
--               gave_up (it was rescued too often; a card says so);
--   heal_tries  how many times a held-up import was retried by itself, and
--   heal_at     when the next try is due (0 = none).
--
-- autopilot_log is every step the autopilot took or offered, with its
-- reason, for Activity and the weekly report later. autopilot_cards are the
-- open Needs you cards it raised (one per problem, by key); a card is
-- deleted once it is dealt with, and the log keeps the record.
--
-- vpn_paused lists the torrents the VPN guard paused (every category), so it
-- resumes exactly those and never one the owner paused themselves.

-- +goose Up
ALTER TABLE downloads ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
ALTER TABLE downloads ADD COLUMN stall_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN stall_since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE downloads ADD COLUMN rescue TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN heal_tries INTEGER NOT NULL DEFAULT 0;
ALTER TABLE downloads ADD COLUMN heal_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE autopilot_log (
    id          INTEGER PRIMARY KEY,
    at          INTEGER NOT NULL,
    -- area: stalled | imports | subtitles | vpn
    area        TEXT    NOT NULL,
    item_kind   TEXT    NOT NULL DEFAULT '',
    item_id     INTEGER NOT NULL DEFAULT 0,
    download_id INTEGER REFERENCES downloads (id) ON DELETE SET NULL,
    title       TEXT    NOT NULL DEFAULT '',
    -- action: rescued | asked | kept | gave_up | retried | healed | paused |
    -- resumed | warned | stopped | resolved
    action      TEXT    NOT NULL,
    -- outcome: done | failed | waiting
    outcome     TEXT    NOT NULL DEFAULT 'done',
    reason      TEXT    NOT NULL DEFAULT '',
    detail      TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX autopilot_log_at ON autopilot_log (at);
CREATE INDEX autopilot_log_item ON autopilot_log (area, item_kind, item_id, at);

CREATE TABLE autopilot_cards (
    id           INTEGER PRIMARY KEY,
    card_key     TEXT    NOT NULL UNIQUE,
    area         TEXT    NOT NULL,
    item_kind    TEXT    NOT NULL DEFAULT '',
    item_id      INTEGER NOT NULL DEFAULT 0,
    download_id  INTEGER REFERENCES downloads (id) ON DELETE CASCADE,
    title        TEXT    NOT NULL,
    detail       TEXT    NOT NULL DEFAULT '',
    next_step    TEXT    NOT NULL DEFAULT '',
    href         TEXT    NOT NULL DEFAULT '',
    -- tried_json: what was tried, in words, oldest first.
    tried_json   TEXT    NOT NULL DEFAULT '[]',
    -- choices_json: [{"action": "...", "label": "...", "primary": true}].
    choices_json TEXT    NOT NULL DEFAULT '[]',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);

CREATE TABLE vpn_paused (
    client_id INTEGER NOT NULL REFERENCES download_clients (id) ON DELETE CASCADE,
    hash      TEXT    NOT NULL,
    title     TEXT    NOT NULL DEFAULT '',
    paused_at INTEGER NOT NULL,
    PRIMARY KEY (client_id, hash)
);

-- +goose Down
DROP TABLE vpn_paused;
DROP TABLE autopilot_cards;
DROP INDEX autopilot_log_item;
DROP INDEX autopilot_log_at;
DROP TABLE autopilot_log;
ALTER TABLE downloads DROP COLUMN heal_at;
ALTER TABLE downloads DROP COLUMN heal_tries;
ALTER TABLE downloads DROP COLUMN rescue;
ALTER TABLE downloads DROP COLUMN stall_since;
ALTER TABLE downloads DROP COLUMN stall_kind;
ALTER TABLE downloads DROP COLUMN private;
