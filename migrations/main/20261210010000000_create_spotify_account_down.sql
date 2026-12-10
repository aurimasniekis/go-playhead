-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); run this by hand, with the server
-- stopped and a backup taken. It deletes the data in the tables it drops.

DROP TABLE IF EXISTS spotify_oauth_states;
DROP TABLE IF EXISTS spotify_account;
