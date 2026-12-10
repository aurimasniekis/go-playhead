-- Manual rollback of the matching _up migration. PlayHead applies only _up
-- files (the schema is forward-only); run this by hand, with the server
-- stopped and a backup taken. It deletes the data in the tables it drops.

DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS api_tokens;
DROP TABLE IF EXISTS oidc_flows;
DROP TABLE IF EXISTS oidc_links;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS recovery_codes;
DROP TABLE IF EXISTS totp_enrollments;
DROP TABLE IF EXISTS users;
