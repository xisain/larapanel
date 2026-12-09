-- Per-project Laravel Nightwatch Agent (Supervisor) configuration

ALTER TABLE sites ADD COLUMN nightwatch_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sites ADD COLUMN nightwatch_port INTEGER NOT NULL DEFAULT 0;
