-- Plays record the track's length when they are written, and an imported play
-- of a track first seen in the import was written while the track was still a
-- name-only stub with length 0, so the minimum listened share
-- (stats.min_listened_percent) had nothing to take a share of. From now on the
-- metadata enrichment fills plays.duration_ms when it learns a track's length;
-- this fills it for the plays already stored. It only touches plays whose length
-- is 0 and a track whose length is known, so running it again changes nothing.
UPDATE plays SET duration_ms = (SELECT t.duration_ms FROM tracks t WHERE t.id = plays.track_id)
WHERE duration_ms = 0 AND EXISTS (SELECT 1 FROM tracks t WHERE t.id = plays.track_id AND t.duration_ms > 0);
