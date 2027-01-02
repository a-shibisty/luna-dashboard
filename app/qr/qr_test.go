package qr

import (
	"strings"
	"testing"
)

// The generator polynomials and a known code's remainder (the standard's
// example: "HELLO WORLD" data of a 1-M code).
func TestReedSolomon(t *testing.T) {
	data := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	want := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	got := remainder(data, generator(10))
	if string(got) != string(want) {
		t.Fatalf("remainder %v, want %v", got, want)
	}
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		text string
		size int
	}{{"A", 21}, {strings.Repeat("x", 14), 21}, {strings.Repeat("x", 15), 25}, {"https://shibisty.com/invite/" + strings.Repeat("a", 43), 37}, {strings.Repeat("y", 180), 53}} {
		q, err := Encode(c.text)
		if err != nil || q.Size != c.size {
			t.Fatalf("%q: size %v, %v; want %d", c.text, q, err, c.size)
		}
		// The three finders' centres are dark, their rings' gaps light.
		for _, p := range [][2]int{{3, 3}, {q.Size - 4, 3}, {3, q.Size - 4}} {
			if !q.Dark(p[0], p[1]) || q.Dark(p[0]+2, p[1]) || !q.Dark(p[0]+3, p[1]) {
				t.Fatalf("%q: the finder at %v", c.text, p)
			}
		}
		if svg := q.SVG(4); !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `viewBox="0 0 `) {
			t.Fatalf("svg: %.60s", svg)
		}
	}
	if _, err := Encode(strings.Repeat("z", 181)); err != ErrTooLong {
		t.Fatalf("a long text: %v", err)
	}
}
