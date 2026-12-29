package usecase

import (
	"encoding/json"
	"fmt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	"reflect"
	"slices"
	"strings"
)

var fields = []string{"uuid", "number", "status", "priority", "subject", "channel_type", "source", "inbox.uuid", "contact.uuid", "contact.name", "contact.email", "contact.phone", "company.uuid", "company.name", "assignee.uuid", "team_id", "tag_uuids", "unread_count", "message_count", "last_message_direction", "hours_since_created", "hours_since_updated", "hours_since_inbound", "hours_waiting", "sla_breached", "clock.hour", "clock.weekday", "screen.page_url", "screen.page_path", "screen.last_event", "screen.event_names"}
var operators = []string{"eq", "neq", "contains", "not_contains", "in", "not_in", "gt", "gte", "lt", "lte", "exists", "not_exists"}

func validateCondition(c model.Condition, depth int, n *int) error {
	return validateTree(c, depth, n, func(f string) bool { return slices.Contains(fields, f) || isCustomFieldPath(f) })
}

// ValidateConditions checks a tree over the given fields: the rules of another
// module (TMS-28) have their own.
func ValidateConditions(c model.Condition, fields []string) error {
	n := 0
	return validateTree(c, 0, &n, func(f string) bool { return slices.Contains(fields, f) })
}

func validateTree(c model.Condition, depth int, n *int, known func(field string) bool) error {
	*n++
	if depth > 8 || *n > 128 {
		return fmt.Errorf("condition tree exceeds depth 8 or 128 nodes")
	}
	groups := 0
	if c.All != nil {
		groups++
	}
	if c.Any != nil {
		groups++
	}
	if c.Field != "" {
		groups++
	}
	if groups != 1 {
		return fmt.Errorf("condition must contain exactly one of all, any or field")
	}
	if c.All != nil || c.Any != nil {
		if c.Operator != "" || c.Value != nil {
			return fmt.Errorf("groups cannot contain operators or values")
		}
		for _, sub := range append(append([]model.Condition{}, c.All...), c.Any...) {
			if err := validateTree(sub, depth+1, n, known); err != nil {
				return err
			}
		}
		return nil
	}
	if !known(c.Field) {
		return fmt.Errorf("unknown condition field: %s", c.Field)
	}
	if !slices.Contains(operators, c.Operator) {
		return fmt.Errorf("unknown condition operator: %s", c.Operator)
	}
	if c.Operator == "in" || c.Operator == "not_in" {
		if _, ok := c.Value.([]any); !ok {
			return fmt.Errorf("in operator requires an array")
		}
	}
	if slices.Contains([]string{"gt", "gte", "lt", "lte"}, c.Operator) {
		if _, ok := c.Value.(float64); !ok {
			return fmt.Errorf("numeric comparison requires a number")
		}
	}
	return nil
}

// customFieldPrefixes are the custom field paths a condition may test: the
// conversation's own fields and, since CF-196, the contact's and company's.
// List fields compare by option id, the catalog key shared with SLA
// policies and article audiences.
var customFieldPrefixes = []string{"custom_fields.", "contact.custom_fields.", "company.custom_fields."}

func isCustomFieldPath(field string) bool {
	if len(field) > 180 {
		return false
	}
	for _, p := range customFieldPrefixes {
		if key, ok := strings.CutPrefix(field, p); ok && key != "" && !strings.Contains(key, ".") {
			return true
		}
	}
	return false
}

func lookup(data map[string]any, path string) (any, bool) {
	var cur any = data
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, cur != nil
}

// Matches reports whether the data satisfies the conditions.
func Matches(c model.Condition, data map[string]any) bool { return matches(c, data) }

func matches(c model.Condition, data map[string]any) bool {
	if c.All != nil {
		for _, s := range c.All {
			if !matches(s, data) {
				return false
			}
		}
		return true
	}
	if c.Any != nil {
		for _, s := range c.Any {
			if matches(s, data) {
				return true
			}
		}
		return false
	}
	v, exists := lookup(data, c.Field)
	switch c.Operator {
	case "exists":
		return exists
	case "not_exists":
		return !exists
	}
	// Missing data never satisfies a comparison, including negated comparisons.
	if !exists {
		return false
	}
	switch c.Operator {
	case "eq":
		return reflect.DeepEqual(v, c.Value)
	case "neq":
		return !reflect.DeepEqual(v, c.Value)
	case "contains", "not_contains":
		found := false
		switch x := v.(type) {
		case string:
			if y, ok := c.Value.(string); ok {
				found = strings.Contains(x, y)
			}
		case []any:
			for _, item := range x {
				if reflect.DeepEqual(item, c.Value) {
					found = true
					break
				}
			}
		default:
			return false
		}
		if c.Operator == "not_contains" {
			return !found
		}
		return found
	case "in", "not_in":
		found := false
		for _, item := range c.Value.([]any) {
			if reflect.DeepEqual(item, v) {
				found = true
				break
			}
		}
		if c.Operator == "not_in" {
			return !found
		}
		return found
	case "gt", "gte", "lt", "lte":
		x, ok := v.(float64)
		y, yok := c.Value.(float64)
		if !ok || !yok {
			return false
		}
		switch c.Operator {
		case "gt":
			return x > y
		case "gte":
			return x >= y
		case "lt":
			return x < y
		case "lte":
			return x <= y
		}
	}
	return false
}

// DecodeRule reads the stored conditions and actions of a rule.
func DecodeRule(rule db.AutomationRule) (model.Condition, []model.Action, error) {
	return decodeRule(rule.Conditions, rule.Actions)
}

func decodeRule(conditions, actions []byte) (model.Condition, []model.Action, error) {
	var c model.Condition
	var a []model.Action
	if err := json.Unmarshal(conditions, &c); err != nil {
		return c, a, err
	}
	err := json.Unmarshal(actions, &a)
	return c, a, err
}

// ConditionFields lists the conversation fields a condition may test
// (custom_fields.<key>, contact.custom_fields.<key> and
// company.custom_fields.<key> are accepted too).
func ConditionFields() []string { return slices.Clone(fields) }

// ConditionOperators lists the condition operators.
func ConditionOperators() []string { return slices.Clone(operators) }
