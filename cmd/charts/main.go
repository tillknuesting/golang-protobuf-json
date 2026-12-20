// Command charts renders SVG charts from RESULTS.md (produced by
// cmd/report) into charts/. No dependencies beyond the stdlib, so the
// charts in the README can be regenerated anywhere Go runs:
//
//	go run ./cmd/report -out RESULTS.md && go run ./cmd/charts
package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type row struct {
	codec, format              string
	wire, gz                   float64
	mNs, mMBs, mB, mAllocs     float64
	uNs, uMBs, uB, uAllocs, rt float64
}

type scenario struct {
	name, desc string
	rows       []row // sorted by round-trip (as in RESULTS.md)
	byCodec    map[string]row
}

var codecOrder = []string{"stdjson", "jsonv2", "goccy", "sonic", "segmentio", "easyjson", "protobuf", "protobuf-arena", "vtprotobuf", "protobuf-fast", "hyperpb-rw", "hyperpb-rw-arena", "protojson"}

var unmarshalOrder = []string{"stdjson", "jsonv2", "goccy", "sonic", "segmentio", "easyjson", "protobuf", "protobuf-arena", "vtprotobuf", "protobuf-fast", "hyperpb", "hyperpb-arena", "protojson"}

var colors = map[string]string{
	"stdjson": "#4e79a7", "jsonv2": "#76b7b2", "goccy": "#2f6fd0",
	"sonic": "#7b7fd4", "segmentio": "#9bb7d9", "easyjson": "#5aa9e6",
	"protobuf": "#e07b39", "vtprotobuf": "#3d9970", "protobuf-fast": "#0d9488",
	"hyperpb": "#7c3aed", "hyperpb-arena": "#a855f7",
	"hyperpb-rw": "#7c3aed", "hyperpb-rw-arena": "#c026d3",
	"protojson": "#b0a6a0", "protobuf-arena": "#b23a8f",
}

// displayName makes the experimental/fork/reference entries unmissable in every chart.
func displayName(codec string) string {
	switch codec {
	case "protobuf-arena":
		return "protobuf EXPERIMENTAL"
	case "protobuf-fast":
		return "protobuf-fast (no codegen)"
	case "hyperpb":
		return "hyperpb (read-only)"
	case "hyperpb-arena":
		return "hyperpb-arena (read-only)"
	case "hyperpb-rw":
		return "hyperpb-rw (fork, fresh)"
	case "hyperpb-rw-arena":
		return "hyperpb-rw (arena, 0 alloc)"
	}
	return codec
}

func parseResults(path string) ([]*scenario, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	machine, goLine := "", ""
	var out []*scenario
	byName := map[string]*scenario{}
	var cur *scenario
	inRef := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "- Machine: ") {
			machine = strings.TrimSpace(strings.TrimPrefix(line, "- Machine: "))
		}
		if strings.HasPrefix(line, "- Go: ") {
			goLine = strings.TrimSpace(strings.TrimPrefix(line, "- Go: "))
		}
		if strings.HasPrefix(line, "## ") {
			heading := strings.TrimPrefix(line, "## ")
			if strings.HasPrefix(heading, "Reference") {
				inRef = true
				cur = nil
				continue
			}
			inRef = false
			name, desc, _ := strings.Cut(heading, " — ")
			cur = &scenario{name: name, desc: desc, byCodec: map[string]row{}}
			out = append(out, cur)
			byName[name] = cur
			continue
		}
		if !strings.HasPrefix(line, "| ") || strings.Contains(line, "Codec") || strings.Contains(line, "---") {
			continue
		}
		f := strings.Split(strings.Trim(line, "|"), "|")
		num := func(i int) float64 {
			v, _ := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
			return v
		}
		if inRef {
			if len(f) != 8 {
				continue
			}
			scen := byName[strings.TrimSpace(f[0])]
			if scen == nil {
				continue
			}
			r := row{
				codec:   strings.TrimSpace(f[1]),
				format:  "protobuf",
				wire:    num(2),
				uNs:     num(3),
				uMBs:    num(4),
				uB:      num(5),
				uAllocs: num(6),
				mNs:     num(7), // optional fallback marshal ns (0 for n/a)
			}
			scen.byCodec[r.codec] = r
			continue
		}
		if cur == nil || len(f) != 13 {
			continue
		}
		r := row{
			codec: strings.TrimSpace(f[0]), format: strings.TrimSpace(f[1]),
			wire: num(2), gz: num(3),
			mNs: num(4), mMBs: num(5), mB: num(6), mAllocs: num(7),
			uNs: num(8), uMBs: num(9), uB: num(10), uAllocs: num(11), rt: num(12),
		}
		cur.rows = append(cur.rows, r)
		cur.byCodec[r.codec] = r
	}
	if len(out) == 0 {
		return nil, "", fmt.Errorf("no scenarios found in %s", path)
	}
	return out, machine + " · " + goLine, nil
}

// --- tiny SVG builder -------------------------------------------------

const fontFam = "DejaVu Sans, Helvetica, Arial, sans-serif"

type svg struct{ b strings.Builder }

func newSVG(w, h int, title string) *svg {
	s := &svg{}
	fmt.Fprintf(&s.b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="%s">`+"\n", w, h, w, h, fontFam)
	fmt.Fprintf(&s.b, "<title>%s</title>\n", esc(title))
	fmt.Fprintf(&s.b, `<rect x="0" y="0" width="%d" height="%d" fill="#ffffff"/>`+"\n", w, h)
	return s
}

func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func (s *svg) rect(x, y, w, h float64, fill string, rx float64) {
	fmt.Fprintf(&s.b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s" rx="%.1f"/>`+"\n", x, y, w, h, fill, rx)
}

func (s *svg) rectStroke(x, y, w, h float64, fill, stroke string, sw, rx float64) {
	fmt.Fprintf(&s.b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s" stroke="%s" stroke-width="%.1f" rx="%.1f"/>`+"\n", x, y, w, h, fill, stroke, sw, rx)
}

func (s *svg) line(x1, y1, x2, y2 float64, stroke string, width float64, dash bool) {
	d := ""
	if dash {
		d = ` stroke-dasharray="3 4"`
	}
	fmt.Fprintf(&s.b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="%.1f"%s/>`+"\n", x1, y1, x2, y2, stroke, width, d)
}

func (s *svg) polyline(pts [][2]float64, stroke string, width float64, dash string) {
	var b strings.Builder
	for i, p := range pts {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%.1f,%.1f", p[0], p[1])
	}
	d := ""
	if dash != "" {
		d = fmt.Sprintf(` stroke-dasharray="%s"`, dash)
	}
	fmt.Fprintf(&s.b, `<polyline fill="none" stroke="%s" stroke-width="%.1f" stroke-linejoin="round" stroke-linecap="round"%s points="%s"/>`+"\n", stroke, width, d, b.String())
}

func (s *svg) circle(cx, cy, r float64, fill string) {
	fmt.Fprintf(&s.b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`+"\n", cx, cy, r, fill)
}

func (s *svg) rectAlpha(x, y, w, h float64, fill string, opacity float64) {
	fmt.Fprintf(&s.b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s" fill-opacity="%.2f"/>`+"\n", x, y, w, h, fill, opacity)
}

// anchor: start|middle|end
func (s *svg) text(x, y float64, str, anchor string, size float64, fill string, bold bool) {
	w := "normal"
	if bold {
		w = "bold"
	}
	fmt.Fprintf(&s.b, `<text x="%.1f" y="%.1f" text-anchor="%s" font-size="%.0f" fill="%s" font-weight="%s">%s</text>`+"\n", x, y, anchor, size, fill, w, esc(str))
}

func (s *svg) done(path string) error {
	s.b.WriteString("</svg>\n")
	return os.WriteFile(path, []byte(s.b.String()), 0o644)
}

func humanNs(ns float64) string {
	switch {
	case ns >= 1e6:
		return trimFloat(ns/1e6) + " ms"
	case ns >= 1e3:
		return trimFloat(ns/1e3) + " µs"
	default:
		return trimFloat(ns) + " ns"
	}
}

func humanBytes(b float64) string {
	if b >= 1e6 {
		return trimFloat(b/1e6) + " MB"
	}
	if b >= 1000 {
		return trimFloat(b/1000) + " KB"
	}
	return fmt.Sprintf("%.0f B", b)
}

func trimFloat(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("%.0f", v)
	}
	if v >= 10 {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

// --- helpers for log scales ------------------------------------------

func logRange(vals []float64) (lo, hi float64) {
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, v := range vals {
		if v > 0 && v < mn {
			mn = v
		}
		if v > mx {
			mx = v
		}
	}
	lo = math.Floor(math.Log10(mn))
	hi = math.Ceil(math.Log10(mx))
	if hi-lo < 1 {
		hi = lo + 1
	}
	return lo, hi
}

// logX maps v into [x0, x1] logarithmically given decade range lo..hi.
func logX(v, lo, hi, x0, x1 float64) float64 {
	if v <= 0 {
		v = math.Pow(10, lo)
	}
	return x0 + (math.Log10(v)-lo)/(hi-lo)*(x1-x0)
}

func header(s *svg, w float64, title, subtitle string) {
	s.text(28, 34, title, "start", 21, "#111827", true)
	s.text(28, 56, subtitle, "start", 12.5, "#6b7280", false)
}

func footer(s *svg, w, h float64, note, machine string) {
	s.text(28, h-12, note, "start", 10.5, "#9ca3af", false)
	s.text(w-28, h-12, machine, "end", 10.5, "#9ca3af", false)
}

// chartRoundTrip: one panel per scenario, horizontal bars sorted fastest
// first, independent log scales with labelled decade gridlines.
func chartRoundTrip(sc []*scenario, machine, path string) error {
	const W = 1100
	const left, right = 252.0, 990.0
	barH, gap := 17.0, 5.0
	panelH := 34.0 + float64(len(codecOrder))*(barH+gap) + 26.0
	H := int(84 + float64(len(sc))*panelH + 34)
	s := newSVG(W, H, "Round-trip time by scenario and codec")
	header(s, W, "Round-trip time — marshal + unmarshal (log scale, lower is better)",
		"Same logical payload in every codec · min of 3 calibrated runs from RESULTS.md · see README for methodology")
	y := 74.0
	for _, scen := range sc {
		rows := append([]row(nil), scen.rows...)
		sort.Slice(rows, func(i, j int) bool { return rows[i].rt < rows[j].rt })
		vals := make([]float64, len(rows))
		for i, r := range rows {
			vals[i] = r.rt
		}
		lo, hi := logRange(vals)
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		s.text(left+150, y+16, "— "+scen.desc+" · JSON "+humanBytes(scen.byCodec["stdjson"].wire)+" / Protobuf "+humanBytes(scen.byCodec["protobuf"].wire), "start", 11, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(rows))*(barH+gap) - gap
		for d := lo; d <= hi; d++ {
			gx := logX(math.Pow(10, d), lo, hi, left, right)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, false)
			s.text(gx, bottom+16, humanNs(math.Pow(10, d)), "middle", 10, "#9ca3af", false)
		}
		for i, r := range rows {
			by := top + float64(i)*(barH+gap)
			// left label runs off the panel edge into the margin
			fill := "#374151"
			if strings.Contains(r.codec, "arena") || r.codec == "protobuf-fast" || strings.HasPrefix(r.codec, "hyperpb") {
				fill = colors[r.codec]
			}
			s.text(left-10, by+barH/2+4, displayName(r.codec), "end", 11.5, fill, i == 0 || strings.Contains(r.codec, "arena") || r.codec == "protobuf-fast" || strings.HasPrefix(r.codec, "hyperpb"))
			bw := math.Max(logX(r.rt, lo, hi, left, right)-left, 3)
			s.rect(left, by, bw, barH, colors[r.codec], 3)
			s.text(left+bw+7, by+barH/2+4, humanNs(r.rt), "start", 11, "#374151", i == 0)
		}
		y += panelH
	}
	footer(s, W, float64(H), "Blue = JSON · orange = protobuf · green = vtprotobuf · teal = protobuf-fast · purple/magenta = hyperpb-rw · grey = protojson.", machine)
	return s.done(path)
}

// chartWireSize: grouped vertical bars, log scale.
func chartWireSize(sc []*scenario, machine, path string) error {
	const W, H = 1100, 560
	series := []struct {
		name, codec, color string
		gz                 bool
	}{
		{"JSON", "stdjson", "#2f6fd0", false},
		{"Protobuf", "protobuf", "#3d9970", false},
		{"JSON + gzip", "stdjson", "#9bb7d9", true},
		{"Protobuf + gzip", "protobuf", "#a7d7c5", true},
	}
	s := newSVG(W, H, "Wire size by scenario")
	header(s, W, "Wire size — raw and gzipped (log scale, lower is better)",
		"Protobuf is 50–93% of JSON raw; gzip closes the gap and can reverse it on repetitive payloads")
	// legend
	lx := 28.0
	for _, sr := range series {
		s.rect(lx, 70, 12, 12, sr.color, 2)
		s.text(lx+17, 81, sr.name, "start", 11.5, "#374151", false)
		lx += 17 + float64(len(sr.name))*6.8 + 26
	}
	var vals []float64
	for _, scen := range sc {
		for _, sr := range series {
			r := scen.byCodec[sr.codec]
			if sr.gz {
				vals = append(vals, r.gz)
			} else {
				vals = append(vals, r.wire)
			}
		}
	}
	lo, hi := logRange(vals)
	base, top := 470.0, 110.0
	yOf := func(v float64) float64 { return base - (math.Log10(v)-lo)/(hi-lo)*(base-top) }
	for d := lo; d <= hi; d++ {
		gy := yOf(math.Pow(10, d))
		s.line(95, gy, 1065, gy, "#e5e7eb", 1, false)
		s.text(88, gy+4, humanBytes(math.Pow(10, d)), "end", 10.5, "#9ca3af", false)
	}
	s.line(95, base, 1065, base, "#d1d5db", 1.2, false)
	groupW := (1065 - 95) / float64(len(sc))
	barW := 33.0
	for gi, scen := range sc {
		gx := 95 + float64(gi)*groupW
		cx := gx + (groupW-barW*float64(len(series))-6*3)/2
		for si, sr := range series {
			r := scen.byCodec[sr.codec]
			v := r.wire
			if sr.gz {
				v = r.gz
			}
			x := cx + float64(si)*(barW+6)
			y := yOf(v)
			s.rect(x, y, barW, base-y, sr.color, 3)
			s.text(x+barW/2, y-5, humanBytes(v), "middle", 9.5, "#374151", false)
		}
		ratio := 100 * scen.byCodec["protobuf"].wire / scen.byCodec["stdjson"].wire
		s.text(gx+groupW/2, base+20, scen.name, "middle", 12.5, "#111827", true)
		s.text(gx+groupW/2, base+37, fmt.Sprintf("Protobuf = %.0f%% of JSON", ratio), "middle", 10.5, "#6b7280", false)
	}
	footer(s, W, H, "gzip at default compression. Note LargeBatch: gzipped JSON is smaller than gzipped Protobuf.", machine)
	return s.done(path)
}

// heatColor maps a speedup (vs stdjson) to a red→pale→green fill, log-scaled.
func heatColor(x float64) string {
	t := math.Log2(math.Max(x, 0.05)) // 0.3→-1.7, 1→0, 32→5
	if t >= 0 {
		k := math.Min(t/5, 1)
		return mix("#f4f7f2", "#167942", k)
	}
	k := math.Min(-t/1.8, 1)
	return mix("#f7f4f2", "#c2410c", k)
}

func mix(a, b string, k float64) string {
	pa, pb := parseHex(a), parseHex(b)
	var out [3]int
	for i := 0; i < 3; i++ {
		out[i] = int(float64(pa[i]) + (float64(pb[i])-float64(pa[i]))*k)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func parseHex(h string) [3]int {
	v, _ := strconv.ParseInt(strings.TrimPrefix(h, "#"), 16, 32)
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

// chartSpeedup: heatmap of round-trip speedup vs stdlib JSON.
func chartSpeedup(sc []*scenario, machine, path string) error {
	const W = 1100
	left, top := 290.0, 118.0
	cellW := (1065 - left) / float64(len(sc))
	cellH := 33.0
	var order []string
	for _, c := range codecOrder {
		if c == "protobuf-arena" {
			continue // shown in dedicated charts/arena.svg counterfactual
		}
		if sc[0].byCodec[c].rt > 0 {
			order = append(order, c)
		}
	}
	H := int(top + cellH*float64(len(order)) + 78)
	s := newSVG(W, H, "Round-trip speedup vs stdlib JSON")
	header(s, W, "Round-trip speedup vs stdlib JSON (higher is better)",
		"1.0× = encoding/json · green = faster · orange = slower · log-scaled · includes tillknuesting/protobuf-go & tillknuesting/hyperpb-go")
	for j, scen := range sc {
		s.text(left+float64(j)*cellW+cellW/2, top-10, scen.name, "middle", 12.5, "#111827", true)
	}
	stdjsonRT := map[string]float64{}
	for _, scen := range sc {
		stdjsonRT[scen.name] = scen.byCodec["stdjson"].rt
	}
	for i, c := range order {
		y := top + float64(i)*cellH
		s.rect(left-262, y+cellH/2-6, 12, 12, colors[c], 2)
		label := map[string]string{
			"protobuf-fast":    "tillknuesting/protobuf-go",
			"hyperpb-rw":       "tillknuesting/hyperpb-go (fresh)",
			"hyperpb-rw-arena": "tillknuesting/hyperpb-go (0 alloc)",
		}[c]
		if label == "" {
			label = c
		}
		isHi := c == "protobuf-fast" || strings.HasPrefix(c, "hyperpb")
		labFill := "#111827"
		if isHi {
			labFill = colors[c]
		}
		s.text(left-244, y+cellH/2+4, label, "start", 11.2, labFill, c == "vtprotobuf" || isHi)
		for j, scen := range sc {
			x := stdjsonRT[scen.name] / scen.byCodec[c].rt
			cx := left + float64(j)*cellW
			s.rect(cx+2, y+2, cellW-4, cellH-4, heatColor(x), 5)
			fg := "#374151"
			if x >= 6 || x <= 0.4 {
				fg = "#ffffff"
			}
			valLbl := fmt.Sprintf("%.1f×", x)
			if x >= 10 {
				valLbl = fmt.Sprintf("%.0f×", x)
			}
			s.text(cx+cellW/2, y+cellH/2+5, valLbl, "middle", 14, fg, x >= 3)
		}
	}
	// scale strip
	sy := top + cellH*float64(len(order)) + 22
	for i, x := range []float64{0.3, 0.5, 1, 2, 4, 8, 16, 32} {
		x0 := left + float64(i)*56
		s.rect(x0, sy, 50, 12, heatColor(x), 3)
		l := fmt.Sprintf("%g×", x)
		s.text(x0+25, sy+26, l, "middle", 9.5, "#6b7280", false)
	}
	footer(s, W, float64(H), "tillknuesting/protobuf-go (drop-in VM): 4.3×–19.2× · tillknuesting/hyperpb-go (reused Shared, 0 allocs): 8.4×–33×.", machine)
	return s.done(path)
}

// chartMemory: marshal allocs/op (log) as grouped horizontal bars per
// scenario, codecs in fixed order so the "2 allocs" flat lines stand out.
func chartMemory(sc []*scenario, machine, path string) error {
	const W = 1100
	const left, right = 252.0, 970.0
	barH, gap := 15.0, 4.0
	panelH := 34.0 + float64(len(codecOrder))*(barH+gap) + 24.0
	H := int(84 + float64(len(sc))*panelH + 34)
	s := newSVG(W, H, "Marshal allocations per call")
	header(s, W, "Memory — heap allocations per marshal call (log scale, lower is better)",
		"goccy, vtprotobuf, and protobuf-fast hold 1–2 allocs/op at every size; stock reflection protobuf allocates per nested message/map")
	y := 74.0
	for _, scen := range sc {
		var vals []float64
		for _, c := range codecOrder {
			vals = append(vals, math.Max(scen.byCodec[c].mAllocs, 1))
		}
		lo, hi := 0.0, math.Ceil(math.Log10(maxFloat(vals)))
		if hi < 1 {
			hi = 1
		}
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		s.text(left+150, y+16, "garbage/round-trip: stdjson "+humanBytes(scen.byCodec["stdjson"].mB+scen.byCodec["stdjson"].uB)+
			" · protobuf "+humanBytes(scen.byCodec["protobuf"].mB+scen.byCodec["protobuf"].uB)+
			" · vtprotobuf "+humanBytes(scen.byCodec["vtprotobuf"].mB+scen.byCodec["vtprotobuf"].uB), "start", 11, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(codecOrder))*(barH+gap) - gap
		for d := lo; d <= hi; d++ {
			gx := logX(math.Pow(10, d), lo, hi, left, right)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, false)
			s.text(gx, bottom+16, fmt.Sprintf("%.0f", math.Pow(10, d)), "middle", 10, "#9ca3af", false)
		}
		for i, c := range codecOrder {
			r := scen.byCodec[c]
			by := top + float64(i)*(barH+gap)
			isHi := strings.Contains(c, "arena") || c == "protobuf-fast" || strings.HasPrefix(c, "hyperpb")
			fill := "#374151"
			if isHi {
				fill = colors[c]
			}
			s.text(left-10, by+barH/2+4, displayName(c), "end", 11.5, fill, isHi)
			if r.mAllocs == 0 {
				s.rect(left, by, 4, barH, colors[c], 2)
				s.text(left+11, by+barH/2+4, "0 allocs · MarshalAppend (reused buf)", "start", 10.5, colors[c], true)
			} else {
				bw := math.Max(logX(math.Max(r.mAllocs, 1), lo, hi, left, right)-left, 3)
				s.rect(left, by, bw, barH, colors[c], 3)
				s.text(left+bw+7, by+barH/2+4, fmt.Sprintf("%.0f allocs · %s", r.mAllocs, humanBytes(r.mB)), "start", 10.5, "#374151", strings.HasPrefix(c, "hyperpb"))
			}
		}
		y += panelH
	}
	footer(s, W, float64(H), "Marshal only. goccy, vtprotobuf, and protobuf-fast hold 1–2 allocs/op everywhere; vtprotobuf reusebuf = 0 allocs.", machine)
	return s.done(path)
}

// --- arena experiment results (results/arena.txt) ----------------------
// Parsed bench lines: name -> min across -count runs of (ns, B, allocs).

type benchVal struct{ ns, B, allocs float64 }

func parseArena(path string) map[string]benchVal {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`^Benchmark(\S+?)(?:-\d+)?\s+\d+\s+([\d.]+) ns/op.*?([\d.]+) B/op\s+([\d.]+) allocs/op`)
	out := map[string]benchVal{}
	for _, line := range strings.Split(string(raw), "\n") {
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ns, _ := strconv.ParseFloat(m[2], 64)
		byt, _ := strconv.ParseFloat(m[3], 64)
		al, _ := strconv.ParseFloat(m[4], 64)
		if old, ok := out[m[1]]; !ok || ns < old.ns {
			out[m[1]] = benchVal{ns, byt, al}
		}
	}
	return out
}

// mergeArena appends a protobuf-arena row to every
// scenario from the arena module's benchmarks (wire size is protobuf's:
// the bytes are identical). No-op when results/arena.txt is absent.
func mergeArena(sc []*scenario, arena map[string]benchVal) {
	if arena == nil {
		return
	}
	for _, scen := range sc {
		pb := scen.byCodec["protobuf"]
		// Timed arena values are scaled by their in-harness heap round-trip
		// control onto this run's protobuf baseline, so only the measured
		// heap->arena delta crosses harnesses (absolute times differ: the
		// arena harness also walks each decoded message once).
		scale := 1.0
		if h := arena["RoundTripArena/"+scen.name+"/Heap"]; h.ns > 0 {
			scale = pb.rt / h.ns
		}
		get := func(name string, div float64) benchVal {
			v := arena[name]
			return benchVal{v.ns / div, v.B / div, v.allocs / div}
		}
		for _, e := range []struct {
			codec, suffix string
			div           float64
		}{{"protobuf-arena", "ArenaPerMessage", 1}} {
			rt := get("RoundTripArena/"+scen.name+"/"+e.suffix, e.div)
			ma := get("MarshalArena/"+scen.name+"/"+e.suffix, e.div)
			un := get("UnmarshalArena/"+scen.name+"/"+e.suffix, e.div)
			if rt.ns == 0 {
				continue
			}
			r := row{codec: e.codec, format: "protobuf", wire: pb.wire, gz: pb.gz,
				mNs: ma.ns * scale, mB: ma.B, mAllocs: ma.allocs,
				uNs: un.ns * scale, uB: un.B, uAllocs: un.allocs, rt: rt.ns * scale}
			scen.rows = append(scen.rows, r)
			scen.byCodec[e.codec] = r
		}
	}
}

// chartArena: unmarshal heap vs arena, one panel per scenario.
func chartArena(sc []*scenario, machine, path string, arena map[string]benchVal) error {
	if arena == nil {
		return nil
	}
	const W = 1100
	const left, right = 215.0, 950.0
	barH, gap := 17.0, 5.0
	panelH := 34.0 + 2*(barH+gap) + 26.0
	H := int(84 + float64(len(sc))*panelH + 34)
	s := newSVG(W, H, "Protobuf unmarshal: heap vs arena experiment")
	header(s, W, "Protobuf unmarshal — heap vs arena experiment (log scale)",
		"GOEXPERIMENT=arenas patched runtime · fewer GC-visible objects, equal-or-slower time · see README arena section")
	variants := []struct{ name, color string }{
		{"Heap", "#e07b39"}, {"ArenaPerMessage", "#b23a8f"},
	}
	y := 74.0
	for _, scen := range sc {
		var vals []benchVal
		var flat []float64
		for _, v := range variants {
			bv := arena["UnmarshalArena/"+scen.name+"/"+v.name]
			vals = append(vals, bv)
			flat = append(flat, bv.ns)
		}
		lo, hi := logRange(flat)
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		s.text(left+150, y+16, "— "+scen.desc, "start", 11, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(variants))*(barH+gap) - gap
		for d := lo; d <= hi; d++ {
			gx := logX(math.Pow(10, d), lo, hi, left, right)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, false)
			s.text(gx, bottom+16, humanNs(math.Pow(10, d)), "middle", 10, "#9ca3af", false)
		}
		for i, v := range variants {
			by := top + float64(i)*(barH+gap)
			label := map[string]string{"Heap": "heap", "ArenaPerMessage": "arena EXPERIMENTAL"}[v.name]
			s.text(left-10, by+barH/2+4, label, "end", 11.5, "#374151", false)
			bw := math.Max(logX(vals[i].ns, lo, hi, left, right)-left, 3)
			s.rect(left, by, bw, barH, v.color, 3)
			s.text(left+bw+7, by+barH/2+4, fmt.Sprintf("%s · %.0f allocs", humanNs(vals[i].ns), vals[i].allocs), "start", 11, "#374151", false)
		}
		y += panelH
	}
	footer(s, W, float64(H), "Allocs = GC-visible objects per decode (maps and slice backings stay on the heap). Raw data: results/arena.txt.", machine)
	return s.done(path)
}

// mergeFast appends a protobuf-fast row to every scenario from results/protobuf-fast.txt
// (benchmarked on the same machine & Go version with tillknuesting/protobuf-go).
func mergeFast(sc []*scenario, fast map[string]benchVal) {
	if fast == nil {
		return
	}
	for _, scen := range sc {
		pb := scen.byCodec["protobuf"]
		ma := fast["Marshal/"+scen.name+"/protobuf"]
		un := fast["Unmarshal/"+scen.name+"/protobuf"]
		rt := fast["RoundTrip/"+scen.name+"/protobuf"]
		if rt.ns == 0 {
			continue
		}
		r := row{
			codec: "protobuf-fast", format: "protobuf", wire: pb.wire, gz: pb.gz,
			mNs: ma.ns, mB: ma.B, mAllocs: ma.allocs,
			uNs: un.ns, uB: un.B, uAllocs: un.allocs, rt: rt.ns,
		}
		scen.rows = append(scen.rows, r)
		scen.byCodec["protobuf-fast"] = r
	}
}

func mergeHyperRW(sc []*scenario, rw map[string]benchVal) {
	if len(rw) == 0 {
		return
	}
	for _, scen := range sc {
		pb := scen.byCodec["protobuf"]
		ma := rw["HyperPBRW/Marshal/"+scen.name+"/hyperpb-rw"]
		un := rw["HyperPBRW/Unmarshal/"+scen.name+"/hyperpb-rw"]
		rt := rw["HyperPBRW/RoundTrip/"+scen.name+"/hyperpb-rw"]
		if rt.ns > 0 {
			r := row{
				codec: "hyperpb-rw", format: "protobuf", wire: pb.wire, gz: pb.gz,
				mNs: ma.ns, mB: ma.B, mAllocs: ma.allocs,
				uNs: un.ns, uB: un.B, uAllocs: un.allocs, rt: rt.ns,
			}
			scen.rows = append(scen.rows, r)
			scen.byCodec["hyperpb-rw"] = r
		}
		maA := rw["HyperPBRW/Marshal/"+scen.name+"/hyperpb-rw-append"]
		unA := rw["HyperPBRW/Unmarshal/"+scen.name+"/hyperpb-rw-arena"]
		rtA := rw["HyperPBRW/RoundTrip/"+scen.name+"/hyperpb-rw-arena"]
		if rtA.ns > 0 {
			r := row{
				codec: "hyperpb-rw-arena", format: "protobuf", wire: pb.wire, gz: pb.gz,
				mNs: maA.ns, mB: maA.B, mAllocs: maA.allocs,
				uNs: unA.ns, uB: unA.B, uAllocs: unA.allocs, rt: rtA.ns,
			}
			scen.rows = append(scen.rows, r)
			scen.byCodec["hyperpb-rw-arena"] = r
		}
	}
}

// chartUnmarshalAllocs: horizontal bars of unmarshal allocs/op (log scale) showing
// how protobuf-fast and hyperpb break the ~5,870 alloc floor.
func chartUnmarshalAllocs(sc []*scenario, machine, path string) error {
	const W = 1100
	const left, right = 252.0, 920.0
	barH, gap := 15.0, 4.0
	var order []string
	for _, c := range unmarshalOrder {
		if _, ok := sc[0].byCodec[c]; ok {
			order = append(order, c)
		}
	}
	panelH := 34.0 + float64(len(order))*(barH+gap) + 24.0
	H := int(84 + float64(len(sc))*panelH + 34)
	s := newSVG(W, H, "Unmarshal heap allocations per call")
	header(s, W, "Memory — heap allocations per unmarshal call (log scale, lower is better)",
		"protobuf-fast SwissTable + stack slabs (2–89 allocs on standard structs); hyperpb custom arenas (5–16, or 0 reused)")
	y := 74.0
	for _, scen := range sc {
		var vals []float64
		for _, c := range order {
			if r, ok := scen.byCodec[c]; ok {
				vals = append(vals, math.Max(r.uAllocs, 1))
			}
		}
		lo, hi := 0.0, math.Ceil(math.Log10(maxFloat(vals)))
		if hi < 1 {
			hi = 1
		}
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		s.text(left+150, y+16, "— "+scen.desc, "start", 11, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(order))*(barH+gap) - gap
		for d := lo; d <= hi; d++ {
			gx := logX(math.Pow(10, d), lo, hi, left, right)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, false)
			s.text(gx, bottom+16, fmt.Sprintf("%.0f", math.Pow(10, d)), "middle", 10, "#9ca3af", false)
		}
		for i, c := range order {
			r := scen.byCodec[c]
			by := top + float64(i)*(barH+gap)
			isHighlight := strings.Contains(c, "arena") || c == "protobuf-fast" || strings.HasPrefix(c, "hyperpb")
			fill := "#374151"
			if isHighlight {
				fill = colors[c]
			}
			s.text(left-10, by+barH/2+4, displayName(c), "end", 11.5, fill, isHighlight)
			if r.uAllocs == 0 {
				s.rect(left, by, 4, barH, colors[c], 2)
				s.text(left+11, by+barH/2+4, "0 allocs · reused arena + zero-copy", "start", 10.5, colors[c], true)
			} else {
				bw := math.Max(logX(math.Max(r.uAllocs, 1), lo, hi, left, right)-left, 3)
				s.rect(left, by, bw, barH, colors[c], 3)
				s.text(left+bw+7, by+barH/2+4, fmt.Sprintf("%.0f allocs · %s", r.uAllocs, humanBytes(r.uB)), "start", 10.5, "#374151", c == "protobuf-fast" || strings.HasPrefix(c, "hyperpb"))
			}
		}
		y += panelH
	}
	footer(s, W, float64(H), "LargeBatch Unmarshal allocs: protobuf 11,873 -> vtproto 5,873 -> protobuf-fast 89 -> hyperpb 16 / arena 0.", machine)
	return s.done(path)
}

// chartUnmarshalHyperPB: head-to-head Protobuf Unmarshal comparison including
// buf.build/go/hyperpb (default and reused-arena+zero-copy) alongside
// official v1.36.12, vtprotobuf codegen, and protobuf-fast zero-codegen fork.
func chartUnmarshalHyperPB(sc []*scenario, machine, path string) error {
	if _, ok := sc[0].byCodec["hyperpb"]; !ok {
		return nil
	}
	const W = 1100
	const left, right = 258.0, 860.0
	barH, gap := 17.0, 4.0
	variants := []struct {
		codec, label, color string
	}{
		{"protobuf", "official v1.36.12 (Go structs)", "#e07b39"},
		{"vtprotobuf", "vtprotobuf (codegen, no UTF-8)", "#3d9970"},
		{"protobuf-fast", "protobuf-fast (drop-in VM)", "#0d9488"},
		{"hyperpb", "hyperpb (read-only, default)", "#7c3aed"},
		{"hyperpb-arena", "hyperpb-arena (reused+alias)", "#a855f7"},
	}
	panelH := 34.0 + float64(len(variants))*(barH+gap) + 26.0
	H := int(106 + float64(len(sc))*panelH + 38)
	s := newSVG(W, H, "Protobuf Unmarshal comparison: official vs vtprotobuf vs protobuf-fast vs hyperpb-go")
	header(s, W, "Protobuf Unmarshal — drop-in structs vs hyperpb-go dynamic VM (lower is better)",
		"Identical wire bytes · hyperpb is read-only protoreflect (no typed structs, no mutation, no fast Marshal); hyperpb-arena reuses Shared + zero-copy")
	lx := 28.0
	for _, v := range variants {
		s.rect(lx, 70, 11, 11, v.color, 2)
		s.text(lx+15, 80, v.label, "start", 10.5, "#374151", v.codec == "protobuf-fast" || v.codec == "hyperpb-arena")
		lx += 15 + float64(len(v.label))*5.8 + 14
	}
	y := 100.0
	for _, scen := range sc {
		maxU := 0.0
		for _, v := range variants {
			if r := scen.byCodec[v.codec]; r.uNs > maxU {
				maxU = r.uNs
			}
		}
		pb := scen.byCodec["protobuf"]
		pf := scen.byCodec["protobuf-fast"]
		hp := scen.byCodec["hyperpb"]
		ha := scen.byCodec["hyperpb-arena"]
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		sub := fmt.Sprintf("— safe fresh-alloc: protobuf-fast %.2f× vs hyperpb · arena ceiling: %.1f× vs official",
			hp.uNs/pf.uNs, pb.uNs/ha.uNs)
		if hp.uNs < pf.uNs {
			sub = fmt.Sprintf("— safe fresh-alloc: hyperpb %.2f× vs protobuf-fast (arena maps) · arena ceiling: %.1f× vs official",
				pf.uNs/hp.uNs, pb.uNs/ha.uNs)
		}
		s.text(left+130, y+16, sub, "start", 10.5, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(variants))*(barH+gap) - gap
		for _, frac := range []float64{0, 0.25, 0.5, 0.75, 1.0} {
			gx := left + frac*(right-left)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, frac > 0)
			if frac > 0 {
				s.text(gx, bottom+15, humanNs(maxU*frac), "middle", 9.5, "#9ca3af", false)
			}
		}
		for i, v := range variants {
			r := scen.byCodec[v.codec]
			by := top + float64(i)*(barH+gap)
			isBold := v.codec == "protobuf-fast" || v.codec == "hyperpb-arena"
			s.text(left-10, by+barH/2+4, v.label, "end", 11, v.color, isBold)
			bw := math.Max((r.uNs/maxU)*(right-left), 4)
			s.rect(left, by, bw, barH, v.color, 3)
			note := fmt.Sprintf("%s  (%.0f allocs · %s)", humanNs(r.uNs), r.uAllocs, humanBytes(r.uB))
			if v.codec == "hyperpb-arena" {
				note = fmt.Sprintf("%s  (0 allocs · reused Shared + alias)", humanNs(r.uNs))
			}
			s.text(left+bw+8, by+barH/2+4, note, "start", 10.5, "#111827", isBold)
		}
		y += panelH
	}
	footer(s, W, float64(H), "All except vtprotobuf validate UTF-8; hyperpb v0.1.3 PGO excluded (failed proto.Equal on repeated string).", machine)
	return s.done(path)
}

// chartProtobufFast: head-to-head comparison of official protobuf v1.36.12 vs
// vtprotobuf (codegen) vs protobuf-fast (zero-codegen table-driven VM).
func chartProtobufFast(sc []*scenario, machine, path string) error {
	if _, ok := sc[0].byCodec["protobuf-fast"]; !ok {
		return nil
	}
	const W = 1100
	const left, right = 235.0, 910.0
	barH, gap := 19.0, 5.0
	variants := []struct {
		codec, label, color string
	}{
		{"protobuf", "official v1.36.12", "#e07b39"},
		{"vtprotobuf", "vtprotobuf (codegen)", "#3d9970"},
		{"protobuf-fast", "protobuf-fast (no codegen)", "#0d9488"},
	}
	panelH := 34.0 + float64(len(variants))*(barH+gap) + 28.0
	H := int(94 + float64(len(sc))*panelH + 36)
	s := newSVG(W, H, "Official protobuf vs vtprotobuf codegen vs protobuf-fast zero-codegen fork")
	header(s, W, "Can a zero-codegen table-driven runtime beat codegen? (Round-trip, lower is better)",
		"tillknuesting/protobuf-go (8B noscan opcode VM + SwissTable slabs + backward marshal) vs official v1.36.12 and vtprotobuf")
	lx := 28.0
	for _, v := range variants {
		s.rect(lx, 68, 12, 12, v.color, 2)
		s.text(lx+17, 79, v.label, "start", 11.5, "#374151", v.codec == "protobuf-fast")
		lx += 17 + float64(len(v.label))*6.8 + 26
	}
	y := 96.0
	for _, scen := range sc {
		maxRT := 0.0
		for _, v := range variants {
			if r := scen.byCodec[v.codec]; r.rt > maxRT {
				maxRT = r.rt
			}
		}
		pb := scen.byCodec["protobuf"]
		vt := scen.byCodec["vtprotobuf"]
		pf := scen.byCodec["protobuf-fast"]
		s.text(left, y+16, scen.name, "start", 14, "#111827", true)
		s.text(left+150, y+16, fmt.Sprintf("— %.1f× faster than official · unmarshal allocs: %.0f → %.0f → %.0f",
			pb.rt/pf.rt, pb.uAllocs, vt.uAllocs, pf.uAllocs), "start", 11, "#6b7280", false)
		top := y + 26
		bottom := top + float64(len(variants))*(barH+gap) - gap
		for _, frac := range []float64{0, 0.25, 0.5, 0.75, 1.0} {
			gx := left + frac*(right-left)
			s.line(gx, top, gx, bottom, "#e5e7eb", 1, frac > 0)
			if frac > 0 {
				s.text(gx, bottom+15, humanNs(maxRT*frac), "middle", 9.5, "#9ca3af", false)
			}
		}
		for i, v := range variants {
			r := scen.byCodec[v.codec]
			by := top + float64(i)*(barH+gap)
			s.text(left-10, by+barH/2+4, v.label, "end", 11.5, v.color, v.codec == "protobuf-fast")
			bw := math.Max((r.rt/maxRT)*(right-left), 4)
			s.rect(left, by, bw, barH, v.color, 3)
			note := fmt.Sprintf("%s  (%.0f decode allocs)", humanNs(r.rt), r.uAllocs)
			if v.codec == "protobuf-fast" {
				if pf.rt < vt.rt {
					note = fmt.Sprintf("%s · %.0f%% faster than vtprotobuf (%.0f allocs)", humanNs(r.rt), (vt.rt-pf.rt)/pf.rt*100, r.uAllocs)
				} else {
					note = fmt.Sprintf("%s · ~tied w/ vtprotobuf, %.0f× fewer allocs", humanNs(r.rt), vt.uAllocs/pf.uAllocs)
				}
			}
			s.text(left+bw+8, by+barH/2+4, note, "start", 10.5, "#111827", v.codec == "protobuf-fast")
		}
		y += panelH
	}
	footer(s, W, float64(H), "protobuf-fast preserves 100% Proto3 UTF-8 & Reset() with zero per-message codegen. Raw: results/protobuf-fast.txt.", machine)
	return s.done(path)
}

// chartHyperPBRW compares tillknuesting/hyperpb-go (Tier 1 single-pass backward
// Marshal + Tier 2 GC-safe protoreflect mutation + Tier 3 zero-reflection typed
// field handles) against upstream hyperpb v0.1.3, vtprotobuf codegen,
// protobuf-fast, and official v1.36.12.
func chartHyperPBRW(sc []*scenario, machine, path string, rw map[string]benchVal) error {
	if rw == nil {
		return nil
	}
	if _, ok := sc[0].byCodec["hyperpb"]; !ok {
		return nil
	}
	const W, H = 1140, 860
	s := newSVG(W, H, "hyperpb-rw Fork: Fast Backward Marshal, 0-Alloc RoundTrip, Tier 2 Mutation, and Tier 3 Typed Accessors")
	header(s, W, "Forking hyperpb-go: Read/Write, Fast Marshal & Tier 3 Typed Handles (Lower Is Better)",
		"tillknuesting/hyperpb-go: single-pass backward Marshal + bit-63 arena mutation + zero-reflection MustBind[S] · 100% prototest & UTF-8")

	const (
		colOff    = "#e07b39"
		colVT     = "#3d9970"
		colPF     = "#0d9488"
		colHPFall = "#94a3b8"
		colHPRW   = "#7c3aed"
		colHPApp  = "#c026d3"
		colTier3  = "#2563eb"
		colStruct = "#0f172a"
	)

	legend := []struct {
		lbl, col string
		bold     bool
	}{
		{"v0.1.3 fallback", colHPFall, false},
		{"official v1.36.12", colOff, false},
		{"vtprotobuf", colVT, false},
		{"protobuf-fast", colPF, false},
		{"rw Marshal", colHPRW, true},
		{"rw Arena / Tier 2", colHPApp, true},
		{"Tier 3 Typed (0 alloc)", colTier3, true},
	}
	lx := 28.0
	for _, it := range legend {
		s.rect(lx, 68, 11, 11, it.col, 2.5)
		s.text(lx+15, 78, it.lbl, "start", 10, "#334155", it.bold)
		lx += 15 + float64(len(it.lbl))*5.8 + 16
	}

	// LEFT TOP PANEL: Marshal across all 5 scenarios (y = 94..626)
	const lX, pY, lW, lTopH = 28.0, 94.0, 548.0, 532.0
	const pBottom = 816.0
	s.rectStroke(lX, pY, lW, lTopH, "#f8fafc", "#e2e8f0", 1, 8)
	s.text(lX+16, pY+23, "1. Tier 1 Marshal (5 Payloads)", "start", 13, "#111827", true)
	s.text(lX+lW-16, pY+23, "Zero codegen · 4.4×–13.2× vs v0.1.3", "end", 10.2, colHPRW, true)
	s.line(lX+16, pY+33, lX+lW-16, pY+33, "#e2e8f0", 1, false)

	for i, scen := range sc {
		gy := pY + 43 + float64(i)*96.0
		hpFall := scen.byCodec["hyperpb"].mNs
		vtM := scen.byCodec["vtprotobuf"].mNs
		rwM := rw["HyperPBRW/Marshal/"+scen.name+"/hyperpb-rw"].ns
		rwApp := rw["HyperPBRW/Marshal/"+scen.name+"/hyperpb-rw-append"].ns
		maxV := math.Max(hpFall, math.Max(vtM, rwM))

		s.text(lX+16, gy+10, fmt.Sprintf("%s (%s)", scen.name, humanBytes(scen.byCodec["protobuf"].wire)), "start", 11.2, "#111827", true)
		s.text(lX+lW-16, gy+10, fmt.Sprintf("%.1f× vs v0.1.3 · %.1f× append", hpFall/rwM, hpFall/rwApp), "end", 9.6, colHPRW, true)

		bars := []struct {
			lbl  string
			v    float64
			note string
			col  string
			bold bool
		}{
			{"v0.1.3 fallback", hpFall, humanNs(hpFall), colHPFall, false},
			{"vtprotobuf", vtM, humanNs(vtM) + " (codegen)", colVT, false},
			{"hyperpb-rw", rwM, humanNs(rwM) + " (1 alloc)", colHPRW, true},
			{"rw-append", rwApp, humanNs(rwApp) + " (0 allocs)", colHPApp, true},
		}
		bx0 := lX + 106
		barMaxW := 272.0
		for j, b := range bars {
			by := gy + 16 + float64(j)*17.0
			s.text(bx0-8, by+10, b.lbl, "end", 9.5, "#475569", b.bold)
			bw := math.Max((b.v/maxV)*barMaxW, 4)
			s.rect(bx0, by, bw, 12.5, b.col, 2.5)
			s.text(bx0+bw+7, by+10, b.note, "start", 9.5, "#1e293b", b.bold)
		}
	}

	// LEFT BOTTOM PANEL: Tier 3 Pure FieldRead (6 fields + 1 map lookup) (y = 640..816)
	const lBotY = pY + lTopH + 14
	const lBotH = pBottom - lBotY
	s.rectStroke(lX, lBotY, lW, lBotH, "#f8fafc", "#e2e8f0", 1, 8)
	s.text(lX+16, lBotY+22, "4. Tier 3 FieldRead (6 Fields + 1 Map Lookup)", "start", 12.5, "#111827", true)
	s.text(lX+lW-16, lBotY+22, "6.4×–7.6× vs protoreflect", "end", 10.2, colTier3, true)
	s.line(lX+16, lBotY+32, lX+lW-16, lBotY+32, "#e2e8f0", 1, false)

	frScens := []string{"SmallEvent", "LogEntry"}
	for i, name := range frScens {
		gy := lBotY + 40 + float64(i)*66.0
		reflV := rw["HyperPBRW/FieldRead/"+name+"/hyperpb-reflect"]
		typV := rw["HyperPBRW/FieldRead/"+name+"/hyperpb-typed"]
		goV := rw["HyperPBRW/FieldRead/"+name+"/go-struct"]
		maxV := math.Max(reflV.ns, math.Max(typV.ns, goV.ns))

		s.text(lX+16, gy+10, name, "start", 10.8, "#111827", true)
		s.text(lX+lW-16, gy+10, fmt.Sprintf("Tier 3 %.1f× faster than protoreflect (3 → 0 allocs)", reflV.ns/typV.ns), "end", 9.4, colTier3, true)

		bars := []struct {
			lbl  string
			v    benchVal
			col  string
			bold bool
		}{
			{"protoreflect", reflV, colHPFall, false},
			{"Tier 3 typed", typV, colTier3, true},
			{"Go struct", goV, colStruct, false},
		}
		bx0 := lX + 106
		barMaxW := 260.0
		for j, b := range bars {
			by := gy + 15 + float64(j)*15.5
			s.text(bx0-8, by+9.5, b.lbl, "end", 9.4, "#475569", b.bold)
			bw := math.Max((b.v.ns/maxV)*barMaxW, 4)
			s.rect(bx0, by, bw, 11.5, b.col, 2.5)
			note := fmt.Sprintf("%s (%.0f allocs · %s)", humanNs(b.v.ns), b.v.allocs, humanBytes(b.v.B))
			s.text(bx0+bw+7, by+9.5, note, "start", 9.4, "#1e293b", b.bold)
		}
	}

	// RIGHT PANEL TOP: Full RoundTrip across all 5 scenarios (y = 94..480)
	const rX, rW = 592.0, 520.0
	const rTopH = 386.0
	s.rectStroke(rX, pY, rW, rTopH, "#f8fafc", "#e2e8f0", 1, 8)
	s.text(rX+16, pY+23, "2. Full RoundTrip: Marshal + Unmarshal", "start", 13, "#111827", true)
	s.text(rX+rW-16, pY+23, "1.6×–2.7× vs vtproto", "end", 10.5, colHPApp, true)
	s.line(rX+16, pY+33, rX+rW-16, pY+33, "#e2e8f0", 1, false)

	for i, scen := range sc {
		gy := pY + 44 + float64(i)*66.0
		vtRT := scen.byCodec["vtprotobuf"].rt
		pfRT := scen.byCodec["protobuf-fast"].rt
		rwRT := rw["HyperPBRW/RoundTrip/"+scen.name+"/hyperpb-rw-arena"].ns
		maxV := math.Max(vtRT, math.Max(pfRT, rwRT))

		s.text(rX+16, gy+10, scen.name, "start", 11, "#111827", true)
		s.text(rX+rW-16, gy+10, fmt.Sprintf("%.2f× vs vtproto · %.2f× vs pb-fast", vtRT/rwRT, pfRT/rwRT), "end", 9.5, colHPApp, true)

		bars := []struct {
			lbl  string
			v    float64
			note string
			col  string
			bold bool
		}{
			{"vtprotobuf", vtRT, humanNs(vtRT), colVT, false},
			{"pb-fast", pfRT, humanNs(pfRT), colPF, false},
			{"rw-arena", rwRT, humanNs(rwRT) + " (0 allocs)", colHPApp, true},
		}
		bx0 := rX + 86
		barMaxW := 268.0
		for j, b := range bars {
			by := gy + 15 + float64(j)*15.5
			s.text(bx0-8, by+10, b.lbl, "end", 9.5, "#475569", b.bold)
			bw := math.Max((b.v/maxV)*barMaxW, 4)
			s.rect(bx0, by, bw, 12, b.col, 2.5)
			s.text(bx0+bw+7, by+10, b.note, "start", 9.5, "#1e293b", b.bold)
		}
	}

	// RIGHT PANEL BOTTOM: Tier 2 vs Tier 3 Read-Modify-Write (y = 494..816)
	const rBotY = pY + rTopH + 14
	const rBotH = pBottom - rBotY
	s.rectStroke(rX, rBotY, rW, rBotH, "#f8fafc", "#e2e8f0", 1, 8)
	s.text(rX+16, rBotY+22, "3. Read-Modify-Write: Tier 2 vs Tier 3 Typed", "start", 12.5, "#111827", true)
	s.text(rX+rW-16, rBotY+22, "0 allocs · beats vtproto", "end", 10.2, colTier3, true)
	s.line(rX+16, rBotY+32, rX+rW-16, rBotY+32, "#e2e8f0", 1, false)

	rmwScens := []struct {
		name, desc string
	}{
		{"SmallEvent", "mutate string + map upsert (3→4 keys)"},
		{"LogEntry", "mutate string + map upsert (20→21 keys)"},
	}
	for i, rs := range rmwScens {
		gy := rBotY + 42 + float64(i)*124.0
		pbV := rw["HyperPBRW/ReadModifyWrite/"+rs.name+"/protobuf"]
		vtV := rw["HyperPBRW/ReadModifyWrite/"+rs.name+"/vtprotobuf"]
		t2V := rw["HyperPBRW/ReadModifyWrite/"+rs.name+"/hyperpb-rw-arena"]
		t3V := rw["HyperPBRW/ReadModifyWrite/"+rs.name+"/hyperpb-rw-typed"]
		maxV := math.Max(pbV.ns, math.Max(vtV.ns, math.Max(t2V.ns, t3V.ns)))

		s.text(rX+16, gy+10, rs.name, "start", 11, "#111827", true)
		s.text(rX+rW-16, gy+10, fmt.Sprintf("%s · Tier 3 %.2f× vs vtproto", rs.desc, vtV.ns/t3V.ns), "end", 9.4, colTier3, true)

		bars := []struct {
			lbl  string
			v    benchVal
			col  string
			bold bool
		}{
			{"official", pbV, colOff, false},
			{"vtprotobuf", vtV, colVT, false},
			{"Tier 2 (refl)", t2V, colHPApp, false},
			{"Tier 3 (typed)", t3V, colTier3, true},
		}
		bx0 := rX + 96
		barMaxW := 230.0
		for j, b := range bars {
			by := gy + 17 + float64(j)*22.0
			s.text(bx0-8, by+11, b.lbl, "end", 9.6, "#475569", b.bold)
			bw := math.Max((b.v.ns/maxV)*barMaxW, 4)
			s.rect(bx0, by, bw, 14.5, b.col, 2.5)
			note := fmt.Sprintf("%s (%.0f allocs · %s)", humanNs(b.v.ns), b.v.allocs, humanBytes(b.v.B))
			s.text(bx0+bw+7, by+11, note, "start", 9.4, "#1e293b", b.bold)
		}
	}

	// Highlight pill at bottom of Panel 3
	s.rectStroke(rX+16, pBottom-28, rW-32, 20, "#eff6ff", "#bfdbfe", 1, 5)
	s.text(rX+rW/2, pBottom-14.5, "MustBind[S]: binds offsets once → 0 reflection, 0 allocs, beats vtproto on both", "middle", 9.3, "#1d4ed8", true)

	footer(s, W, float64(H), "tillknuesting/hyperpb-go (Tier 1–3; manual Shared.Free() in arena). Raw: results/hyperpb-rw.txt.", machine)
	return s.done(path)
}

// chartICacheAll plots L1i/L2 cache thrashing across ALL 11 Go JSON and Protobuf
// libraries as the working set grows from N = 1 to 512 distinct message types.
func chartICacheAll(machine, path string, ic map[string]benchVal) error {
	if len(ic) == 0 {
		return nil
	}
	const W, H = 1220, 770
	s := newSVG(W, H, "L1i / L2 Cache Thrashing Across All 11 Go JSON and Protobuf Libraries")
	header(s, W, "L1i / L2 Cache Thrashing Across All 11 Go JSON & Protobuf Libraries (N = 1 → 512 Types)",
		"Randomly cycling 1–512 distinct message types on 1 core (Pi 4 Cortex-A72: 48 KiB L1i, 1 MiB L2) · lower is better")

	// Top legend strip explaining line styles
	s.line(28, 75, 56, 75, "#0d9488", 2.8, false)
	s.text(63, 79, "Solid lines = Protobuf runtimes (official, vtprotobuf codegen, protobuf-fast VM, hyperpb-rw)", "start", 10, "#334155", true)
	s.polyline([][2]float64{{620, 75}, {648, 75}}, "#2563eb", 2.0, "5,3")
	s.text(655, 79, "Dashed lines = JSON codecs (stdjson, jsonv2, goccy, sonic, segmentio, easyjson codegen)", "start", 10, "#334155", false)

	nsList := []int{1, 8, 16, 32, 64, 128, 256, 512}
	type seriesSpec struct {
		key, label, col string
		width           float64
		dash            string
		bold            bool
		showDots        bool
	}

	marshalSpecs := []seriesSpec{
		{"hyperpb-rw-append", "rw-append", "#c026d3", 2.8, "", true, true},
		{"protobuf-fast", "pb-fast", "#0d9488", 2.8, "", true, true},
		{"hyperpb-rw", "hyperpb-rw", "#7c3aed", 2.4, "", true, true},
		{"goccy", "goccy", "#2563eb", 2.2, "5,3", true, false},
		{"segmentio", "segmentio", "#0284c7", 1.8, "5,3", false, false},
		{"vtprotobuf", "vtproto", "#dc2626", 3.0, "", true, true},
		{"sonic", "sonic", "#0891b2", 1.8, "5,3", false, false},
		{"protobuf", "official", "#ea580c", 2.0, "", false, false},
		{"easyjson", "easyjson", "#d97706", 1.9, "5,3", false, false},
		{"jsonv2", "jsonv2", "#64748b", 1.6, "5,3", false, false},
		{"stdjson", "stdjson", "#94a3b8", 1.6, "5,3", false, false},
	}

	unmarshalSpecs := []seriesSpec{
		{"hyperpb-arena", "hp-arena", "#c026d3", 2.8, "", true, true},
		{"protobuf-fast", "pb-fast", "#0d9488", 2.8, "", true, true},
		{"hyperpb", "hyperpb", "#7c3aed", 2.4, "", true, true},
		{"sonic", "sonic", "#0891b2", 2.2, "5,3", true, false},
		{"vtprotobuf", "vtproto", "#dc2626", 3.0, "", true, true},
		{"easyjson", "easyjson", "#d97706", 1.9, "5,3", false, false},
		{"goccy", "goccy", "#2563eb", 2.2, "5,3", true, false},
		{"protobuf", "official", "#ea580c", 2.0, "", false, false},
		{"jsonv2", "jsonv2", "#64748b", 1.6, "5,3", false, false},
		{"stdjson", "stdjson", "#94a3b8", 1.6, "5,3", false, false},
		{"segmentio", "segmentio", "#0284c7", 1.7, "5,3", false, false},
	}

	drawPanel := func(x0, y0, pw, ph float64, op, title, badge string, maxY float64, yTicks []float64, specs []seriesSpec) {
		s.rectStroke(x0, y0, pw, ph, "#f8fafc", "#e2e8f0", 1, 8)
		s.text(x0+16, y0+22, title, "start", 12.5, "#111827", true)
		s.text(x0+pw-16, y0+22, badge, "end", 10, "#dc2626", true)
		s.line(x0+16, y0+32, x0+pw-16, y0+32, "#e2e8f0", 1, false)

		px0, px1 := x0+56, x0+406 // plot width = 350 -> 7 intervals * 50px
		py0, py1 := y0+58, y0+ph-38
		xAt := func(i int) float64 { return px0 + float64(i)*((px1-px0)/float64(len(nsList)-1)) }
		yAt := func(ns float64) float64 {
			v := math.Min(ns, maxY)
			return py1 - (v/maxY)*(py1-py0)
		}

		// Shaded cache-overflow zones: L1i (>48 KiB at N>=16) and L2 (>1 MiB at N>=256)
		s.rectAlpha(xAt(2), py0, xAt(6)-xAt(2), py1-py0, "#fef3c7", 0.50)
		s.rectAlpha(xAt(6), py0, xAt(7)-xAt(6), py1-py0, "#fee2e2", 0.65)
		s.text((xAt(2)+xAt(6))/2, py0-7, "> 48 KiB L1i", "middle", 9, "#b45309", true)
		s.text((xAt(6)+xAt(7))/2, py0-7, "> L2", "middle", 9, "#b91c1c", true)

		// Gridlines
		for _, yt := range yTicks {
			yy := yAt(yt)
			s.line(px0, yy, px1, yy, "#e2e8f0", 1, yt > 0)
			lbl := "0"
			if yt > 0 {
				lbl = fmt.Sprintf("%.0f µs", yt/1000)
			}
			s.text(px0-7, yy+3.5, lbl, "end", 9.5, "#64748b", false)
		}
		for i, n := range nsList {
			xx := xAt(i)
			s.line(xx, py0, xx, py1, "#e2e8f0", 0.8, true)
			s.text(xx, py1+14, strconv.Itoa(n), "middle", 9.5, "#475569", n == 1 || n == 256 || n == 512)
		}
		s.text((px0+px1)/2, py1+30, "Distinct message types in working set (N)", "middle", 9.5, "#64748b", false)

		type endLbl struct {
			sp   seriesSpec
			yRaw float64
			y    float64
			ns1  float64
			ns512 float64
		}
		var labels []endLbl

		// Draw curves (JSON dashed first, Protobuf solid on top)
		for pass := range 2 {
			for _, sp := range specs {
				isJSON := sp.dash != ""
				if (pass == 0 && !isJSON) || (pass == 1 && isJSON) {
					continue
				}
				var pts [][2]float64
				var ns1, ns512 float64
				for i, n := range nsList {
					k := fmt.Sprintf("ICache%s/N=%03d/%s", op, n, sp.key)
					v, ok := ic[k]
					if !ok || v.ns == 0 {
						continue
					}
					if n == 1 {
						ns1 = v.ns
					}
					if n == 512 {
						ns512 = v.ns
					}
					pts = append(pts, [2]float64{xAt(i), yAt(v.ns)})
				}
				if len(pts) < 2 {
					continue
				}
				s.polyline(pts, sp.col, sp.width, sp.dash)
				if sp.showDots {
					for _, p := range pts {
						s.circle(p[0], p[1], 2.7, sp.col)
					}
				}
				lastY := pts[len(pts)-1][1]
				labels = append(labels, endLbl{sp: sp, yRaw: lastY, y: lastY, ns1: ns1, ns512: ns512})
			}
		}

		// Anti-collision relaxation for right-side end labels (minGap = 15px)
		sort.Slice(labels, func(i, j int) bool { return labels[i].yRaw < labels[j].yRaw })
		const minGap = 15.0
		for i := 1; i < len(labels); i++ {
			if labels[i].y < labels[i-1].y+minGap {
				labels[i].y = labels[i-1].y + minGap
			}
		}
		if len(labels) > 0 && labels[len(labels)-1].y > py1-2 {
			labels[len(labels)-1].y = py1 - 2
			for i := len(labels) - 2; i >= 0; i-- {
				if labels[i].y > labels[i+1].y-minGap {
					labels[i].y = labels[i+1].y - minGap
				}
			}
		}
		for _, lb := range labels {
			s.line(px1+2, lb.yRaw, px1+10, lb.y, lb.sp.col, 1.0, false)
			ratio := ""
			if lb.sp.key == "vtprotobuf" || (op == "Unmarshal" && lb.sp.key == "goccy") {
				ratio = fmt.Sprintf(" (%.1f×)", lb.ns512/lb.ns1)
			}
			txt := fmt.Sprintf("%s %s%s", lb.sp.label, humanNs(lb.ns512), ratio)
			s.text(px1+13, lb.y+3.2, txt, "start", 9.3, lb.sp.col, lb.sp.bold)
		}
	}

	drawPanel(28, 92, 574, 442, "Marshal", "1. Marshal (N = 1 → 512 Types)", "vtproto 4.1× cliff · goccy & segmentio beat it!", 10500, []float64{0, 2000, 4000, 6000, 8000, 10000}, marshalSpecs)
	drawPanel(618, 92, 574, 442, "Unmarshal", "2. Unmarshal (N = 1 → 512 Types)", "vtproto 2.3× & goccy 2.1× cliffs!", 22000, []float64{0, 5000, 10000, 15000, 20000}, unmarshalSpecs)

	// Bottom Panel 3: Penalty multiplier comparison + Key Crossovers
	const bX, bY, bW, bH = 28.0, 548.0, 1164.0, 180.0
	s.rectStroke(bX, bY, bW, bH, "#f8fafc", "#e2e8f0", 1, 8)
	s.text(bX+16, bY+22, "3. Cache-Thrashing Penalty (N = 512 ÷ N = 1 Latency Multiplier) & Headline Crossovers", "start", 12.5, "#111827", true)
	s.line(bX+16, bY+32, bX+bW-16, bY+32, "#e2e8f0", 1, false)

	type penItem struct {
		op, key, label, col string
		bold                bool
	}
	mPen := []penItem{
		{"Marshal", "vtprotobuf", "vtproto (codegen)", "#dc2626", true},
		{"Marshal", "hyperpb-rw-append", "rw-append (VM)", "#c026d3", false},
		{"Marshal", "protobuf-fast", "pb-fast (VM)", "#0d9488", false},
		{"Marshal", "goccy", "goccy (JSON)", "#2563eb", false},
		{"Marshal", "easyjson", "easyjson (codegen)", "#d97706", false},
		{"Marshal", "sonic", "sonic (JSON)", "#0891b2", false},
	}
	uPen := []penItem{
		{"Unmarshal", "vtprotobuf", "vtproto (codegen)", "#dc2626", true},
		{"Unmarshal", "goccy", "goccy (JSON)", "#2563eb", true},
		{"Unmarshal", "easyjson", "easyjson (codegen)", "#d97706", false},
		{"Unmarshal", "protobuf-fast", "pb-fast (VM)", "#0d9488", false},
		{"Unmarshal", "hyperpb-arena", "hp-arena (VM)", "#c026d3", false},
		{"Unmarshal", "hyperpb", "hyperpb (VM)", "#7c3aed", false},
	}

	drawPenCol := func(cx float64, head string, items []penItem, maxMult float64) {
		s.text(cx, bY+49, head, "start", 10.5, "#0f172a", true)
		bx0 := cx + 114
		barMaxW := 152.0
		for i, it := range items {
			by := bY + 58 + float64(i)*19.0
			v1 := ic[fmt.Sprintf("ICache%s/N=001/%s", it.op, it.key)].ns
			v512 := ic[fmt.Sprintf("ICache%s/N=512/%s", it.op, it.key)].ns
			if v1 == 0 || v512 == 0 {
				continue
			}
			mult := v512 / v1
			s.text(bx0-7, by+10, it.label, "end", 9.3, "#475569", it.bold)
			bw := math.Max((mult/maxMult)*barMaxW, 4)
			s.rect(bx0, by, bw, 12.5, it.col, 2.5)
			s.text(bx0+bw+6, by+10, fmt.Sprintf("%.2f× (%s)", mult, humanNs(v512)), "start", 9.2, "#1e293b", it.bold)
		}
	}

	drawPenCol(bX+16, "Marshal Slowdown (512 vs 1 type)", mPen, 4.4)
	drawPenCol(bX+382, "Unmarshal Slowdown (512 vs 1 type)", uPen, 2.6)

	// Right-side Key Crossovers callout box
	cX := bX + 754
	cW := bW - 770
	s.rectStroke(cX, bY+42, cW, bH-54, "#eff6ff", "#bfdbfe", 1, 6)
	s.text(cX+14, bY+61, "Headline Crossovers at N = 512 Types", "start", 11, "#1e3a8a", true)
	notes := []struct {
		t, col string
		bold   bool
	}{
		{"• Marshal: vtprotobuf (6.74 µs) falls 4.0× — overtaken by", "#b91c1c", true},
		{"  BOTH goccy (5.57 µs) & segmentio (6.03 µs) JSON!", "#b91c1c", true},
		{"• Marshal: O(1) VMs dominate — rw-append 1.99 µs (3.4×),", "#0f766e", false},
		{"  pb-fast 2.37 µs (2.8×, beats hyperpb-rw 3.17 µs!).", "#0f766e", false},
		{"• Unmarshal: sonic JSON (10.08 µs) overtakes vtproto", "#1e3a8a", false},
		{"  (10.14 µs) AND goccy (12.39 µs, 2.1× bytecode cliff)!", "#1e3a8a", false},
		{"• Unmarshal: pb-fast 5.30 µs (3 allocs); hp-arena 1.92 µs.", "#7e22ce", true},
	}
	for i, n := range notes {
		s.text(cX+14, bY+80+float64(i)*14.5, n.t, "start", 9.3, n.col, n.bold)
	}

	footer(s, W, float64(H), "512 distinct types (icache/, -cpu=1); vtprotobuf ~5.1 MiB .text, easyjson ~2.6 MB src, pb-fast 44.4 KiB VM. Raw: results/icache-all.txt.", machine)
	return s.done(path)
}

func maxFloat(vals []float64) float64 {
	m := 0.0
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func main() {
	in := flag.String("in", "RESULTS.md", "input results markdown (from cmd/report)")
	outDir := flag.String("out", "charts", "output directory for SVGs")
	arenaPath := flag.String("arena", "results/arena.txt", "arena benchmark output (optional)")
	fastPath := flag.String("fast", "results/protobuf-fast.txt", "zero-codegen protobuf fork benchmark output (optional)")
	hyperRWPath := flag.String("hyperrw", "results/hyperpb-rw.txt", "hyperpb-rw fork benchmark output (optional)")
	icachePath := flag.String("icache", "results/icache-all.txt", "512-type L1i cache thrashing benchmark output (optional)")
	flag.Parse()

	sc, machine, err := parseResults(*in)
	arenaData := parseArena(*arenaPath)
	mergeArena(sc, arenaData)
	fastData := parseArena(*fastPath)
	mergeFast(sc, fastData)
	hyperRWData := parseArena(*hyperRWPath)
	mergeHyperRW(sc, hyperRWData)
	icacheData := parseArena(*icachePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	jobs := []struct {
		name string
		fn   func([]*scenario, string, string) error
	}{
		{"roundtrip.svg", chartRoundTrip},
		{"wire-size.svg", chartWireSize},
		{"speedup.svg", chartSpeedup},
		{"memory-allocs.svg", chartMemory},
		{"unmarshal-allocs.svg", chartUnmarshalAllocs},
		{"unmarshal-hyperpb.svg", chartUnmarshalHyperPB},
		{"hyperpb-rw.svg", func(sc []*scenario, m, p string) error { return chartHyperPBRW(sc, m, p, hyperRWData) }},
		{"icache-all.svg", func(_ []*scenario, m, p string) error { return chartICacheAll(m, p, icacheData) }},
		{"protobuf-fast.svg", chartProtobufFast},
		{"protobuf-showdown.svg", func(sc []*scenario, m, p string) error { return chartProtobufShowdown(sc, m, p, icacheData) }},
		{"cncf-real-world.svg", chartCNCFRealWorld},
		{"cncf-debug-story.svg", chartCNCFDebugStory},
		{"arena.svg", func(sc []*scenario, m, p string) error { return chartArena(sc, m, p, arenaData) }},
	}
	for _, j := range jobs {
		p := filepath.Join(*outDir, j.name)
		if err := j.fn(sc, machine, p); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", p)
	}
}
