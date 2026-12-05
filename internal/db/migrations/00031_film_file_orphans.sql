-- v0.4.3 · field notes item 127, audit R3-5: removing a film but keeping its
-- files left the film's file record, so Found on disk took the file as
-- owned and never offered it again. Removal now deletes the record (as
-- series removal already does); this drops the ones left before.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
DELETE FROM media_files WHERE kind = 'film' AND item_id NOT IN (SELECT id FROM films);

-- +goose Down
SELECT 1;
