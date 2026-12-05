-- v0.2.1 · Page access per user (field notes F7).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- pages_json lists the pages a member or kids account may open, as a JSON
-- array of discover, requests, overview, films, series, music and forecast;
-- '' means the role's defaults (Discover and Requests). landing_page is
-- where they arrive ('' = the default, Discover). The owner and admins
-- always see every page, so neither column applies to them.

-- +goose Up
ALTER TABLE users ADD COLUMN pages_json TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN landing_page TEXT NOT NULL DEFAULT '';

-- Existing members and kids accounts get the new defaults too (Discover and
-- Requests, landing on Discover), as new accounts do: the owner's choice on
-- 25 Nov 2026. Their columns stay '' (the role's defaults), so nothing here
-- updates them. (To keep their old access instead, this was the line:
-- UPDATE users SET pages_json = '[all seven pages]', landing_page = 'overview'
-- WHERE role IN ('member', 'kids').)

-- +goose Down
ALTER TABLE users DROP COLUMN landing_page;
ALTER TABLE users DROP COLUMN pages_json;
