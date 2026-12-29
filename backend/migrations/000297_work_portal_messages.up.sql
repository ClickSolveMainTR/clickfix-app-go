-- TMS-47: the messages a customer sees in the portal, and the only place that
-- says so. The messages, their files and the links to the files read it.
--
-- Never notes, events or replies that were not sent. When a conversation of
-- somebody outside their company was merged into this one (or into the one it
-- was split from), the other customer's messages stay hidden, and so do the
-- replies up to then: nothing tells anymore whom they answered.
CREATE VIEW work_portal_visible_messages AS
SELECT v.organization_id, v.account_id, v.conversation_id, m.id AS message_id
FROM work_portal_visible_requests v
JOIN conversations c ON c.organization_id = v.organization_id AND c.id = v.conversation_id
JOIN messages m ON m.organization_id = c.organization_id AND m.conversation_id = c.id
LEFT JOIN contacts ct ON ct.organization_id = m.organization_id AND ct.id = m.sender_contact_id
WHERE NOT m.private AND m.deleted_at IS NULL AND m.kind NOT IN ('note', 'event')
  AND ((m.direction = 'in' AND (m.sender_contact_id IS NULL OR m.sender_contact_id = c.contact_id OR ct.company_id = c.company_id))
       OR (m.direction = 'out' AND m.status IN ('sent', 'delivered', 'read')
           AND NOT EXISTS (
               SELECT 1 FROM conversations o
               WHERE o.organization_id = c.organization_id
                 AND (o.merged_into_id = c.id OR o.merged_into_id IN (
                      SELECT l.from_id FROM conversation_links l
                      WHERE l.organization_id = c.organization_id AND l.to_id = c.id AND l.kind = 'parent'))
                 AND o.contact_id <> c.contact_id AND (o.company_id = c.company_id) IS NOT TRUE
                 AND o.merged_at >= m.created_at)));
