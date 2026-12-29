-- TMS-11: append-only audit log of work management, one hash chain per
-- organization. The application connects as the owner of the tables, so
-- REVOKE would not stop it; triggers refuse UPDATE, DELETE and TRUNCATE for
-- every role (as billing_guard_append_only does).
--
-- No foreign keys, on purpose: CASCADE would delete the log with an
-- organization or a user, and RESTRICT would keep them from being deleted.
-- The rows cannot be cleaned later, so they hold ids only: no names, e-mail
-- addresses, IP addresses or user agents (KVKK).

-- The end of each chain. It puts concurrent writers in order, and shows when
-- rows are missing at the end.
CREATE TABLE work_audit_heads (
    organization_id BIGINT PRIMARY KEY,
    seq BIGINT NOT NULL,
    hash BYTEA NOT NULL
);

CREATE TABLE work_audit_events (
    id BIGSERIAL PRIMARY KEY,
    uuid UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    organization_id BIGINT NOT NULL,
    -- seq, created_at, prev_hash and hash are set by the insert trigger.
    seq BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    -- actor_id: users, ai_agents or work_portal_accounts, by actor_type.
    actor_type TEXT NOT NULL CHECK (actor_type IN ('user', 'agent', 'customer', 'system')),
    actor_id BIGINT,
    impersonator_user_uuid UUID,
    via_support BOOLEAN NOT NULL DEFAULT false,
    client TEXT NOT NULL CHECK (client IN ('web', 'mobile', 'worker')),
    request_id TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    resource TEXT NOT NULL,
    resource_uuid UUID,
    payload JSONB NOT NULL DEFAULT '{}',
    prev_hash BYTEA NOT NULL,
    hash BYTEA NOT NULL,
    CONSTRAINT work_audit_events_seq_uq UNIQUE (organization_id, seq),
    CONSTRAINT work_audit_events_actor_ck CHECK ((actor_type = 'system') = (actor_id IS NULL))
);

-- The hash of a row: every column but the hash itself. The time is a number,
-- so the time zone of the session does not matter.
CREATE FUNCTION work_audit_hash(e work_audit_events) RETURNS bytea LANGUAGE sql STABLE AS $$
    SELECT sha256(convert_to(jsonb_build_object(
        'id', e.id, 'uuid', e.uuid, 'organization_id', e.organization_id, 'seq', e.seq,
        'created_at', (extract(epoch FROM e.created_at) * 1000000)::bigint,
        'actor_type', e.actor_type, 'actor_id', e.actor_id,
        'impersonator_user_uuid', e.impersonator_user_uuid, 'via_support', e.via_support,
        'client', e.client, 'request_id', e.request_id,
        'action', e.action, 'resource', e.resource, 'resource_uuid', e.resource_uuid,
        'payload', e.payload, 'prev_hash', encode(e.prev_hash, 'hex')
    )::text, 'UTF8'))
$$;

CREATE FUNCTION work_audit_chain() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    head work_audit_heads;
BEGIN
    INSERT INTO work_audit_heads (organization_id, seq, hash)
    VALUES (NEW.organization_id, 0, decode(repeat('00', 32), 'hex'))
    ON CONFLICT (organization_id) DO NOTHING;
    SELECT * INTO head FROM work_audit_heads WHERE organization_id = NEW.organization_id FOR UPDATE;
    NEW.seq := head.seq + 1;
    NEW.created_at := clock_timestamp();
    NEW.prev_hash := head.hash;
    NEW.hash := work_audit_hash(NEW);
    UPDATE work_audit_heads SET seq = NEW.seq, hash = NEW.hash WHERE organization_id = NEW.organization_id;
    RETURN NEW;
END $$;

CREATE FUNCTION work_audit_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'WORK_AUDIT_APPEND_ONLY' USING ERRCODE = '23514';
END $$;

CREATE TRIGGER trg_work_audit_chain BEFORE INSERT ON work_audit_events
    FOR EACH ROW EXECUTE FUNCTION work_audit_chain();
CREATE TRIGGER trg_work_audit_immutable BEFORE UPDATE OR DELETE ON work_audit_events
    FOR EACH ROW EXECUTE FUNCTION work_audit_guard();
CREATE TRIGGER trg_work_audit_no_truncate BEFORE TRUNCATE ON work_audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION work_audit_guard();
-- A head only moves to the next number.
CREATE TRIGGER trg_work_audit_head_forward BEFORE UPDATE ON work_audit_heads
    FOR EACH ROW WHEN (NEW.organization_id <> OLD.organization_id OR NEW.seq <> OLD.seq + 1)
    EXECUTE FUNCTION work_audit_guard();
CREATE TRIGGER trg_work_audit_head_no_delete BEFORE DELETE ON work_audit_heads
    FOR EACH ROW EXECUTE FUNCTION work_audit_guard();
CREATE TRIGGER trg_work_audit_head_no_truncate BEFORE TRUNCATE ON work_audit_heads
    FOR EACH STATEMENT EXECUTE FUNCTION work_audit_guard();

-- The first number where the chain of an organization does not hold: a changed,
-- missing or foreign row, or an end that differs from the head. NULL: intact.
CREATE FUNCTION work_audit_broken_seq(org bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    WITH chain AS (
        SELECT e.seq, e.hash, e.prev_hash, work_audit_hash(e) AS expected,
               lag(e.hash) OVER (ORDER BY e.seq) AS before,
               row_number() OVER (ORDER BY e.seq) AS n
        FROM work_audit_events e WHERE e.organization_id = org
    ), ends AS (
        SELECT COALESCE(l.seq, 0) AS last_seq, l.hash AS last_hash, COALESCE(h.seq, 0) AS head_seq, h.hash AS head_hash
        FROM (SELECT 1) one
        LEFT JOIN (SELECT c.seq, c.hash FROM chain c ORDER BY c.seq DESC LIMIT 1) l ON true
        LEFT JOIN work_audit_heads h ON h.organization_id = org
    )
    SELECT min(b.seq) FROM (
        SELECT min(c.n) AS seq FROM chain c
        WHERE c.seq <> c.n OR c.hash <> c.expected OR c.prev_hash <> COALESCE(c.before, decode(repeat('00', 32), 'hex'))
        UNION ALL
        SELECT LEAST(last_seq, head_seq) + 1 FROM ends WHERE last_seq <> head_seq
        UNION ALL
        SELECT last_seq FROM ends WHERE last_seq = head_seq AND last_hash <> head_hash
    ) b
$$;
