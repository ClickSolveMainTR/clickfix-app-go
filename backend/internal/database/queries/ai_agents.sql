-- name: AIAgentConfig :one
SELECT * FROM ai_agent_configs WHERE organization_id=$1;
-- name: AIAgentSaveConfig :one
INSERT INTO ai_agent_configs(organization_id,config,updated_by) VALUES($1,$2,$3)
ON CONFLICT(organization_id) DO UPDATE SET config=excluded.config,updated_by=excluded.updated_by,revision=ai_agent_configs.revision+1 RETURNING *;
-- name: AIAgentClaim :one
INSERT INTO ai_agent_jobs(organization_id,conversation_id,message_id,task) VALUES($1,$2,$3,$4)
ON CONFLICT(organization_id,message_id,task) DO NOTHING RETURNING *;
-- name: AIAgentRelease :execrows
-- Gives a claimed job back, so that the deferred message can be claimed again
-- (MCF-11). Only a job that has not ended.
DELETE FROM ai_agent_jobs WHERE organization_id=$1 AND id=$2 AND status='running';
-- name: AIAgentFinish :exec
UPDATE ai_agent_jobs j SET status=sqlc.arg(status),
run_uuid=(SELECT a.uuid FROM ai_runs a WHERE a.organization_id=j.organization_id AND a.uuid=sqlc.narg(run_uuid)::uuid),
result=sqlc.arg(result),reason=sqlc.arg(reason)
WHERE j.organization_id=sqlc.arg(organization_id) AND j.id=sqlc.arg(id) AND j.status='running' ;
-- name: AIAgentJobs :many
SELECT j.* FROM ai_agent_jobs j JOIN conversations c ON c.organization_id=j.organization_id AND c.id=j.conversation_id
WHERE j.organization_id=$1 AND c.uuid=$2 ORDER BY j.id DESC LIMIT $3 OFFSET $4;
-- name: AIAgentJobCount :one
SELECT count(*) FROM ai_agent_jobs j JOIN conversations c ON c.organization_id=j.organization_id AND c.id=j.conversation_id
WHERE j.organization_id=$1 AND c.uuid=$2;
-- name: AIAgentMessages :many
SELECT * FROM (SELECT * FROM messages WHERE organization_id=$1 AND conversation_id=$2 AND deleted_at IS NULL
AND NOT private AND direction IN ('in','out') ORDER BY id DESC LIMIT 30) m ORDER BY id;
-- name: AIAgentHumanSince :one
SELECT EXISTS(SELECT 1 FROM messages WHERE organization_id=$1 AND conversation_id=$2
AND id>sqlc.arg(trigger_id)::bigint AND direction='out' AND sender_type='agent' AND deleted_at IS NULL)::boolean;
-- name: AIAgentOwnerCheck :one
-- What the old rule and the recorded owner say about a conversation, in one
-- snapshot (MCF-14).
SELECT c.uuid,c.owner_type,(c.owner_changed_at IS NOT NULL)::boolean AS recorded,c.status,
 (c.assignee_user_id IS NOT NULL)::boolean AS assigned,
 EXISTS(SELECT 1 FROM messages m WHERE m.organization_id=c.organization_id AND m.conversation_id=c.id
  AND m.direction='out' AND m.sender_type='agent' AND m.deleted_at IS NULL)::boolean AS person_wrote
FROM conversations c WHERE c.organization_id=$1 AND c.id=$2;
-- name: AIAgentStale :exec
UPDATE ai_agent_jobs SET status='unknown',reason='Interrupted execution; review AI run before retrying'
WHERE organization_id=$1 AND status='running' AND created_at<now()-interval '10 minutes';
-- name: AIAgentLockConfig :one
SELECT * FROM ai_agent_configs WHERE organization_id=$1 FOR SHARE;
-- name: AIAgentSuperseded :one
-- Whether the answer to trigger_id is left to a newer customer message's own
-- job. Not once the oldest message this answer covers has waited longer than
-- wait_limit_seconds (MCF-7): somebody who keeps writing is answered too.
-- Answered is every message up to the trigger of an AI answer (a message that
-- arrived while it was written is not), and everything before an agent's
-- message or a handoff notice. A message older than an hour is history, not
-- somebody waiting.
SELECT (EXISTS(SELECT 1 FROM messages n WHERE n.organization_id=sqlc.arg(organization_id) AND n.conversation_id=sqlc.arg(conversation_id)
  AND n.id>sqlc.arg(trigger_id)::bigint AND n.direction='in' AND n.deleted_at IS NULL)
AND NOT EXISTS(SELECT 1 FROM messages w WHERE w.organization_id=sqlc.arg(organization_id) AND w.conversation_id=sqlc.arg(conversation_id)
  AND w.id<=sqlc.arg(trigger_id)::bigint AND w.direction='in' AND w.deleted_at IS NULL
  AND w.created_at<=now()-make_interval(secs => sqlc.arg(wait_limit_seconds)::int) AND w.created_at>now()-interval '1 hour'
  AND w.id>COALESCE((SELECT max(CASE WHEN o.content_attributes ? 'ai_trigger_message_uuid' THEN COALESCE(o.reply_to_id,o.id) ELSE o.id END)
    FROM messages o WHERE o.organization_id=sqlc.arg(organization_id) AND o.conversation_id=sqlc.arg(conversation_id)
    AND o.direction='out' AND NOT o.private AND o.deleted_at IS NULL
    AND (o.sender_type='agent' OR o.content_attributes ? 'ai_trigger_message_uuid' OR o.content_attributes->>'auto_reply' IN ('handoff','handoff_followup'))),0)))::boolean;

-- name: AIAgentResolution :one
-- A question or a courtesy alone resolves nothing (CF-262).
INSERT INTO ai_resolutions(organization_id,conversation_id)
SELECT c.organization_id,c.id FROM conversations c
WHERE c.organization_id=$1 AND c.uuid=$2 AND c.status='resolved'
AND EXISTS(SELECT 1 FROM ai_agent_jobs j WHERE j.organization_id=c.organization_id AND j.conversation_id=c.id AND j.task='reply' AND j.status='completed'
  AND j.reason NOT IN ('Question sent to the customer','Courtesy reply sent'))
AND EXISTS(SELECT 1 FROM messages m WHERE m.organization_id=c.organization_id AND m.conversation_id=c.id AND m.sender_type='bot' AND m.status IN ('sent','delivered','read') AND m.deleted_at IS NULL)
AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.organization_id=c.organization_id AND m.conversation_id=c.id AND m.sender_type='agent' AND m.direction='out' AND m.deleted_at IS NULL)
ON CONFLICT DO NOTHING RETURNING *;
-- name: AIAgentQuestionsAsked :one
-- Clarifying questions the agent sent in a conversation (CF-262).
SELECT count(*) FROM ai_agent_jobs WHERE organization_id=sqlc.arg(organization_id) AND conversation_id=sqlc.arg(conversation_id)
AND task='reply' AND status='completed' AND reason='Question sent to the customer';
-- name: AIAgentContactHistory :many
SELECT uuid,subject,status,created_at,last_message_preview FROM conversations
WHERE organization_id=$1 AND contact_id=$2 AND deleted_at IS NULL AND id<>sqlc.arg(current_conversation_id)
ORDER BY created_at DESC LIMIT 10;

-- name: AIAgentEnableChannel :one
-- A newly connected channel type joins an existing, active agent config
-- (CF-243). Idempotent: no row when the config is missing, off, already
-- lists the type or is at the 20-channel limit.
UPDATE ai_agent_configs SET
  config = jsonb_set(config, '{channels}',
    (CASE WHEN jsonb_typeof(config->'channels') = 'array' THEN config->'channels' ELSE '[]'::jsonb END)
    || to_jsonb(sqlc.arg(channel_type)::text)),
  revision = revision + 1
WHERE organization_id = sqlc.arg(organization_id)
  AND COALESCE(config->>'mode', 'off') <> 'off'
  AND NOT (CASE WHEN jsonb_typeof(config->'channels') = 'array' THEN config->'channels' ELSE '[]'::jsonb END) ? sqlc.arg(channel_type)::text
  AND jsonb_array_length(CASE WHEN jsonb_typeof(config->'channels') = 'array' THEN config->'channels' ELSE '[]'::jsonb END) < 20
RETURNING revision;

-- name: AIAgentRecentReplies :many
-- The newest reply jobs with their conversation (CF-263). summary is the
-- model's or the masked text, never the raw message.
SELECT j.uuid, j.status, j.reason, j.created_at, j.updated_at, j.run_uuid,
  COALESCE(j.result->>'summary', '')::text AS summary,
  c.uuid AS conversation_uuid, c.number AS conversation_number, c.channel_type,
  GREATEST(EXTRACT(EPOCH FROM j.updated_at - m.created_at), 0)::float8 AS seconds
FROM ai_agent_jobs j
JOIN conversations c ON c.organization_id = j.organization_id AND c.id = j.conversation_id AND c.deleted_at IS NULL
JOIN messages m ON m.organization_id = j.organization_id AND m.id = j.message_id
WHERE j.organization_id = $1 AND j.task = 'reply' AND j.status <> 'skipped'
ORDER BY j.id DESC LIMIT $2;

-- name: AIAgentReplyCounts :many
SELECT status, reason, count(*) AS total FROM ai_agent_jobs
WHERE organization_id = sqlc.arg(organization_id) AND task = 'reply' AND status <> 'skipped'
  AND created_at >= sqlc.arg(since)::timestamptz
GROUP BY status, reason;

-- name: AIAgentReplySeconds :one
-- Median wait of the customers the agent answered: message to queued answer.
SELECT COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY GREATEST(EXTRACT(EPOCH FROM j.updated_at - m.created_at), 0)), 0)::float8 AS median
FROM ai_agent_jobs j JOIN messages m ON m.organization_id = j.organization_id AND m.id = j.message_id
WHERE j.organization_id = sqlc.arg(organization_id) AND j.task = 'reply' AND j.status = 'completed'
  AND j.created_at >= sqlc.arg(since)::timestamptz;
