-- Inputs of manual runs (hero run --input name=value), as a JSON object
-- of strings. Checked against hero.yml when the run starts.
ALTER TABLE runs ADD COLUMN inputs TEXT NOT NULL DEFAULT '{}';
