-- Add database engine column to support both PostgreSQL and MariaDB (e.g. for Snipe-IT)

ALTER TABLE databases ADD COLUMN engine TEXT NOT NULL DEFAULT 'postgres';
