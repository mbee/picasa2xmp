package media

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"Vacances Été 2024", "vacances ete 2024"},
		{"Café_Crème.JPG", "cafe_creme.jpg"},
		{"NAÏVE_RESUMÉ", "naive_resume"},
		{"plain_file.png", "plain_file.png"},
		{"", ""},
	}

	for _, tc := range tests {
		got := Normalize(tc.input)
		if got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
