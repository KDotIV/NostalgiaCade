-- Synthetic API contract fixture, not the private production migration schema.
-- This deliberately tiny catalog proves snapshot restore without migration SQL.
CREATE SCHEMA catalog;
CREATE TABLE catalog.genres (
  id text PRIMARY KEY, name text NOT NULL, display_order integer NOT NULL,
  target_entries integer NOT NULL
);
INSERT INTO catalog.genres VALUES ('synthetic', 'Synthetic test suite', 1, 1);
CREATE TABLE catalog.artifacts (created_by_subject text);
CREATE TABLE catalog.game_editions (game_key text);
CREATE TABLE catalog.emulator_releases (manifest jsonb);
CREATE TABLE catalog.onboarding_steps (step_key text);
