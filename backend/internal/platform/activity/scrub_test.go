package activity

import (
	"reflect"
	"testing"
)

func TestScrub(t *testing.T) {
	t.Parallel()
	in := map[string]any{
		"email":        "ayse.yilmaz@example.com",
		"owner_email":  "x@y.tr",
		"name":         "Ayşe",
		"owner_name":   "Ayşe Yılmaz",
		"phone":        "+90555",
		"tax_number":   "1234567890",
		"password":     "secret",
		"roles":        []any{"agent"},
		"user_uuid":    "4a0b",
		"fields":       []string{"company", "name"},
		"nested":       map[string]any{"customer_phone": "1", "status": "ok", "emails": []any{"b@c.d"}},
		"slug":         "acme",
		"already_role": "owner",
	}
	got := Scrub(in)
	want := map[string]any{
		"name":         "Ayşe",
		"email":        "a***@example.com",
		"owner_email":  "x***@y.tr",
		"roles":        []any{"agent"},
		"user_uuid":    "4a0b",
		"fields":       []string{"company", "name"},
		"nested":       map[string]any{"status": "ok", "emails": []any{"b***@c.d"}},
		"slug":         "acme",
		"already_role": "owner",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Scrub =\n%#v\nwant\n%#v", got, want)
	}
	if Scrub(nil) != nil {
		t.Fatal("nil payload")
	}
	if MaskEmail("no-at") != "***" || MaskEmail("") != "" {
		t.Fatal("MaskEmail edge cases")
	}
}

func TestDropEmails(t *testing.T) {
	t.Parallel()
	got := DropEmails(map[string]any{
		"Email": "a***@b.c", "owner_email": "x", "role": "viewer",
		"nested": map[string]any{"emails": []any{"x"}, "status": "ok"},
		"list":   []any{map[string]any{"email": "x", "id": 1}},
	})
	want := map[string]any{"role": "viewer", "nested": map[string]any{"status": "ok"}, "list": []any{map[string]any{"id": 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DropEmails = %#v, want %#v", got, want)
	}
}
