-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); run this by hand, with the server
-- stopped and a backup taken. It deletes the data in the tables it drops.

DROP TABLE IF EXISTS playback_observations;
DROP TABLE IF EXISTS poller_state;
DROP TABLE IF EXISTS playback_state;
DROP TABLE IF EXISTS plays;
DROP TABLE IF EXISTS import_batches;
DROP TABLE IF EXISTS contexts;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS album_artists;
DROP TABLE IF EXISTS track_artists;
DROP TABLE IF EXISTS tracks;
DROP TABLE IF EXISTS albums;
DROP TABLE IF EXISTS artists;
