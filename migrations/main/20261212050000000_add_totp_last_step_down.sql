-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); run this by hand, with the server
-- stopped and a backup taken. It deletes the data in the tables it drops.

ALTER TABLE users DROP COLUMN totp_last_step;
