package lock

import (
	"strings"
	"testing"
)

func TestGenerateChallenge(t *testing.T) {
	c, err := GenerateChallenge(300)
	if err != nil {
		t.Fatal(err)
	}
	if len(c) != 300 {
		t.Fatalf("len = %d, want 300", len(c))
	}
	for _, r := range c {
		if !strings.ContainsRune(charset, r) {
			t.Fatalf("char %q not in charset", r)
		}
	}
}

func TestVerify(t *testing.T) {
	tests := []struct {
		name, challenge, input string
		ok                     bool
		pos                    int
	}{
		{"equal", "aB3!", "aB3!", true, 0},
		{"mismatch in middle", "aB3!", "aX3!", false, 2},
		{"short", "aB3!", "aB", false, 0},
		{"long", "aB3!", "aB3!x", false, 0},
		{"empty", "aB3!", "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Verify(tt.challenge, tt.input)
			if r.OK != tt.ok || r.Position != tt.pos {
				t.Fatalf("Verify = %+v, want ok=%v pos=%d", r, tt.ok, tt.pos)
			}
			if r.RequiredLen != len(tt.challenge) || r.TypedLen != len(tt.input) {
				t.Fatalf("lens = %d/%d", r.TypedLen, r.RequiredLen)
			}
		})
	}
	r := Verify("aB3!", "aX3!")
	if r.Expected != "B" || r.Got != "X" {
		t.Fatalf("expected/got = %q/%q", r.Expected, r.Got)
	}
}

func TestFormatChallenge(t *testing.T) {
	got := FormatChallenge(strings.Repeat("a", 150), 70)
	lines := strings.Split(got, "\n")
	if len(lines) != 3 || len(lines[0]) != 70 || len(lines[2]) != 10 {
		t.Fatalf("unexpected lines: %v", lines)
	}
}
