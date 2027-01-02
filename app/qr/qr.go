// Package qr makes QR codes (Model 2, byte mode, error correction M,
// versions 1 to 9: up to 180 bytes) — enough for a link. It is here
// because the dashboard shows a link's code without asking any other
// service for it: a link that lets someone into a project is not sent
// to a third party to be drawn.
package qr

import (
	"errors"
	"strconv"
	"strings"
)

// ErrTooLong: the text does not fit into a version 9 code.
var ErrTooLong = errors.New("qr: the text is too long")

// Code is a QR code: Size modules a side; Dark reports a module.
type Code struct {
	Size int
	m    [][]bool
}

// Dark reports whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool { return c.m[y][x] }

// version: the codewords of the error correction of a block, and the data
// codewords of each block (level M).
var versions = [...]struct {
	ec     int
	blocks []int
	align  []int
}{
	1: {10, []int{16}, nil},
	2: {16, []int{28}, []int{6, 18}},
	3: {26, []int{44}, []int{6, 22}},
	4: {18, []int{32, 32}, []int{6, 26}},
	5: {24, []int{43, 43}, []int{6, 30}},
	6: {16, []int{27, 27, 27, 27}, []int{6, 34}},
	7: {18, []int{31, 31, 31, 31}, []int{6, 22, 38}},
	8: {22, []int{38, 38, 39, 39}, []int{6, 24, 42}},
	9: {22, []int{36, 36, 36, 37, 37}, []int{6, 26, 46}},
}

// Encode makes the code of a text.
func Encode(text string) (*Code, error) {
	data := []byte(text)
	ver := 0
	for v := 1; v < len(versions); v++ {
		n := 0
		for _, b := range versions[v].blocks {
			n += b
		}
		// The mode (4 bits), the length (8 bits), the bytes.
		if len(data)*8+12 <= n*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, ErrTooLong
	}
	spec := versions[ver]
	total := 0
	for _, b := range spec.blocks {
		total += b
	}
	// The bit stream: mode, length, data, terminator, padding.
	bits := &bitBuf{}
	bits.put(0b0100, 4)
	bits.put(len(data), 8)
	for _, b := range data {
		bits.put(int(b), 8)
	}
	for i := 0; i < 4 && bits.n < total*8; i++ {
		bits.put(0, 1)
	}
	for bits.n%8 != 0 {
		bits.put(0, 1)
	}
	for pad := 0xEC; len(bits.b) < total; pad ^= 0xEC ^ 0x11 {
		bits.put(pad, 8)
	}
	// Blocks with their error correction, interleaved.
	gen := generator(spec.ec)
	var blocks, ecs [][]byte
	at := 0
	for _, n := range spec.blocks {
		d := bits.b[at : at+n]
		at += n
		blocks, ecs = append(blocks, d), append(ecs, remainder(d, gen))
	}
	var out []byte
	for i := 0; i < spec.blocks[len(spec.blocks)-1]; i++ {
		for _, b := range blocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := 0; i < spec.ec; i++ {
		for _, e := range ecs {
			out = append(out, e[i])
		}
	}

	size := 17 + 4*ver
	c := &Code{Size: size, m: grid(size)}
	fn := grid(size) // the modules that are not data
	set := func(x, y int, dark bool) {
		c.m[y][x], fn[y][x] = dark, true
	}
	// Timing patterns.
	for i := 0; i < size; i++ {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}
	// Finder patterns with their separators.
	finder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || y < 0 || x >= size || y >= size {
					continue
				}
				d := max(abs(dx), abs(dy))
				set(x, y, d != 2 && d != 4)
			}
		}
	}
	finder(3, 3)
	finder(size-4, 3)
	finder(3, size-4)
	// Alignment patterns (not over the finders).
	for i, ay := range spec.align {
		for j, ax := range spec.align {
			last := len(spec.align) - 1
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					set(ax+dx, ay+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	// The format's places are kept (written once the mask is chosen), and
	// the version's for versions 7 and up.
	format := func(mask int) {
		data := mask // level M is 00
		rem := data
		for i := 0; i < 10; i++ {
			rem = (rem << 1) ^ ((rem >> 9) * 0x537)
		}
		b := (data<<10 | rem) ^ 0x5412
		bit := func(i int) bool { return (b>>i)&1 != 0 }
		for i := 0; i <= 5; i++ {
			set(8, i, bit(i))
		}
		set(8, 7, bit(6))
		set(8, 8, bit(7))
		set(7, 8, bit(8))
		for i := 9; i < 15; i++ {
			set(14-i, 8, bit(i))
		}
		for i := 0; i < 8; i++ {
			set(size-1-i, 8, bit(i))
		}
		for i := 8; i < 15; i++ {
			set(8, size-15+i, bit(i))
		}
		set(8, size-8, true)
	}
	format(0)
	if ver >= 7 {
		rem := ver
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		b := ver<<12 | rem
		for i := 0; i < 18; i++ {
			dark := (b>>i)&1 != 0
			a, d := size-11+i%3, i/3
			set(a, d, dark)
			set(d, a, dark)
		}
	}
	// The data, in the zigzag from the bottom right.
	i := 0
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = size - 1 - vert
				}
				if !fn[y][x] && i < len(out)*8 {
					c.m[y][x] = out[i>>3]>>(7-i&7)&1 != 0
					i++
				}
			}
		}
	}
	// The mask with the least penalty.
	best, bestScore := 0, -1
	for mask := 0; mask < 8; mask++ {
		apply(c, fn, mask)
		format(mask)
		if s := penalty(c); bestScore < 0 || s < bestScore {
			best, bestScore = mask, s
		}
		apply(c, fn, mask) // the same mask again takes it off
	}
	apply(c, fn, best)
	format(best)
	return c, nil
}

func grid(n int) [][]bool {
	g := make([][]bool, n)
	for i := range g {
		g[i] = make([]bool, n)
	}
	return g
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

type bitBuf struct {
	b []byte
	n int
}

func (w *bitBuf) put(v, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>i&1 != 0 {
			w.b[len(w.b)-1] |= 0x80 >> (w.n % 8)
		}
		w.n++
	}
}

// mul multiplies in GF(2^8) modulo x^8 + x^4 + x^3 + x^2 + 1.
func mul(a, b byte) byte {
	var z int
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= int(b>>i&1) * int(a)
	}
	return byte(z)
}

// generator is the Reed–Solomon generator polynomial of a degree (its
// coefficients without the leading one, the highest power first).
func generator(degree int) []byte {
	g := make([]byte, degree)
	g[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			g[j] = mul(g[j], root)
			if j+1 < degree {
				g[j] ^= g[j+1]
			}
		}
		root = mul(root, 2)
	}
	return g
}

// remainder is the error correction of a block.
func remainder(data, gen []byte) []byte {
	r := make([]byte, len(gen))
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i := range r {
			r[i] ^= mul(gen[i], f)
		}
	}
	return r
}

func apply(c *Code, fn [][]bool, mask int) {
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if fn[y][x] {
				continue
			}
			var inv bool
			switch mask {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv {
				c.m[y][x] = !c.m[y][x]
			}
		}
	}
}

// penalty scores a masked code as the standard does (lower is better).
func penalty(c *Code) int {
	n, score := c.Size, 0
	line := func(get func(i, j int) bool) {
		for i := 0; i < n; i++ {
			run, hist := 1, 0
			for j := 0; j < n; j++ {
				if j > 0 && get(i, j) == get(i, j-1) {
					run++
					if run == 5 {
						score += 3
					} else if run > 5 {
						score++
					}
				} else {
					run = 1
				}
				// A finder-like run of 1:1:3:1:1 with light on a side.
				hist = (hist<<1 | b2i(get(i, j))) & 0x7FF
				if j >= 10 && (hist == 0b10111010000 || hist == 0b00001011101) {
					score += 40
				}
			}
		}
	}
	line(func(i, j int) bool { return c.m[i][j] })
	line(func(i, j int) bool { return c.m[j][i] })
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c.m[y][x] {
				dark++
			}
			if x+1 < n && y+1 < n && c.m[y][x] == c.m[y][x+1] && c.m[y][x] == c.m[y+1][x] && c.m[y][x] == c.m[y+1][x+1] {
				score += 3
			}
		}
	}
	score += abs(dark*20-n*n*10) / (n * n) * 10
	return score
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SVG draws the code as an SVG image: dark modules as one path, a quiet
// zone of four modules around, scale pixels a module.
func (c *Code) SVG(scale int) string {
	const quiet = 4
	side := c.Size + 2*quiet
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + strconv.Itoa(side) + ` ` + strconv.Itoa(side) + `" width="` + strconv.Itoa(side*scale) + `" height="` + strconv.Itoa(side*scale) + `" shape-rendering="crispEdges" role="img">`)
	b.WriteString(`<rect width="100%" height="100%" fill="#fff"/><path fill="#000" d="`)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if !c.m[y][x] {
				continue
			}
			run := 1
			for x+run < c.Size && c.m[y][x+run] {
				run++
			}
			b.WriteString("M" + strconv.Itoa(x+quiet) + " " + strconv.Itoa(y+quiet) + "h" + strconv.Itoa(run) + "v1h-" + strconv.Itoa(run) + "z")
			x += run - 1
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
