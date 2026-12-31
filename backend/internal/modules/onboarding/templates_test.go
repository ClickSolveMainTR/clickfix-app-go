package onboarding

import (
	"strings"
	"testing"
)

func TestTemplatesLoad(t *testing.T) {
	templates, err := LoadTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if len(templates) < 8 {
		t.Fatalf("want at least 8 templates, got %d", len(templates))
	}
	seen := map[string]bool{}
	for _, tpl := range templates {
		if seen[tpl.Key] {
			t.Fatalf("duplicate template key %s", tpl.Key)
		}
		seen[tpl.Key] = true
		items := tpl.Plan.Items()
		kinds := map[string]int{}
		keys := map[string]bool{}
		for _, it := range items {
			if keys[it.Key] {
				t.Fatalf("%s: duplicate item key %s", tpl.Key, it.Key)
			}
			keys[it.Key] = true
			kinds[it.Kind]++
		}
		for _, k := range []string{KindTeam, KindTag, KindBusinessHours, KindSLAPolicy, KindCannedReply, KindMacro,
			KindCustomField, KindForm, KindCollection, KindArticle, KindWidget, KindAIPersona, KindRoutingRule, KindView, KindSurvey} {
			if kinds[k] == 0 {
				t.Errorf("%s: no %s items", tpl.Key, k)
			}
		}
		// Normalize must not have dropped anything the template author wrote.
		raw, _ := templateFS.ReadFile("templates/" + tpl.Key + ".json")
		if strings.Count(string(raw), `"shortcut"`) != kinds[KindCannedReply] {
			t.Errorf("%s: a canned reply was dropped by Normalize", tpl.Key)
		}
		if strings.Count(string(raw), `"intent"`) != kinds[KindAIProcedure] {
			t.Errorf("%s: a procedure was dropped by Normalize", tpl.Key)
		}
	}
}

// MCF-6: a question the knowledge base answers ("iade nasıl yapılır") is no
// reason to hand over; the keywords are for a person and for serious cases.
func TestTemplateHandoffKeywordsNameNoTopics(t *testing.T) {
	templates, err := LoadTemplates()
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range templates {
		for _, word := range tpl.Plan.AIAgent.HandoffKeywords {
			if word == "iade" || word == "iptal" {
				t.Errorf("%s: handoff keyword %q is a topic", tpl.Key, word)
			}
		}
	}
}

func TestMergeHandoffKeywords(t *testing.T) {
	for name, tc := range map[string]struct {
		current any
		plan    []string
		want    string
	}{
		"no config yet":       {nil, []string{"avukat"}, "insan,temsilci,human,agent,avukat"},
		"the owner's own":     {[]any{"yönetici"}, []string{"avukat", "yönetici"}, "yönetici,avukat"},
		"plan without a list": {nil, nil, "insan,temsilci,human,agent"},
	} {
		if got := strings.Join(mergeHandoffKeywords(tc.current, tc.plan), ","); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
	many := make([]string, 40)
	for i := range many {
		many[i] = strings.Repeat("a", i+1)
	}
	if got := mergeHandoffKeywords(nil, many); len(got) != maxHandoffKeywords || got[0] != "insan" {
		t.Errorf("the limit must keep the defaults: %v", got)
	}
}
