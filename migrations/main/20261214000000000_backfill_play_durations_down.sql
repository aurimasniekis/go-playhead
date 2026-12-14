-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); there is nothing to undo here. The
-- backfilled lengths are the tracks' real lengths, the same value the play
-- would have had if the track had been known when it was imported, and the
-- earlier value (0) cannot be told from a play that never had a length. Restore
-- the pre-migration backup (<path>.pre-<version>.bak) to get the old rows back.

SELECT 1;
