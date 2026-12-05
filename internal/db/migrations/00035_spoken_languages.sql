-- v0.4.4 · field notes item 174: a release that names no language was
-- taken to be in the title's original language, so for Snowpiercer (2013),
-- whose TMDB original language is Korean though most of its dialogue is
-- English, every untagged release was "Wrong language: Korean" for an
-- English profile, and nothing was grabbed. The language rule now judges
-- an untagged release by the languages the title is spoken in, which TMDB
-- lists with its details.
--
-- spoken_languages_json is a JSON array of language names ("english",
-- "korean"), as original_language holds one. '' means not fetched yet (a
-- title from the Radarr or Sonarr import, which don't carry it, until its
-- next refresh); '[]' means TMDB lists none.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
ALTER TABLE films ADD COLUMN spoken_languages_json TEXT NOT NULL DEFAULT '';
ALTER TABLE series ADD COLUMN spoken_languages_json TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE series DROP COLUMN spoken_languages_json;
ALTER TABLE films DROP COLUMN spoken_languages_json;
