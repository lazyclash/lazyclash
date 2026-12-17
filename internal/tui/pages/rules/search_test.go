package rules

import (
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestRuleSearchMatchesOriginalNumbersAndSeparateFields(t *testing.T) {
	m := New(i18n.New(i18n.English))
	m.Received, m.Snapshot.State = true, "ready"
	m.Snapshot.Rules = []controller.Rule{
		{Index: 0, Type: "DOMAIN", Payload: "one.example", Proxy: "DIRECT"},
		{Index: 9, Type: "DOMAIN", Payload: "ten.example", Proxy: "REJECT"},
	}
	for _, tc := range []struct {
		query string
		regex bool
		want  []int
	}{
		{"#1", false, []int{0, 9}},
		{"index:0", false, []int{0}},
		{"^#1$", true, []int{0}},
		{"^index:9$", true, []int{9}},
		{"^REJECT$", true, []int{9}},
		{"^DOMAIN.*one", true, nil},
	} {
		m.Search.SetValue(tc.query)
		m.Regex = tc.regex
		list := m.List(false)
		var got []int
		for _, row := range list.Rows {
			got = append(got, row.Index)
		}
		if list.MatchErr != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q regex=%v: got %v, err %v, want %v", tc.query, tc.regex, got, list.MatchErr, tc.want)
		}
	}
}
