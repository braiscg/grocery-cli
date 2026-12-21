package store

import "testing"

func TestCartLineIs(t *testing.T) {
	l := CartLine{ID: "5d1f-uuid", Aliases: []string{"100200", ""}}
	for id, want := range map[string]bool{"5d1f-uuid": true, "100200": true, "": false, "1002": false} {
		if got := l.Is(id); got != want {
			t.Errorf("Is(%q) = %v, want %v", id, got, want)
		}
	}
}
