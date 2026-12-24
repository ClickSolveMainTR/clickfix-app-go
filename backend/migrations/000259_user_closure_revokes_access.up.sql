-- TMS-5: closing an account ends everything that was issued to it. A trigger
-- covers every way to disable a user (the person, a platform admin, bulk
-- actions, import rollback) in the same transaction. Enabling the account
-- again brings nothing back.
CREATE FUNCTION revoke_disabled_user_access() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Also the sessions this person opened as somebody else.
    UPDATE refresh_tokens SET revoked_at = now()
    WHERE (user_id = NEW.id OR impersonator_user_id = NEW.id) AND revoked_at IS NULL;
    -- Codes and tokens go with their grant.
    DELETE FROM mcp_oauth_grants WHERE user_id = NEW.id;
    UPDATE public_api_keys SET revoked_at = now() WHERE user_id = NEW.id AND revoked_at IS NULL;
    -- Temporary work management access ends now, also when it has not started
    -- (the window needs starts_at < expires_at). The expiry job removes the
    -- rows and writes the audit log and the events.
    UPDATE work_relation_tuples
    SET starts_at = LEAST(starts_at, now() - INTERVAL '1 second'), expires_at = now()
    WHERE subject_type = 'user' AND subject_id = NEW.id AND expires_at > now();
    UPDATE work_project_members
    SET starts_at = LEAST(starts_at, now() - INTERVAL '1 second'), expires_at = now()
    WHERE user_id = NEW.id AND expires_at > now();
    RETURN NULL;
END $$;

CREATE TRIGGER trg_users_revoke_disabled_access
    AFTER UPDATE OF status ON users FOR EACH ROW
    WHEN (NEW.status = 'disabled' AND OLD.status <> 'disabled')
    EXECUTE FUNCTION revoke_disabled_user_access();
