-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); run this by hand, with the server
-- stopped and a backup taken. The baseline holds nothing that cannot be taken
-- again: after the up migration runs again, the next library check takes it
-- silently.
DROP TABLE IF EXISTS library_playlist_items;
DROP TABLE IF EXISTS library_playlists;
DROP TABLE IF EXISTS library_saved_tracks;
DROP TABLE IF EXISTS library_state;
