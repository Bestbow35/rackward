package home

import "testing"

// A page saved before the card lines existed shows every line (decision 0104); a choice made is kept.
func TestLookLinesDefaultOn(t *testing.T) {
	old := ParseLook(`{"title":"Lab","target":"_self","status":"dot","stats":true,"max_group_columns":4,"header_style":"boxed"}`)
	if !old.ShowAddress || !old.ShowDevice || !old.ShowGuest || !old.ShowDescription {
		t.Errorf("an older page: %+v", old)
	}
	if old.Title != "Lab" || old.Target != "_self" {
		t.Errorf("the older page's own settings: %+v", old)
	}
	set := ParseLook(`{"target":"_blank","status":"dot","max_group_columns":4,"header_style":"boxed","show_address":false,"show_guest":false}`)
	if set.ShowAddress || set.ShowGuest || !set.ShowDevice || !set.ShowDescription {
		t.Errorf("chosen lines: %+v", set)
	}
	if d := DefaultLook(); !d.ShowAddress || !d.ShowDevice || !d.ShowGuest || !d.ShowDescription {
		t.Errorf("the default: %+v", d)
	}
}
