package pavipama

import (
	"encoding/json"
	"testing"
)

// A cart line answers to every id lineFor accepts (barcode, ref, id), while its
// public id stays key().
func TestCartLineAliasesMatchLineFor(t *testing.T) {
	var pc paviCart
	if err := json.Unmarshal([]byte(`{"items":[{"id":"77","barcode":"8410001","ref":"REF-9","description":"Milk","amount":2,"purchaseUm":"PZ","price":1}]}`), &pc); err != nil {
		t.Fatal(err)
	}
	l := pc.toStore().Lines[0]
	if l.ID != "8410001" {
		t.Fatalf("public id = %q", l.ID)
	}
	for _, id := range []string{"8410001", "REF-9", "77"} {
		if q, _ := lineFor(&pc, id); q != 2 || !l.Is(id) {
			t.Errorf("id %s: lineFor qty %v, CartLine.Is %v", id, q, l.Is(id))
		}
	}
	if l.Is("other") || l.Is("") {
		t.Error("line answers to an id lineFor rejects")
	}
}
