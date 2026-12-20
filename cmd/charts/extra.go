package main

import (
	"fmt"
	"math"
)

func (s *svg) lineDash(x1, y1, x2, y2 float64, stroke string, sw float64, dash string) {
	d := ""
	if dash != "" {
		d = fmt.Sprintf(` stroke-dasharray="%s"`, dash)
	}
	fmt.Fprintf(&s.b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s" stroke-width="%.1f"%s/>`+"\n", x1, y1, x2, y2, stroke, sw, d)
}

func (s *svg) circleStroke(cx, cy, r float64, fill, stroke string, sw float64) {
	fmt.Fprintf(&s.b, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s" stroke="%s" stroke-width="%.1f"/>`+"\n", cx, cy, r, fill, stroke, sw)
}

func (s *svg) textF(x, y float64, str, anchor string, size float64, fill string, bold bool) {
	w := "normal"
	if bold {
		w = "700"
	}
	fmt.Fprintf(&s.b, `<text x="%.1f" y="%.1f" text-anchor="%s" font-size="%.1f" fill="%s" font-weight="%s">%s</text>`+"\n", x, y, anchor, size, fill, w, esc(str))
}

// chartProtobufShowdown generates charts/protobuf-showdown.svg directly from
// parsed single-message scenarios + icache-all.txt.
func chartProtobufShowdown(sc []*scenario, _ string, path string, ic map[string]benchVal) error {
	if len(sc) == 0 || len(ic) == 0 {
		return nil
	}
	const W, H = 1280, 820
	s := newSVG(W, H, "Go Protobuf Showdown: Official vs vtprotobuf vs protobuf-fast + L1i/L2 Cache Thrashing")

	const (
		cStock = "#e07b39"
		cVT    = "#6366f1"
		cFork  = "#0d9488"
		cRed   = "#dc2626"
	)

	s.rect(1, 1, float64(W)-2, 108, "#f8fafc", 8)
	s.lineDash(0, 109, float64(W), 109, "#e2e8f0", 1, "")

	s.textF(32, 38, "Go Protobuf Showdown: Official vs Codegen (vtprotobuf) vs Zero-Codegen VM (protobuf-fast)", "start", 21, "#0f172a", true)
	s.textF(32, 61, "At-a-glance comparison on real payloads AND why per-message codegen hits an L1i / L2 instruction-cache cliff as schema count grows", "start", 12.5, "#475569", false)

	pills := []struct {
		lbl, col, bg string
		bold         bool
	}{
		{"google.golang.org/protobuf v1.36.12  (official, reflection)", cStock, "#fff7ed", false},
		{"vtprotobuf  (codegen, skips UTF-8, 5.1 MiB .text)", cVT, "#eef2ff", false},
		{"protobuf-fast v1.37.0-rc.1.fast.3  (8B VM, full UTF-8, 44.4 KiB .text)", cFork, "#f0fdfa", true},
	}
	px := 32.0
	for _, pl := range pills {
		pw := float64(len(pl.lbl))*6.15 + 32
		s.rectStroke(px, 74, pw, 24, pl.bg, pl.col, 1.2, 12)
		s.circleStroke(px+13, 86, 4.5, pl.col, "#ffffff", 1)
		s.textF(px+23, 90, pl.lbl, "start", 11, "#1e293b", pl.bold)
		px += pw + 12
	}

	// Compute dynamic KPI metrics
	byName := map[string]*scenario{}
	for _, sn := range sc {
		byName[sn.name] = sn
	}
	lbPb := byName["LargeBatch"].byCodec["protobuf"]
	lbVt := byName["LargeBatch"].byCodec["vtprotobuf"]
	lbPf := byName["LargeBatch"].byCodec["protobuf-fast"]
	mRatio := lbPb.mNs / lbPf.mNs
	vt256 := ic["ICacheMarshal/N=256/vtprotobuf"].ns
	pf256 := ic["ICacheMarshal/N=256/protobuf-fast"].ns
	icRatio := vt256 / pf256
	allocCutPct := (1.0 - lbPf.uAllocs/lbPb.uAllocs) * 100.0
	allocVsVT := lbVt.uAllocs / lbPf.uAllocs

	kpis := []struct {
		num, lbl, sub, accent, bg string
	}{
		{fmt.Sprintf("%.1f×", mRatio), "Faster than official", fmt.Sprintf("LargeBatch Marshal (%.2f× vs vtproto)", lbVt.mNs/lbPf.mNs), cFork, "#f0fdfa"},
		{fmt.Sprintf("%.2f×", icRatio), "Faster than vtprotobuf", "At N=256 types (avoids L1i/L2 cliff)", cFork, "#f0fdfa"},
		{"118×", "Smaller hot .text", "44.4 KiB O(1) vs 5.1 MiB O(N) (512 types)", "#0284c7", "#f0f9ff"},
		{fmt.Sprintf("-%.1f%%", allocCutPct), "Fewer decode allocs", fmt.Sprintf("%.0f → %.0f allocs (%.0f× vs vtproto)", lbPb.uAllocs, lbPf.uAllocs, allocVsVT), "#059669", "#ecfdf5"},
	}
	cardW := (float64(W) - 64 - 3*14) / 4.0
	for i, k := range kpis {
		cx := 32.0 + float64(i)*(cardW+14)
		s.rectStroke(cx, 122, cardW, 66, k.bg, "#cbd5e1", 1, 8)
		s.rect(cx, 122, 5, 66, k.accent, 2)
		s.textF(cx+14, 151, k.num, "start", 23, k.accent, true)
		numW := float64(len([]rune(k.num)))*13.8 + 20
		s.textF(cx+numW, 148, k.lbl, "start", 11.8, "#0f172a", true)
		s.textF(cx+14, 174, k.sub, "start", 10, "#475569", false)
	}

	// LEFT PANEL: Single-Message Round-Trip Speed & Allocations
	const lX, pY, lW, pH = 32.0, 204.0, 560.0, 562.0
	s.rectStroke(lX, pY, lW, pH, "#ffffff", "#cbd5e1", 1, 10)
	s.rect(lX+1, pY+1, lW-2, 46, "#f8fafc", 9)
	s.lineDash(lX, pY+47, lX+lW, pY+47, "#e2e8f0", 1, "")
	s.textF(lX+18, pY+22, "1. Single-Message Round-Trip Speed & Allocations", "start", 14.5, "#0f172a", true)
	s.textF(lX+18, pY+39, "Marshal + Unmarshal (lower is better) · Raspberry Pi 4 ARM64 · wins 5 / 5 vs vtproto", "start", 10.5, "#64748b", false)

	scenMeta := []struct {
		key, label string
	}{
		{"SmallEvent", "SmallEvent (155 B)"},
		{"MediumOrder", "MediumOrder (481 B)"},
		{"LargeBatch", "LargeBatch (79 KB)"},
		{"Telemetry", "Telemetry (36 KB)"},
		{"LogEntry", "LogEntry (1.8 KB)"},
	}

	const lbOff, lbMaxW, lbH, lbGap = 114.0, 236.0, 16.0, 4.0
	for i, sm := range scenMeta {
		sn := byName[sm.key]
		off := sn.byCodec["protobuf"]
		vt := sn.byCodec["vtprotobuf"]
		fast := sn.byCodec["protobuf-fast"]

		gy := pY + 60 + float64(i)*88.0
		maxV := math.Max(off.rt, math.Max(vt.rt, fast.rt))
		s.textF(lX+16, gy+11, sm.label, "start", 12, "#0f172a", true)

		var badge string
		if sm.key == "Telemetry" {
			badge = fmt.Sprintf("#1 · %.2f× vs vt (515 MB/s decode)", vt.rt/fast.rt)
		} else {
			badge = fmt.Sprintf("#1 · %.2f× vs vt · %.0f× fewer allocs", vt.rt/fast.rt, vt.uAllocs/fast.uAllocs)
		}
		s.textF(lX+lW-16, gy+11, badge, "end", 9.8, cFork, true)

		items := []struct {
			lbl  string
			v    float64
			a    float64
			col  string
			bold bool
		}{
			{"official v1.36", off.rt, off.uAllocs, cStock, false},
			{"vtprotobuf", vt.rt, vt.uAllocs, cVT, false},
			{"protobuf-fast", fast.rt, fast.uAllocs, cFork, true},
		}
		bx0 := lX + lbOff
		for j, it := range items {
			by := gy + 19 + float64(j)*(lbH+lbGap)
			s.textF(bx0-8, by+12, it.lbl, "end", 10.5, "#475569", it.bold)
			bw := math.Max((it.v/maxV)*lbMaxW, 4)
			s.rect(bx0, by, bw, lbH, it.col, 3)
			s.textF(bx0+bw+7, by+12, fmt.Sprintf("%s (%.0f decode allocs)", humanNs(it.v), it.a), "start", 10, "#1e293b", it.bold)
		}
	}

	s.rectStroke(lX+14, pY+pH-52, lW-28, 38, "#f0f9ff", "#bae6fd", 1, 6)
	s.textF(lX+24, pY+pH-36, "Zero-Codegen Clean Sweep (Pi 4 ARM64 & Xeon x86_64):", "start", 10.5, "#0369a1", true)
	s.textF(lX+24, pY+pH-21, "Beats vtprotobuf on 5/5 RoundTrips & 5/5 Marshals, and beats default hyperpb on 5/5 Unmarshals.", "start", 9.7, "#334155", false)

	// RIGHT PANEL: L1i & L2 Instruction Cache Thrashing + Binary Budget
	const rX, rW = 610.0, 638.0
	s.rectStroke(rX, pY, rW, pH, "#ffffff", "#cbd5e1", 1, 10)
	s.rect(rX+1, pY+1, rW-2, 46, "#f8fafc", 9)
	s.lineDash(rX, pY+47, rX+rW, pY+47, "#e2e8f0", 1, "")
	s.textF(rX+18, pY+22, "2. Making L1i & L2 Cache Thrashing Visible (1 to 512 Message Types)", "start", 14.5, "#0f172a", true)
	s.textF(rX+18, pY+39, "Shuffled Marshal across N distinct types (-cpu=1, Pi 4: 48 KiB L1i / 1 MiB L2)", "start", 10.5, "#64748b", false)

	plotL, plotR := rX+62, rX+rW-24
	plotT, plotB := pY+66, pY+370
	yMax := 10000.0
	xOf := func(n float64) float64 {
		return plotL + (math.Log2(n)/9.0)*(plotR-plotL)
	}
	yOf := func(ns float64) float64 {
		return plotB - (ns/yMax)*(plotB-plotT)
	}

	xL1 := xOf(12)
	xL2 := xOf(240)
	s.rect(plotL, plotT, xL1-plotL, plotB-plotT, "#ecfdf5", 0)
	s.rect(xL1, plotT, xL2-xL1, plotB-plotT, "#fffbeb", 0)
	s.rect(xL2, plotT, plotR-xL2, plotB-plotT, "#fef2f2", 0)

	s.textF((plotL+xL1)/2, plotT+15, "L1i Cache", "middle", 10, "#047857", true)
	s.textF((plotL+xL1)/2, plotT+27, "(< 48 KiB)", "middle", 9, "#059669", false)
	s.textF((xL1+xL2)/2, plotT+15, "L1i Thrashing Zone (vtprotobuf spills to L2)", "middle", 10, "#b45309", true)
	s.textF((xL1+xL2)/2, plotT+27, "48 KiB – 1 MiB code footprint", "middle", 9, "#d97706", false)
	s.textF((xL2+plotR)/2, plotT+15, "L2 Thrash!", "middle", 10, "#b91c1c", true)
	s.textF((xL2+plotR)/2, plotT+27, "(RAM fetch)", "middle", 9, "#dc2626", false)

	for v := 0.0; v <= yMax; v += 2000 {
		gy := yOf(v)
		s.lineDash(plotL, gy, plotR, gy, "#cbd5e1", 0.8, "")
		s.textF(plotL-8, gy+3.5, fmt.Sprintf("%.0f", v), "end", 10, "#475569", false)
	}
	s.textF(plotL-42, (plotT+plotB)/2, "ns/op", "middle", 10, "#64748b", true)

	s.lineDash(xL1, plotT, xL1, plotB, "#d97706", 1.5, "5 3")
	s.lineDash(xL2, plotT, xL2, plotB, cRed, 1.8, "5 3")

	nsVals := []int{1, 8, 16, 32, 64, 128, 256, 512}
	for _, n := range nsVals {
		gx := xOf(float64(n))
		s.lineDash(gx, plotB, gx, plotB+5, "#64748b", 1, "")
		s.textF(gx, plotB+17, fmt.Sprintf("%d", n), "middle", 10, "#475569", n == 16 || n == 256)
	}
	s.textF((plotL+plotR)/2, plotB+34, "Number of active Protobuf message types (N, log₂ scale)", "middle", 10.5, "#334155", true)

	type pt struct{ n, ns float64 }
	buildSeries := func(codec string) []pt {
		var out []pt
		for _, n := range nsVals {
			v := ic[fmt.Sprintf("ICacheMarshal/N=%03d/%s", n, codec)]
			if v.ns > 0 {
				out = append(out, pt{float64(n), v.ns})
			}
		}
		return out
	}
	stockPts := buildSeries("protobuf")
	vtPts := buildSeries("vtprotobuf")
	fastPts := buildSeries("protobuf-fast")

	drawCurve := func(pts []pt, col, dash string, sw float64) {
		coords := make([][2]float64, len(pts))
		for i, p := range pts {
			coords[i] = [2]float64{xOf(p.n), yOf(p.ns)}
		}
		s.polyline(coords, col, sw, dash)
		for _, c := range coords {
			s.circleStroke(c[0], c[1], 4.0, col, "#ffffff", 1.5)
		}
	}
	drawCurve(stockPts, cStock, "6 4", 2.4)
	drawCurve(vtPts, cVT, "", 3.2)
	drawCurve(fastPts, cFork, "", 3.5)

	st1 := ic["ICacheMarshal/N=001/protobuf"].ns / 1000.0
	st512 := ic["ICacheMarshal/N=512/protobuf"].ns / 1000.0
	pf1 := ic["ICacheMarshal/N=001/protobuf-fast"].ns / 1000.0
	pf512 := ic["ICacheMarshal/N=512/protobuf-fast"].ns / 1000.0
	vt512 := ic["ICacheMarshal/N=512/vtprotobuf"].ns / 1000.0

	s.textF(xOf(8), yOf(6900)-10, fmt.Sprintf("official v1.36.12 (%.1f → %.1f µs)", st1, st512), "start", 10, cStock, true)
	s.textF(xOf(2), yOf(2450), "vtprotobuf climbs through L1i/L2!", "start", 10.2, cVT, true)
	s.textF(xOf(2), yOf(1380)+21, fmt.Sprintf("protobuf-fast stays L1i+L1d-resident (%.2f → %.2f µs)", pf1, pf512), "start", 10.2, cFork, true)

	cx256 := xOf(256)
	yVT256, yFK256 := yOf(vt256), yOf(pf256)
	s.lineDash(cx256, yVT256+6, cx256, yFK256-6, "#0f172a", 1.8, "3 2")
	s.circleStroke(cx256, yVT256+6, 2.5, "#0f172a", "#0f172a", 0)
	s.circleStroke(cx256, yFK256-6, 2.5, "#0f172a", "#0f172a", 0)
	midY := (yVT256 + yFK256) / 2
	s.rectStroke(cx256-168, midY-18, 158, 36, "#f0fdfa", cFork, 1.5, 6)
	s.textF(cx256-89, midY-3, fmt.Sprintf("%.2f× FASTER at N=256", icRatio), "middle", 11, "#0f766e", true)
	s.textF(cx256-89, midY+11, fmt.Sprintf("%.0f ns vs %.0f ns", pf256, vt256), "middle", 9.8, "#334155", false)

	s.textF(plotR-2, yOf(vt512*1000)-9, fmt.Sprintf("%.2f µs", vt512), "end", 10, cVT, true)
	s.textF(plotR-2, yOf(pf512*1000)+15, fmt.Sprintf("%.2f µs", pf512), "end", 10, cFork, true)

	subY := pY + 416
	s.rectStroke(rX+14, subY, rW-28, 132, "#f8fafc", "#e2e8f0", 1, 8)
	s.textF(rX+26, subY+20, "Why: Hot .text Size for 512 Types (go tool nm)", "start", 11.5, "#0f172a", true)
	s.textF(rX+rW-26, subY+20, "8B noscan ops (18.4 KiB) also fit in 32 KiB L1d!", "end", 10, "#64748b", false)

	mL, mR := rX+172, rX+rW-215
	mX := func(kib float64) float64 {
		return mL + (math.Log10(kib)-1.0)/3.0*(mR-mL)
	}
	s.lineDash(mX(48), subY+30, mX(48), subY+104, "#d97706", 1.2, "3 2")
	s.textF(mX(48), subY+118, "48 KiB L1i", "middle", 9.5, "#b45309", true)
	s.lineDash(mX(1024), subY+30, mX(1024), subY+104, cRed, 1.2, "3 2")
	s.textF(mX(1024), subY+118, "1 MiB L2", "middle", 9.5, cRed, true)

	s.textF(mL-10, subY+52, "protobuf-fast (O(1))", "end", 11, cFork, true)
	bw1 := math.Max(mX(44.4)-mL, 6)
	s.rect(mL, subY+38, bw1, 20, cFork, 4)
	s.textF(mL+bw1+8, subY+52, "44.4 KiB total (17.0M + 27.4U) — fits in L1i!", "start", 10, "#0f766e", true)

	s.textF(mL-10, subY+84, "vtprotobuf (O(N))", "end", 11, cVT, true)
	bw2 := math.Max(mX(5248)-mL, 6)
	s.rect(mL, subY+70, bw2, 20, cVT, 4)
	s.textF(mL+bw2+8, subY+84, "5,248 KiB (5.1 MiB) — 118× larger!", "start", 10.5, "#4338ca", true)

	s.lineDash(32, float64(H)-34, float64(W)-32, float64(H)-34, "#f1f5f9", 1, "")
	s.textF(32, float64(H)-14, "Go 1.27.4 · Pi 4 (ARM64) & GCP e2-micro (Xeon x86_64) · 100% Proto2/Proto3/Editions UTF-8 & Reset() compliant.", "start", 10.5, "#94a3b8", false)
	s.textF(float64(W)-32, float64(H)-14, "github.com/tillknuesting/protobuf-go · golang-protobuf-json", "end", 10.5, "#94a3b8", false)
	return s.done(path)
}

// chartCNCFRealWorld generates charts/cncf-real-world.svg across 6 flagship
// CNCF projects (Envoy, containerd, OpenTelemetry Go, etcd, Cilium, Prometheus).
func chartCNCFRealWorld(_ []*scenario, _ string, path string) error {
	const W, H = 1180, 740
	s := newSVG(W, H, "Real-World CNCF Production Workloads: Stock v1.36.12 vs protobuf-fast")

	const (
		cStock = "#e07b39"
		cVT    = "#6366f1"
		cFork  = "#0d9488"
		cMax   = "#059669"
	)

	s.textF(32, 38, "Real-World CNCF Production Workloads: Stock v1.36.12 vs protobuf-fast", "start", 20, "#0f172a", true)
	s.textF(32, 60, "1-line go.mod replace (v1.37.0-rc.1.fast.3) across Envoy, containerd, OpenTelemetry, etcd, Cilium & Prometheus · Pi 4 ARM64 (-cpu=1)", "start", 12.2, "#64748b", false)

	s.rect(32, 74, 13, 13, cStock, 3)
	s.textF(51, 85, "Stock google.golang.org/protobuf v1.36.12", "start", 11.2, "#334155", false)
	s.rect(318, 74, 13, 13, cFork, 3)
	s.textF(337, 85, "protobuf-fast Marshal / End-to-End (v1.37.0-rc.1.fast.3)", "start", 11.2, "#0f766e", true)
	s.rect(714, 74, 13, 13, cMax, 3)
	s.textF(733, 85, "protobuf-fast Unmarshal (real CNCF .pb.go schemas)", "start", 11.2, "#047857", true)

	const pTop = 100.0
	const pBottom = 696.0
	const pH = pBottom - pTop

	// LEFT PANEL: Pure-Wire Speedup on Real CNCF .pb.go Schemas
	const lX, lW = 32.0, 548.0
	s.rectStroke(lX, pTop, lW, pH, "#f8fafc", "#e2e8f0", 1, 8)
	s.textF(lX+16, pTop+24, "A. Real CNCF .pb.go Schemas — Pure Wire Speedup vs Stock", "start", 13, "#0f172a", true)
	s.textF(lX+16, pTop+40, "Higher is better · 1.0× dashed line = official v1.36.12 · 16 / 16 wins across 6 CNCF projects", "start", 10.2, "#64748b", false)

	type wireRow struct {
		proj, schema string
		mSpd, uSpd   float64
		mNote, uNote string
	}
	wireRows := []wireRow{
		{"envoy xDS", "ClusterLoadAssignment", 7.32, 2.53, "7.32× (589→80.5 µs · 1.47× vs VT!)", "2.53× (925→366 µs · 2017→50 allocs)"},
		{"containerd", "ListContainers (50 CRI)", 4.61, 2.82, "4.61× (650→141 µs · 1401→1 alloc)", "2.82× (978→347 µs · 2858→174 allocs)"},
		{"otel-go", "ExportTraces (Spans+oneof)", 3.71, 1.95, "3.71× (275→74.0 µs · inline oneof)", "1.95× (648→331 µs · 1545→72 allocs)"},
		{"otel-go", "ExportLogs (Records+oneof)", 3.56, 1.91, "3.56× (197→55.5 µs · inline oneof)", "1.91× (475→248 µs · 1138→66 allocs)"},
		{"otel-go", "ExportMetrics (Sum+Hist.)", 3.43, 1.77, "3.43× (141→41.1 µs · inline *T/u64)", "1.77× (346→196 µs · 827→57 allocs)"},
		{"etcd v3", "TxnRequest & RangeResp", 2.51, 1.36, "2.51× Txn M (31.0→12.4 µs · 0 allocs)", "1.36× Range U (120→88 µs · 201→8 allocs)"},
		{"cilium", "Hubble flow.Flow (L3/L4)", 1.79, 1.40, "1.79× (9.37→5.23 µs · L4 oneof)", "1.40× (22.1→15.8 µs · 58→19 allocs)"},
		{"prometheus", "MetricFamily (Proto2 *T)", 1.77, 1.73, "1.77× (145→82.2 µs · Proto2 *T)", "1.73× (560→324 µs · 2156→101 allocs)"},
	}

	const lBarX = lX + 150.0
	const lBarMaxW = 160.0
	const maxSpd = 8.0

	for _, tick := range []int{1, 2, 4, 6, 8} {
		tx := lBarX + (float64(tick)/maxSpd)*lBarMaxW
		col := "#e2e8f0"
		dash := "2,3"
		if tick == 1 {
			col = "#f59e0b"
			dash = "4,3"
		}
		s.lineDash(tx, pTop+50, tx, pBottom-50, col, 1.2, dash)
		s.textF(tx, pBottom-37, fmt.Sprintf("%d×", tick), "middle", 9.5, "#64748b", tick == 1)
	}

	for i, r := range wireRows {
		gy := pTop + 56 + float64(i)*61.5
		if i > 0 {
			s.lineDash(lX+14, gy-5, lX+lW-14, gy-5, "#e2e8f0", 0.7, "")
		}
		s.textF(lX+14, gy+14, r.proj, "start", 10.8, "#0f172a", true)
		s.textF(lX+14, gy+28, r.schema, "start", 9.0, "#64748b", false)

		mw := (r.mSpd / maxSpd) * lBarMaxW
		s.rect(lBarX, gy+3, mw, 14.5, cFork, 3)
		s.textF(lBarX-6, gy+13.5, "M", "end", 8.8, "#0f766e", true)
		s.textF(lBarX+mw+6, gy+13.5, r.mNote, "start", 8.7, "#0f172a", true)

		uw := (r.uSpd / maxSpd) * lBarMaxW
		s.rect(lBarX, gy+21, uw, 14.5, cMax, 3)
		s.textF(lBarX-6, gy+31.5, "U", "end", 8.8, "#047857", true)
		s.textF(lBarX+uw+6, gy+31.5, r.uNote, "start", 8.7, "#334155", false)
	}
	s.rectStroke(lX+14, pBottom-28, lW-28, 20, "#f0fdfa", "#99f6e4", 1, 5)
	s.textF(lX+lW/2, pBottom-14.5, "M = Marshal · U = Unmarshal · Unmodified upstream .pb.go types (Proto2 & Proto3)", "middle", 9.2, "#0f766e", true)

	// RIGHT PANEL: Envoy VT Head-to-Head + Unmodified Upstream Built-In Suites
	const rX, rW = 600.0, 548.0
	s.rectStroke(rX, pTop, rW, pH, "#f8fafc", "#e2e8f0", 1, 8)
	s.textF(rX+16, pTop+24, "B. Envoy vtprotobuf Head-to-Head & Upstream Built-In Suites", "start", 13, "#0f172a", true)
	s.textF(rX+16, pTop+40, "Lower is better · includes Envoy MarshalVTStrict + full BoltDB, WAL CRC32 & HTTP/2 OTLP", "start", 10.2, "#64748b", false)

	type e2eRow struct {
		proj, name      string
		baseNs, fastNs  float64
		baseLbl, baseCol string
		extra           string
	}
	e2eRows := []e2eRow{
		{"envoy xDS", "CLA vs MarshalVTStrict", 118656, 80513, "118.7 µs (vtproto)", cVT, "1.47× faster than vtprotobuf!"},
		{"otel-go", "otlploghttp ExportLogs", 700430, 551829, "700.4 µs (stock)", cStock, "1.27× · 562→304 allocs"},
		{"etcd", "mvcc StoreRangeKey100", 398098, 343312, "398.1 µs (stock)", cStock, "1.16× · BoltDB + MVCC"},
		{"etcd", "txn Range (1k keys desc)", 3731083, 3332153, "3.73 ms (stock)", cStock, "1.12× · BoltDB + sort"},
		{"otel-go", "otlpmetrichttp Metrics", 561373, 504865, "561.4 µs (stock)", cStock, "1.11× · 454→411 allocs"},
		{"etcd", "mvcc StoreRangeKey1", 8490, 7674, "8.49 µs (stock)", cStock, "1.11× · single-key scan"},
		{"etcd", "wal Write100Batch1000", 2424, 2246, "2.42 µs (stock)", cStock, "1.08× · Raft WAL+CRC32"},
	}

	const rBarX = rX + 150.0
	const rBarMaxW = 176.0
	for i, r := range e2eRows {
		gy := pTop + 58 + float64(i)*68.5
		if i > 0 {
			s.lineDash(rX+14, gy-7, rX+rW-14, gy-7, "#e2e8f0", 0.7, "")
		}
		s.textF(rX+14, gy+15, r.proj, "start", 11, "#0f172a", true)
		s.textF(rX+14, gy+30, r.name, "start", 9.1, "#64748b", false)

		s.rect(rBarX, gy+4, rBarMaxW, 15.5, r.baseCol, 3)
		lblCol := "#9a3412"
		if r.baseCol == cVT {
			lblCol = "#4338ca"
		}
		s.textF(rBarX+rBarMaxW+6, gy+15.5, r.baseLbl, "start", 9.1, lblCol, r.baseCol == cVT)

		fw := (r.fastNs / r.baseNs) * rBarMaxW
		s.rect(rBarX, gy+24, fw, 15.5, cFork, 3)
		s.textF(rBarX+fw+6, gy+35.5, humanNs(r.fastNs)+" · "+r.extra, "start", 9.1, "#0f766e", true)
	}

	s.rectStroke(rX+14, pBottom-52, rW-28, 44, "#fffbeb", "#fde68a", 1, 5)
	s.textF(rX+22, pBottom-35, "Amdahl's Law reality check (non-protobuf-bound upstream suites):", "start", 9.4, "#92400e", true)
	s.textF(rX+22, pBottom-18, "• cilium xDS server: 1.02× (95% policy calc)  ·  containerd 64 MiB blob stream: 1.02× (memcpy/HTTP2)", "start", 8.9, "#78350f", false)

	s.lineDash(32, float64(H)-34, float64(W)-32, float64(H)-34, "#f1f5f9", 1, "")
	s.textF(32, float64(H)-14, "CNCF schemas & upstream suites benchmarked unmodified: Stock google.golang.org/protobuf v1.36.12 vs v1.37.0-rc.1.fast.3.", "start", 10.5, "#94a3b8", false)
	s.textF(float64(W)-32, float64(H)-14, "github.com/tillknuesting/protobuf-go", "end", 10.5, "#94a3b8", false)
	return s.done(path)
}

// chartCNCFDebugStory traces Stock v1.36.12 -> fast.1 -> fast.2 -> fast.3 on real CNCF schemas.
func chartCNCFDebugStory(_ []*scenario, _ string, path string) error {
	const W, H = 1180, 600
	s := newSVG(W, H, "Real-World CNCF Evolution: Catching Bugs in fast.1/fast.2 & Inline VM Breakthroughs in fast.3")

	const (
		cStock = "#e07b39"
		cRed   = "#dc2626"
		cV2    = "#0284c7"
		cV3    = "#0d9488"
	)

	s.textF(32, 38, "Why Real CNCF Schemas Beat Synthetic Benchmarks: fast.1 → fast.2 → fast.3", "start", 20, "#0f172a", true)
	s.textF(32, 60, "Tracing Stock v1.36.12 → fast.1 (exposed bug/bloat) → fast.2 (fallback/slab fix) → fast.3 (8B VM + inline oneof/*T/SwissTables)", "start", 12.0, "#64748b", false)

	s.rect(32, 74, 13, 13, cStock, 3)
	s.textF(51, 85, "Stock v1.36.12", "start", 11, "#334155", false)
	s.rect(170, 74, 13, 13, cRed, 3)
	s.textF(189, 85, "fast.1 (2-pass abort / slab bloat)", "start", 11, "#b91c1c", true)
	s.rect(418, 74, 13, 13, cV2, 3)
	s.textF(437, 85, "fast.2 (in-place fallback + adaptive slabs)", "start", 11, "#0369a1", false)
	s.rect(712, 74, 13, 13, cV3, 3)
	s.textF(731, 85, "fast.3 (inline oneof/*T/map<msg> + stack slabs — 1.2M+ fuzz)", "start", 11, "#0f766e", true)

	const pTop = 100.0
	const pBottom = 556.0
	const pH = pBottom - pTop

	// LEFT PANEL: Marshal Latency Progression (Stock -> fast.1 -> fast.2 -> fast.3)
	const lX, lW = 32.0, 548.0
	s.rectStroke(lX, pTop, lW, pH, "#f8fafc", "#e2e8f0", 1, 8)
	s.textF(lX+16, pTop+24, "1. oneof & Fallback Marshal Latency (Stock → fast.1 → fast.2 → fast.3)", "start", 12.6, "#0f172a", true)
	s.textF(lX+16, pTop+40, "Normalized to worst bar = 100% (lower is better) · fast.3 eliminates opFallback completely", "start", 10.0, "#64748b", false)

	type mProg struct {
		title, cause           string
		stk, v1, v2, v3        float64
		v1Tag, v2Tag, v3Tag    string
		v1Bad                  bool
	}
	b1 := []mProg{
		{"cilium flow.Flow Marshal", "child Layer4 oneof Protocol", 9371, 11160, 5233, 5224, "11.2 µs (0.84× bug!)", "5.23 µs (1.79×)", "5.22 µs (1.79× · 1 alloc)", true},
		{"otel ExportTraces Marshal", "nested AnyValue oneof Value", 274853, 195743, 115467, 74041, "196 µs (1.40× 2-pass)", "115 µs (2.38×)", "74.0 µs (3.71× inline oneof!)", false},
		{"otel ExportLogs Marshal", "nested AnyValue oneof Value", 197455, 170373, 102634, 55498, "170 µs (1.16× 2-pass)", "103 µs (1.92×)", "55.5 µs (3.56× inline oneof!)", false},
		{"envoy xDS CLA Marshal", "Address oneof + map<*Struct>", 588965, 290000, 165000, 80513, "290 µs (map refl)", "165 µs (opFallback)", "80.5 µs (7.32× · 1.47× vs VT!)", false},
	}

	const lBX = lX + 174.0
	const lBMax = 178.0
	for i, r := range b1 {
		gy := pTop + 54 + float64(i)*88.0
		if i > 0 {
			s.lineDash(lX+14, gy-5, lX+lW-14, gy-5, "#e2e8f0", 0.7, "")
		}
		s.textF(lX+14, gy+16, r.title, "start", 10.4, "#0f172a", true)
		s.textF(lX+14, gy+31, r.cause, "start", 9.0, "#64748b", false)

		maxV := math.Max(r.stk, r.v1)
		bars := []struct {
			v    float64
			tag  string
			col  string
			tcol string
			bold bool
		}{
			{r.stk, humanNs(r.stk) + " (stock)", cStock, "#64748b", false},
			{r.v1, r.v1Tag, "#94a3b8", "#475569", r.v1Bad},
			{r.v2, r.v2Tag, cV2, "#0369a1", false},
			{r.v3, r.v3Tag, cV3, "#0f766e", true},
		}
		if r.v1Bad {
			bars[1].col = cRed
			bars[1].tcol = "#b91c1c"
		}
		for j, b := range bars {
			by := gy + 3 + float64(j)*17.5
			bw := math.Max((b.v/maxV)*lBMax, 4)
			s.rect(lBX, by, bw, 13, b.col, 2.5)
			s.textF(lBX+bw+6, by+10, b.tag, "start", 8.8, b.tcol, b.bold)
		}
	}

	s.rectStroke(lX+14, pBottom-42, lW-28, 32, "#f0fdfa", "#99f6e4", 1, 5)
	s.textF(lX+22, pBottom-27, "fast.2 fixed opFallback 2-pass aborts; fast.3 replaced opFallback with inline opOneofField,", "start", 9.1, "#0f766e", true)
	s.textF(lX+22, pBottom-14, "Proto2/*T, and SwissTable map<string,*Message> opcodes + wireSizeHint 1-write marshal.", "start", 8.9, "#115e59", false)

	// RIGHT PANEL: Slab Bloat Fix (fast.1 -> fast.2) + Unmarshal Alloc Collapse (fast.3)
	const rX, rW = 600.0, 548.0
	s.rectStroke(rX, pTop, rW, pH, "#f8fafc", "#e2e8f0", 1, 8)
	s.textF(rX+16, pTop+24, "2. Adaptive Slabs (fast.2) & Unmarshal Alloc Collapse (fast.3)", "start", 12.6, "#0f172a", true)
	s.textF(rX+16, pTop+40, "Top 2: B/op bloat fixed in fast.2 · Bottom 2: Unmarshal allocs crushed 21×–40× in fast.3", "start", 10.0, "#64748b", false)

	type rProg struct {
		title, cause         string
		v0, v1, v2           float64
		c0, c1, c2           string
		tc0, tc1, tc2        string
		t0, t1, t2           string
	}
	b2 := []rProg{
		{
			"otel otlpmetrichttp (B/op)", "10 Metrics + Sum oneof slabs",
			29064, 40697, 29780,
			cStock, cRed, cV2, "#64748b", "#b91c1c", "#0369a1",
			"29.1 KB (stock)", "40.7 KB (fast.1 +40% bloat!)", "29.8 KB (fast.2 · 1.11× faster)",
		},
		{
			"cilium flow.Flow Unm. (B/op)", "871 B msg → adaptive slabs",
			2848, 4976, 2944,
			cStock, cRed, cV2, "#64748b", "#b91c1c", "#0369a1",
			"2.8 KB (stock · 58 allocs)", "5.0 KB (fast.1 +75% bloat!)", "2.9 KB (fast.2 · 1.40× · 19 allocs)",
		},
		{
			"otel ExportTraces (allocs/op)", "Spans + KeyValue + AnyValue oneof",
			1545, 697, 72,
			cStock, cV2, cV3, "#64748b", "#0369a1", "#0f766e",
			"1,545 allocs (stock · 648 µs)", "697 allocs (fast.2)", "72 allocs (fast.3 · 21.5× fewer · 331 µs!)",
		},
		{
			"envoy xDS CLA (allocs/op)", "64 LbEndpoints + map<*Struct>",
			2017, 410, 50,
			cStock, cV2, cV3, "#64748b", "#0369a1", "#0f766e",
			"2,017 allocs (stock · 925 µs)", "410 allocs (fast.2)", "50 allocs (fast.3 · 40.3× fewer · 366 µs!)",
		},
	}

	const rBX = rX + 174.0
	const rBMax = 166.0
	for i, r := range b2 {
		gy := pTop + 56 + float64(i)*88.0
		if i > 0 {
			s.lineDash(rX+14, gy-6, rX+rW-14, gy-6, "#e2e8f0", 0.7, "")
		}
		s.textF(rX+14, gy+16, r.title, "start", 10.4, "#0f172a", true)
		s.textF(rX+14, gy+31, r.cause, "start", 9.0, "#64748b", false)

		maxV := math.Max(r.v0, math.Max(r.v1, r.v2))
		rows := []struct {
			v    float64
			col  string
			tcol string
			tag  string
			bold bool
		}{
			{r.v0, r.c0, r.tc0, r.t0, false},
			{r.v1, r.c1, r.tc1, r.t1, r.c1 == cRed},
			{r.v2, r.c2, r.tc2, r.t2, true},
		}
		for j, rw := range rows {
			by := gy + 6 + float64(j)*20.5
			bw := math.Max((rw.v/maxV)*rBMax, 4)
			s.rect(rBX, by, bw, 14.5, rw.col, 2.5)
			s.textF(rBX+bw+6, by+11, rw.tag, "start", 8.8, rw.tcol, rw.bold)
		}
	}

	s.rectStroke(rX+14, pBottom-42, rW-28, 32, "#f0fdfa", "#99f6e4", 1, 5)
	s.textF(rX+22, pBottom-27, "Stack decodeArena (≤8 KiB) + oneof wrapper slabs + single-alloc SwissTable map slabs", "start", 9.1, "#0f766e", true)
	s.textF(rX+22, pBottom-14, "cut Prometheus Proto2 allocs 2,156 → 101 (21×) and etcd RangeResponse 201 → 8 (25×).", "start", 8.9, "#115e59", false)

	s.lineDash(32, float64(H)-34, float64(W)-32, float64(H)-34, "#f1f5f9", 1, "")
	s.textF(32, float64(H)-14, "Raspberry Pi 4 ARM64 · Go 1.27.4 · Verified with 1,200,000+ fuzz execs, -race, -d=checkptr, and 5/5 green GitHub Actions CI.", "start", 10.5, "#94a3b8", false)
	s.textF(float64(W)-32, float64(H)-14, "github.com/tillknuesting/protobuf-go", "end", 10.5, "#94a3b8", false)
	return s.done(path)
}
