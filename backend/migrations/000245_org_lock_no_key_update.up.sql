-- CF-255: the credit and revenue functions serialize per organization with a
-- row lock on organizations. FOR UPDATE also blocks the FOR KEY SHARE lock that
-- every insert referencing the organization takes (outbox_events, messages,
-- ai_runs), which deadlocked with conversation locks. FOR NO KEY UPDATE keeps
-- the functions serialized against each other without blocking those inserts.
DO $$
DECLARE
  f record;
  def text;
BEGIN
  FOR f IN SELECT p.oid FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
           WHERE n.nspname = current_schema()
             AND p.proname IN ('ai_wallet_reserve', 'ai_wallet_release', 'billing_capture_revenue')
  LOOP
    def := pg_get_functiondef(f.oid);
    def := replace(def, 'FROM organizations WHERE id=org_id FOR UPDATE;', 'FROM organizations WHERE id=org_id FOR NO KEY UPDATE;');
    EXECUTE def;
  END LOOP;
END $$;
