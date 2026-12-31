-- Drops the paused and opt-out state of Messora conversations (MCF-3). The
-- next events rebuild it; until then ClickFix treats every conversation as
-- not paused and every contact as not opted out.
DROP TABLE IF EXISTS messora_contacts;
DROP TABLE IF EXISTS messora_conversations;
