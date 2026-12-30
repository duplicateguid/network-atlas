-- The names that a model proposed for a device, oldest first.
ALTER TABLE enrichments ADD COLUMN proposed_names_json TEXT NOT NULL DEFAULT '[]';
