-- Data-loss note: drops the per-call AI usage detail; ai_runs and
-- assistant_usage (the per-run records) are untouched.
DROP TABLE IF EXISTS ai_usage;
