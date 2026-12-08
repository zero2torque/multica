-- Dropping the table discards every stored issue secret; that is the point of
-- rolling the feature back. Run agent_secrets decrypt first if the values are
-- also stored elsewhere.
DROP TABLE IF EXISTS issue_secret;
