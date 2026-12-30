package tun

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPreviousGrantRequiresExactAccountInstanceServiceAndKey(t *testing.T) {
	id := Identity{Service: "lazyclash-test", Instance: strings.Repeat("a", 24)}
	owner, key := hash("account"), strings.Repeat("b", 48)
	g := previousReceipt{Account: owner, Key: hash(key), Instance: id.Instance, Service: id.Service}
	raw, _ := json.Marshal(g)
	if yes, err := id.matchesPreviousGrant(raw, key, owner); err != nil || !yes {
		t.Fatalf("missing valid grant: %v", err)
	}
	for _, other := range []Identity{
		{Service: "lazyclash-independent", Instance: id.Instance},
		{Service: id.Service, Instance: strings.Repeat("c", 24)},
	} {
		if yes, err := other.matchesPreviousGrant(raw, key, owner); err != nil || yes {
			t.Fatal("claimed another installation's grant")
		}
	}
	if yes, err := id.matchesPreviousGrant(raw, key, hash("changed")); err == nil || yes {
		t.Fatal("accepted different account")
	}
	if yes, err := id.matchesPreviousGrant(raw, key+"1", owner); err == nil || yes {
		t.Fatal("accepted incorrect key")
	}
	if yes, err := id.matchesPreviousGrant(append(raw, ' '), key, owner); err == nil || yes {
		t.Fatal("accepted modified receipt")
	}
}
