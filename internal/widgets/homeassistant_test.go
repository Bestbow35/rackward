package widgets

import "testing"

// Home Assistant renders templates for administrators only, so the blocks a
// card starts with are counted from the states.
func TestHomeAssistantDefaults(t *testing.T) {
	entity := func(id, state string) any { return map[string]any{"entity_id": id, "state": state} }
	states := []any{entity("person.a", "home"), entity("person.b", "not_home"), entity("light.hall", "on"), entity("lighthouse.x", "on"), "odd"}
	for _, r := range haRows(&Conf{}) {
		if r["template"] != "" {
			t.Errorf("%s needs an administrator", r["label"])
		}
		if got, want := haCount(states, r["count"], r["is"]), map[string]string{"person": "1 / 2", "light": "1 / 1", "switch": "0 / 0"}[r["count"]]; got != want {
			t.Errorf("%s: %s, want %s", r["label"], got, want)
		}
	}
}
