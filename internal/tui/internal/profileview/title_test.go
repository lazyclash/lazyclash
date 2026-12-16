package profileview

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestCropName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
		want  string
	}{
		{"Office (1)", 10, "Office (1)"},
		{"Office (1)", 9, "Offi… (1)"},
		{"Office (2)", 5, "… (2)"},
		{"常用订阅 (12)", 10, "常用… (12)"},
		{"常用订阅 (12)", 5, "…(12)"},
		{"常用订阅 (12)", 4, "(12)"},
		{"常用订阅 (12)", 3, "常…"},
		{"常用订阅 (12)", 0, ""},
		{"Office (A)", 8, "Office …"},
		{"Office ()", 8, "Office …"},
		{"Office (1) copy", 8, "Office …"},
	} {
		if got := CropName(tc.name, tc.width); got != tc.want || ansi.StringWidth(got) > tc.width {
			t.Errorf("CropName(%q, %d) = %q, want %q", tc.name, tc.width, got, tc.want)
		}
	}
}
