package authz

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// modelSource is the access model in the OpenFGA modeling language. It is the
// only definition; parseModel reads it.
//
//go:embed model.fga
var modelSource string

// ref names a type, or one relation of a type: team, team#member.
type ref struct{ typ, relation string }

// fromRef is "relation from tupleset": whoever has relation on the object that
// the tupleset relation points to.
type fromRef struct{ relation, tupleset string }

// relationDef is the union of its parts.
type relationDef struct {
	direct   []ref
	computed []string
	from     []fromRef
}

// model maps type -> relation -> definition.
type model map[string]map[string]relationDef

// structural relations are read from the organization's own tables, so Write
// refuses them.
var structural = map[ref]bool{
	{TypeOrganization, owner}:  true,
	{TypeOrganization, Member}: true,
	{TypeTeam, Parent}:         true,
	{TypeTeam, "lead"}:         true,
	{TypeTeam, Member}:         true,
	{TypeDepartment, Parent}:   true,
	{TypeDepartment, Member}:   true,
	{TypeTask, Viewer}:         true,
}

var (
	defineRE = regexp.MustCompile(`^define ([a-z_]+): (.+)$`)
	directRE = regexp.MustCompile(`^\[([^\[\]]+)\]$`)
	nameRE   = regexp.MustCompile(`^[a-z_]+$`)
)

// parseModel reads the part of the OpenFGA language this module uses: direct
// types, "or" and "relation from tupleset". Anything else ("and", "but not",
// conditions, wildcards) is an error rather than a silently wider grant.
func parseModel(src string) (model, error) {
	m := model{}
	typ, header := "", []string{}
	for i, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fail := func(msg string) (model, error) { return nil, fmt.Errorf("authz model line %d: %s: %q", i+1, msg, line) }
		if name, ok := strings.CutPrefix(line, "type "); ok {
			if !nameRE.MatchString(name) || m[name] != nil {
				return fail("bad or repeated type")
			}
			typ, m[name] = name, map[string]relationDef{}
			continue
		}
		if typ == "" {
			header = append(header, line)
			continue
		}
		if line == "relations" {
			continue
		}
		match := defineRE.FindStringSubmatch(line)
		if match == nil {
			return fail("not supported")
		}
		if _, ok := m[typ][match[1]]; ok {
			return fail("repeated relation")
		}
		def, err := parseDefinition(match[2])
		if err != nil {
			return fail(err.Error())
		}
		m[typ][match[1]] = def
	}
	if !slices.Equal(header, []string{"model", "schema 1.1"}) {
		return nil, fmt.Errorf("authz model: want schema 1.1, got %q", header)
	}
	return m, m.validate()
}

func parseDefinition(src string) (relationDef, error) {
	def := relationDef{}
	for i, part := range strings.Split(src, " or ") {
		part = strings.TrimSpace(part)
		if list := directRE.FindStringSubmatch(part); list != nil && i == 0 {
			for _, item := range strings.Split(list[1], ",") {
				typ, relation, hasRelation := strings.Cut(strings.TrimSpace(item), "#")
				if !nameRE.MatchString(typ) || (hasRelation && !nameRE.MatchString(relation)) {
					return def, fmt.Errorf("bad type %q", item)
				}
				def.direct = append(def.direct, ref{typ, relation})
			}
			continue
		}
		if relation, tupleset, ok := strings.Cut(part, " from "); ok && nameRE.MatchString(relation) && nameRE.MatchString(tupleset) {
			def.from = append(def.from, fromRef{relation, tupleset})
			continue
		}
		if !nameRE.MatchString(part) {
			return def, fmt.Errorf("bad term %q", part)
		}
		def.computed = append(def.computed, part)
	}
	return def, nil
}

// validate checks that every name a definition uses exists.
func (m model) validate() error {
	has := func(typ, relation string) bool { _, ok := m[typ][relation]; return ok }
	for typ, relations := range m {
		for name, def := range relations {
			bad := func(what string) error { return fmt.Errorf("authz model: %s#%s uses unknown %s", typ, name, what) }
			for _, d := range def.direct {
				if m[d.typ] == nil || (d.relation != "" && !has(d.typ, d.relation)) {
					return bad(d.typ + "#" + d.relation)
				}
			}
			for _, c := range def.computed {
				if !has(typ, c) {
					return bad(c)
				}
			}
			for _, f := range def.from {
				if !has(typ, f.tupleset) {
					return bad(f.tupleset)
				}
				for _, d := range m[typ][f.tupleset].direct {
					if d.relation != "" || !has(d.typ, f.relation) {
						return bad(f.relation + " from " + f.tupleset)
					}
				}
			}
		}
	}
	return nil
}

// askable are the relations for Check and ListObjects.
var askable = []string{CanView, CanEdit, CanManage, CanCreateProjects, CanEditSettings, CanManageMembers, CanManageRoles}

// storable reports whether Write may store the tuple: a system role or the
// owner department, or a custom role on a department or team.
func (m model) storable(t Tuple) bool {
	if t.Relation == Custom || t.Role != 0 {
		view := Tuple{Object: t.Object, Relation: Viewer, Subject: t.Subject}
		return t.Relation == Custom && t.Role > 0 && (t.Object.Type == TypeDepartment || t.Object.Type == TypeTeam) && m.allows(view)
	}
	return m.allows(t) && !slices.Contains(askable, t.Relation) &&
		!structural[ref{t.Object.Type, t.Relation}] && t.Subject.Type != TypeOrganization
}

// allows reports whether the model lets the tuple exist.
func (m model) allows(t Tuple) bool {
	return slices.Contains(m[t.Object.Type][t.Relation].direct, ref{t.Subject.Type, t.Subject.Relation})
}

// asks reports whether Check and ListObjects may ask for the relation.
func (m model) asks(typ, relation string) bool {
	_, ok := m[typ][relation]
	return ok && slices.Contains(askable, relation)
}
