-- CF-259: public articles were indexed with their own contact details masked.
-- Index the affected ones again. The delay lets the new release take over
-- first: the old worker would store the masked text once more.
INSERT INTO outbox_events (uuid, event_name, organization_id, payload, available_at)
SELECT e.id, 'knowledge.article_published', a.organization_id,
       jsonb_build_object(
           'event_id', e.id, 'version', 1, 'tenant_id', a.organization_id,
           'entity_type', 'knowledge_articles', 'entity_id', a.id, 'entity_uuid', a.uuid,
           'occurred_at', to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
           'data', jsonb_build_object('article_uuid', a.uuid, 'version', a.published_version)),
       now() + interval '20 minutes'
FROM knowledge_articles a
JOIN knowledge_article_versions v
  ON v.organization_id = a.organization_id AND v.article_id = a.id AND v.version = a.published_version
CROSS JOIN LATERAL (SELECT gen_random_uuid() AS id WHERE a.id IS NOT NULL) e
WHERE a.deleted_at IS NULL AND v.visibility = 'public'
  AND EXISTS (SELECT 1 FROM knowledge_chunks c
              WHERE c.organization_id = a.organization_id AND c.article_id = a.id
                AND c.content ~ '\[PII_(PHONE|EMAIL|ADDRESS|COMPANY)_');
