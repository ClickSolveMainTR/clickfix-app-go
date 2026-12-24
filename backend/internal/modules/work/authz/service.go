package authz

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// cacheTTL only bounds how long dead entries stay in Redis; the version in the
// key keeps answers correct.
const cacheTTL = 60 * time.Second

// store reads the access data of an organization.
type store interface {
	// version changes in the same commit as the access data.
	version(ctx context.Context, orgID int64) (int64, error)
	// snapshot runs fn on one consistent view of version and tuples.
	snapshot(ctx context.Context, orgID int64, fn func(version int64, read readTuples) error) error
	// on returns the stored tuples that count on one object.
	on(ctx context.Context, orgID int64, object Object) ([]Tuple, error)
}

// Service is the Checker and Writer of the server.
//
// What a person can reach is cached in Redis under
// app:{env}:workauthz:{org}:{version}:{type}:{id}. The version is read from
// PostgreSQL for every question, so a revoked access is gone with the commit
// that revoked it. Redis errors fall back to PostgreSQL; a PostgreSQL error is
// returned and means no.
type Service struct {
	store  store
	model  model
	rdb    *redis.Client
	prefix string
}

var (
	_ Checker = (*Service)(nil)
	_ Writer  = (*Service)(nil)
)

// New builds the service. rdb may be nil (no cache).
func New(pool *pgxpool.Pool, q *db.Queries, rdb *redis.Client, appEnv string) (*Service, error) {
	return newService(pgStore{pool: pool, q: q}, rdb, appEnv)
}

func newService(st store, rdb *redis.Client, appEnv string) (*Service, error) {
	m, err := parsedModel()
	if err != nil {
		return nil, err
	}
	env := strings.TrimSpace(appEnv)
	if env == "" {
		env = "dev"
	}
	return &Service{store: st, model: m, rdb: rdb, prefix: "app:" + env + ":workauthz:"}, nil
}

// Check implements Checker.
func (s *Service) Check(ctx context.Context, orgID int64, subject Subject, relation string, object Object) (bool, error) {
	ids, err := s.ListObjects(ctx, orgID, subject, relation, object.Type)
	if err != nil {
		return false, err
	}
	_, ok := slices.BinarySearch(ids, object.ID)
	return ok, nil
}

// ListObjects implements Checker.
func (s *Service) ListObjects(ctx context.Context, orgID int64, subject Subject, relation, objectType string) ([]int64, error) {
	if subject != User(subject.ID) {
		return nil, fmt.Errorf("%w: cannot ask about %+v", ErrInvalid, subject)
	}
	if !s.model.asks(objectType, relation) {
		return nil, fmt.Errorf("%w: cannot ask for %s on %s", ErrInvalid, relation, objectType)
	}
	all, err := s.reached(ctx, orgID, subject)
	if err != nil {
		return nil, err
	}
	if ids := all[reachKey(objectType, relation)]; ids != nil {
		return ids, nil
	}
	return []int64{}, nil
}

func (s *Service) reached(ctx context.Context, orgID int64, subject Subject) (reached, error) {
	if s.rdb != nil {
		version, err := s.store.version(ctx, orgID)
		if err != nil {
			return nil, fmt.Errorf("authz: read version: %w", err)
		}
		if raw, err := s.rdb.Get(ctx, s.key(orgID, version, subject)).Bytes(); err == nil {
			var out reached
			if json.Unmarshal(raw, &out) == nil {
				return out, nil
			}
		}
	}
	var out reached
	var version int64
	err := s.store.snapshot(ctx, orgID, func(v int64, read readTuples) error {
		var err error
		version = v
		out, err = s.model.reach(ctx, subject, read)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("authz: read tuples: %w", err)
	}
	if s.rdb != nil {
		if raw, err := json.Marshal(out); err == nil {
			s.rdb.Set(ctx, s.key(orgID, version, subject), raw, cacheTTL)
		}
	}
	return out, nil
}

func (s *Service) key(orgID, version int64, subject Subject) string {
	return fmt.Sprintf("%s%d:%d:%s:%d", s.prefix, orgID, version, subject.Type, subject.ID)
}

// Write implements Writer. Users, teams and departments of added tuples must
// belong to the organization; the caller vouches for the project.
func (s *Service) Write(ctx context.Context, q *db.Queries, orgID int64, add, remove []Tuple) error {
	_, err := s.Change(ctx, q, orgID, add, remove)
	return err
}

// Change is Write that also returns how many tuples were stored or removed; 0
// means everything was already so.
func (s *Service) Change(ctx context.Context, q *db.Queries, orgID int64, add, remove []Tuple) (int64, error) {
	changed := int64(0)
	for _, t := range slices.Concat(add, remove) {
		if t.Object.ID <= 0 || t.Subject.ID <= 0 || !s.model.allows(t) ||
			structural[ref{t.Object.Type, t.Relation}] || t.Subject.Type == TypeOrganization {
			return 0, fmt.Errorf("%w: cannot store %+v", ErrInvalid, t)
		}
	}
	if err := lockRecords(ctx, q, orgID, add); err != nil {
		return 0, err
	}
	for _, t := range remove {
		n, err := q.WorkRemoveTuple(ctx, db.WorkRemoveTupleParams{
			OrganizationID: orgID, ObjectType: t.Object.Type, ObjectID: t.Object.ID, Relation: t.Relation,
			SubjectType: t.Subject.Type, SubjectID: t.Subject.ID, SubjectRelation: t.Subject.Relation,
		})
		if err != nil {
			return 0, fmt.Errorf("authz: remove tuple: %w", err)
		}
		changed += n
	}
	for _, t := range add {
		n, err := q.WorkAddTuple(ctx, db.WorkAddTupleParams{
			OrganizationID: orgID, ObjectType: t.Object.Type, ObjectID: t.Object.ID, Relation: t.Relation,
			SubjectType: t.Subject.Type, SubjectID: t.Subject.ID, SubjectRelation: t.Subject.Relation,
		})
		if err != nil {
			return 0, fmt.Errorf("authz: add tuple: %w", err)
		}
		changed += n
	}
	return changed, nil
}

// DeleteObject implements Writer.
func (s *Service) DeleteObject(ctx context.Context, q *db.Queries, orgID int64, object Object) error {
	if s.model[object.Type] == nil {
		return fmt.Errorf("%w: unknown type %q", ErrInvalid, object.Type)
	}
	return q.WorkDeleteObjectTuples(ctx, db.WorkDeleteObjectTuplesParams{OrganizationID: orgID, Type: object.Type, ID: object.ID})
}

// lockRecords checks that the users, teams and departments of the tuples are
// in the organization and keeps them from being deleted until the caller's
// transaction ends.
func lockRecords(ctx context.Context, q *db.Queries, orgID int64, tuples []Tuple) error {
	ids := map[string][]int64{}
	want := func(typ string, id int64) {
		if !slices.Contains(ids[typ], id) {
			ids[typ] = append(ids[typ], id)
		}
	}
	for _, t := range tuples {
		want(t.Object.Type, t.Object.ID)
		want(t.Subject.Type, t.Subject.ID)
	}
	if slices.ContainsFunc(ids[TypeOrganization], func(id int64) bool { return id != orgID }) {
		return fmt.Errorf("%w: another organization", ErrInvalid)
	}
	for _, l := range []struct {
		typ  string
		lock func(ids []int64) ([]int64, error)
	}{
		{TypeUser, func(ids []int64) ([]int64, error) {
			return q.WorkLockMembers(ctx, db.WorkLockMembersParams{OrganizationID: orgID, Ids: ids})
		}},
		{TypeDepartment, func(ids []int64) ([]int64, error) {
			return q.WorkLockDepartments(ctx, db.WorkLockDepartmentsParams{OrganizationID: orgID, Ids: ids})
		}},
		{TypeTeam, func(ids []int64) ([]int64, error) {
			return q.WorkLockTeams(ctx, db.WorkLockTeamsParams{OrganizationID: orgID, Ids: ids})
		}},
	} {
		if len(ids[l.typ]) == 0 {
			continue
		}
		found, err := l.lock(ids[l.typ])
		if err != nil {
			return fmt.Errorf("authz: check %s: %w", l.typ, err)
		}
		if len(found) != len(ids[l.typ]) {
			return fmt.Errorf("%w: %s is not in the organization", ErrInvalid, l.typ)
		}
	}
	return nil
}

// pgStore is the PostgreSQL store.
type pgStore struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

func (p pgStore) version(ctx context.Context, orgID int64) (int64, error) {
	return p.q.WorkAuthzVersion(ctx, orgID)
}

func (p pgStore) snapshot(ctx context.Context, orgID int64, fn func(version int64, read readTuples) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, p.pool, opts, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		version, err := q.WorkAuthzVersion(ctx, orgID)
		if err != nil {
			return err
		}
		return fn(version, tupleReader(q, orgID))
	})
}

func (p pgStore) on(ctx context.Context, orgID int64, object Object) ([]Tuple, error) {
	rows, err := p.q.WorkTuplesByObject(ctx, db.WorkTuplesByObjectParams{OrganizationID: orgID, ObjectType: object.Type, ObjectID: object.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Tuple, 0, len(rows))
	for _, r := range rows {
		out = append(out, Tuple{Object: object, Relation: r.Relation, Subject: Subject{Type: r.SubjectType, ID: r.SubjectID, Relation: r.SubjectRelation}})
	}
	return out, nil
}

// tupleReader reads the tuples of an organization with q.
func tupleReader(q *db.Queries, orgID int64) readTuples {
	return func(ctx context.Context, subjectType string, ids []int64) ([]Tuple, error) {
		rows, err := q.WorkTuplesBySubjects(ctx, db.WorkTuplesBySubjectsParams{OrganizationID: orgID, SubjectType: subjectType, SubjectIds: ids})
		if err != nil {
			return nil, err
		}
		out := make([]Tuple, 0, len(rows))
		for _, r := range rows {
			out = append(out, Tuple{
				Object: Object{Type: r.ObjectType, ID: r.ObjectID}, Relation: r.Relation,
				Subject: Subject{Type: r.SubjectType, ID: r.SubjectID, Relation: r.SubjectRelation},
			})
		}
		return out, nil
	}
}
