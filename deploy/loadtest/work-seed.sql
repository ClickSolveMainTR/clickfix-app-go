-- Load test data of the work management module (TMS-89), on top of seed-demo:
-- 500 members, 20 projects with 10,000 tasks, one chat channel with 200
-- messages per project, and the demo conversations linked as requests.
--
-- Only for the throwaway load test database. Writes past the application (no
-- domain events, no audit records); run search-reindex afterwards. Run once on
-- a freshly seeded database.
\set ON_ERROR_STOP on

BEGIN;

DO $$
BEGIN
  IF current_database() <> 'clickfix_loadtest' THEN
    RAISE EXCEPTION 'refusing to seed load data into database %', current_database();
  END IF;
END $$;

CREATE TEMP TABLE lt_org ON COMMIT DROP AS
SELECT id FROM organizations WHERE slug = 'demo-anadolu-yazilim';

-- The accounts share the password of a demo account, so the run can log in.
INSERT INTO users (email, password_hash, name, surname, status, email_verified_at)
SELECT 'load' || lpad(n::text, 3, '0') || '@loadtest.example.com', u.password_hash, 'Yük', 'Kullanıcı ' || n, 'active', now()
FROM generate_series(1, 500) n
CROSS JOIN users u
WHERE u.email = 'burak.sahin@anadolu-yazilim.example.com';

CREATE TEMP TABLE lt_users ON COMMIT DROP AS
SELECT id, substring(email from 5 for 3)::int AS n FROM users WHERE email LIKE 'load%@loadtest.example.com';

-- The same organization role as the demo agent the hash comes from.
INSERT INTO organization_members (organization_id, user_id, role_id)
SELECT o.id, u.id, m.role_id
FROM lt_org o
CROSS JOIN lt_users u
JOIN users a ON a.email = 'burak.sahin@anadolu-yazilim.example.com'
JOIN organization_members m ON m.organization_id = o.id AND m.user_id = a.id;

INSERT INTO organization_member_roles (organization_id, member_id, role_id)
SELECT m.organization_id, m.id, m.role_id
FROM organization_members m
JOIN lt_users u ON u.id = m.user_id
ON CONFLICT DO NOTHING;

CREATE TEMP TABLE lt_departments ON COMMIT DROP AS
SELECT d.id, (row_number() OVER (ORDER BY d.id) - 1)::int AS n
FROM departments d JOIN lt_org o ON o.id = d.organization_id;

INSERT INTO department_members (organization_id, department_id, user_id)
SELECT o.id, d.id, u.id
FROM lt_org o CROSS JOIN lt_users u
JOIN lt_departments d ON d.n = u.n % (SELECT count(*) FROM lt_departments);

-- Agents see the requests of their own teams, so everyone is in one.
INSERT INTO team_members (organization_id, team_id, user_id, role)
SELECT o.id, t.id, u.id, 'member'
FROM lt_org o CROSS JOIN lt_users u
JOIN (
    SELECT id, organization_id, (row_number() OVER (PARTITION BY organization_id ORDER BY id) - 1)::int AS n,
           (count(*) OVER (PARTITION BY organization_id))::int AS total
    FROM teams
) t ON t.organization_id = o.id AND t.n = u.n % t.total;

INSERT INTO work_projects (organization_id, owner_department_id, key, name, description, privacy)
SELECT o.id, d.id, 'LT' || p, 'Yük testi projesi ' || p, 'Yük testi verisi.', 'internal'
FROM lt_org o CROSS JOIN generate_series(1, 20) p
JOIN lt_departments d ON d.n = p % (SELECT count(*) FROM lt_departments);

CREATE TEMP TABLE lt_projects ON COMMIT DROP AS
SELECT w.id, w.owner_department_id, substring(w.key from 3)::int AS n
FROM work_projects w JOIN lt_org o ON o.id = w.organization_id
WHERE w.key ~ '^LT[0-9]+$';

INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
SELECT o.id, 'project', p.id, 'parent', 'department', p.owner_department_id, ''
FROM lt_org o CROSS JOIN lt_projects p;

-- Every user is on three projects: 75 members per project.
CREATE TEMP TABLE lt_members ON COMMIT DROP AS
SELECT p.id AS project_id, u.id AS user_id, CASE WHEN u.n % 25 = 0 THEN 'manager' ELSE 'editor' END AS role
FROM lt_users u
CROSS JOIN generate_series(0, 2) k
JOIN lt_projects p ON p.n = (u.n + k * 7) % 20 + 1;

INSERT INTO work_project_members (organization_id, project_id, user_id, role)
SELECT o.id, m.project_id, m.user_id, m.role FROM lt_org o CROSS JOIN lt_members m;

INSERT INTO work_relation_tuples (organization_id, object_type, object_id, relation, subject_type, subject_id, subject_relation)
SELECT o.id, 'project', m.project_id, m.role, 'user', m.user_id, '' FROM lt_org o CROSS JOIN lt_members m;

CREATE TEMP TABLE lt_items ON COMMIT DROP AS
SELECT i.id, i.kind, (row_number() OVER (PARTITION BY i.kind ORDER BY i.sort_order, i.id) - 1)::int AS n,
       (count(*) OVER (PARTITION BY i.kind))::int AS total
FROM work_config_items i
JOIN work_config_sets s ON s.organization_id = i.organization_id AND s.id = i.set_id
JOIN lt_org o ON o.id = s.organization_id
WHERE s.project_id IS NULL AND s.department_id IS NULL AND i.kind IN ('status', 'priority');

CREATE TEMP TABLE lt_assignees ON COMMIT DROP AS
SELECT project_id, user_id, (row_number() OVER (PARTITION BY project_id ORDER BY user_id) - 1)::int AS n,
       (count(*) OVER (PARTITION BY project_id))::int AS total
FROM lt_members;

INSERT INTO work_tasks (organization_id, project_id, number, title, description, status_id, priority_id, assignee_user_id, due_date, created_by)
SELECT o.id, p.id, t,
       (ARRAY['Rapor ekranı', 'Fatura aktarımı', 'Giriş hatası', 'Bildirim ayarı', 'Arama sonucu', 'Mobil sürüm'])[t % 6 + 1] || ' düzeltmesi ' || t,
       'Yük testi için oluşturulan görev. Müşteri geri bildirimi incelenecek.',
       s.id, r.id, a.user_id, current_date + (t % 60), a.user_id
FROM lt_org o
CROSS JOIN lt_projects p
CROSS JOIN generate_series(1, 500) t
JOIN lt_items s ON s.kind = 'status' AND s.n = t % s.total
JOIN lt_items r ON r.kind = 'priority' AND r.n = t % r.total
JOIN lt_assignees a ON a.project_id = p.id AND a.n = t % a.total;

INSERT INTO internal_threads (organization_id, kind, title, created_by)
SELECT o.id, 'channel', 'Yük testi kanalı ' || p.n, a.user_id
FROM lt_org o CROSS JOIN lt_projects p
JOIN lt_assignees a ON a.project_id = p.id AND a.n = 0;

INSERT INTO work_channels (organization_id, thread_id, project_id)
SELECT t.organization_id, t.id, p.id
FROM internal_threads t
JOIN lt_org o ON o.id = t.organization_id
JOIN lt_projects p ON t.title = 'Yük testi kanalı ' || p.n
WHERE t.kind = 'channel';

INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id)
SELECT c.organization_id, c.thread_id, a.user_id, 'Yük testi mesajı ' || m || ': sürüm notları hazır.', gen_random_uuid()
FROM work_channels c
JOIN lt_projects p ON p.id = c.project_id
CROSS JOIN generate_series(1, 200) m
JOIN lt_assignees a ON a.project_id = p.id AND a.n = m % a.total;

INSERT INTO work_requests (conversation_id, organization_id, project_id)
SELECT c.id, c.organization_id, p.id
FROM conversations c
JOIN lt_org o ON o.id = c.organization_id
JOIN lt_projects p ON p.n = c.id % 20 + 1
ON CONFLICT (conversation_id) DO NOTHING;

COMMIT;

ANALYZE;

SELECT (SELECT count(*) FROM users WHERE email LIKE 'load%@loadtest.example.com') AS users,
       (SELECT count(*) FROM work_project_members) AS project_members,
       (SELECT count(*) FROM work_tasks) AS tasks,
       (SELECT count(*) FROM internal_messages) AS messages,
       (SELECT count(*) FROM work_requests) AS requests;
