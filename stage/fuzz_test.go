package stage

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const maxFuzzStageBytes = 16 << 10

func FuzzStageXML(f *testing.F) {
	f.Add(100.0, 80.0, 10.0, 20.0, 30.0, 40.0, 2.0, 0.5, 12.0,
		"Demo Title", "hello <world> & \"friends\"", "#4e79a7",
		[]byte{0, 0, 0, 0, 0, 0, 0x24, 0x40, 0, 0, 0, 0, 0, 0, 0x34, 0x40})
	f.Add(math.NaN(), math.Inf(1), math.Inf(-1), math.Copysign(0, -1), 1e30, -1e-9,
		math.NaN(), math.Inf(1), math.Inf(-1),
		"bad\x00title]]>", "line1\r\nline2\t\x07\ufffe\uffff", string([]byte{0xff, 0xfe, '"', '<', '&'}),
		[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f, 0, 0, 0, 0, 0, 0, 0xf0, 0x7f})

	f.Fuzz(func(t *testing.T, w, h, a, b, c, d, sw, op, fs float64, title, text, style string, ptsRaw []byte) {
		if len(title)+len(text)+len(style)+len(ptsRaw) > maxFuzzStageBytes {
			return
		}
		pts := decodeFuzzPoints(ptsRaw, 64)
		p := Paint{
			Fill:        style,
			Stroke:      text,
			StrokeWidth: sw,
			Opacity:     op,
			Dash:        style,
			LineCap:     text,
			FontFamily:  style,
			FontSize:    fs,
			TextAnchor:  text,
		}
		st := New(w, h).
			Background(style).
			SetTitle(title).
			Line(a, b, c, d, Paint{StrokeWidth: sw}).
			Line(a, b, c, d, p).
			Rect(a, b, c, d, p).
			RoundRect(a, b, c, d, sw, fs, p).
			Circle(a, b, c, p).
			Ellipse(a, b, c, d, p).
			Polyline(pts, Paint{}).
			Polyline(pts, p).
			Polygon(pts, p).
			Path(style, p).
			Text(a, b, text, p)

		gotW, gotH := st.Size()
		if !(gotW > 0 && gotH > 0) || math.IsInf(gotW, 0) || math.IsInf(gotH, 0) {
			t.Fatalf("Stage.Size() = %v×%v", gotW, gotH)
		}
		svg := st.Bytes()
		if st.String() != string(svg) {
			t.Fatal("Stage.String() disagreed with Stage.Bytes()")
		}
		validateFuzzStageSVG(t, svg)
	})
}

func FuzzChartXML(f *testing.F) {
	f.Add(320.0, 200.0, "Quarterly Sales", "white",
		[]byte{3, 2, 'Q', '1', 'Q', '2', 'Q', '3', 0, 0, 0, 0, 0, 0, 0x24, 0x40, 0, 0, 0, 0, 0, 0, 0x34, 0x40})
	f.Add(0.5, 0.25, "fractional-unit-box", "", []byte{1, 1, 'x', 0, 0, 0, 0, 0, 0, 0, 0xf0, 0x3f})
	f.Add(math.NaN(), math.Inf(-1), "bad\x00chart]]>", "\"<>&\x1f",
		[]byte{2, 3, 0xff, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xef, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xef, 0xff})

	f.Fuzz(func(t *testing.T, w, h float64, title, bg string, raw []byte) {
		if len(title)+len(bg)+len(raw) > maxFuzzStageBytes {
			return
		}
		ch := NewChart(w, h).SetTitle(title).SetBackground(bg)
		if len(raw) >= 2 {
			nLabels := int(raw[0] % 8)
			nSeries := int(raw[1] % 6)
			cur := raw[2:]

			if nLabels > 0 {
				labels := make([]string, 0, nLabels)
				for i := 0; i < nLabels && len(cur) > 0; i++ {
					take := int(cur[0]%12) + 1
					cur = cur[1:]
					if take > len(cur) {
						take = len(cur)
					}
					labels = append(labels, string(cur[:take]))
					cur = cur[take:]
				}
				ch.SetLabels(labels...)
			}

			for si := 0; si < nSeries && len(cur) > 0; si++ {
				hdr := cur[0]
				cur = cur[1:]
				var name, color string
				if hdr&1 != 0 && len(cur) > 0 {
					take := int(cur[0]%10) + 1
					cur = cur[1:]
					if take > len(cur) {
						take = len(cur)
					}
					name = string(cur[:take])
					cur = cur[take:]
				}
				if hdr&2 != 0 && len(cur) > 0 {
					take := int(cur[0]%10) + 1
					cur = cur[1:]
					if take > len(cur) {
						take = len(cur)
					}
					color = string(cur[:take])
					cur = cur[take:]
				}
				nVals := int((hdr>>2)%16) + 1
				vals := make([]float64, 0, nVals)
				for vi := 0; vi < nVals && len(cur) >= 8; vi++ {
					vals = append(vals, math.Float64frombits(binary.LittleEndian.Uint64(cur[:8])))
					cur = cur[8:]
				}
				ch.AddSeries(name, color, vals...)
			}
		}

		validateFuzzStageSVG(t, ch.BarStage().Bytes())
		validateFuzzStageSVG(t, ch.LineStage().Bytes())
	})
}

func decodeFuzzPoints(raw []byte, maxPts int) []Point {
	n := len(raw) / 16
	if n > maxPts {
		n = maxPts
	}
	pts := make([]Point, n)
	for i := 0; i < n; i++ {
		off := i * 16
		pts[i] = Point{
			X: math.Float64frombits(binary.LittleEndian.Uint64(raw[off : off+8])),
			Y: math.Float64frombits(binary.LittleEndian.Uint64(raw[off+8 : off+16])),
		}
	}
	return pts
}

func validateFuzzStageSVG(t *testing.T, svg []byte) {
	t.Helper()
	if !utf8.Valid(svg) {
		t.Fatal("Stage emitted invalid UTF-8")
	}
	dec := xml.NewDecoder(bytes.NewReader(svg))
	dec.Strict = true
	depth := 0
	seenRoot := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Stage emitted invalid XML 1.0: %v", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			isRoot := depth == 0 && el.Name.Local == "svg"
			if isRoot {
				seenRoot = true
			}
			depth++
			for _, attr := range el.Attr {
				checkStageNumericAttr(t, isRoot, attr)
			}
		case xml.EndElement:
			depth--
		}
	}
	if !seenRoot || depth != 0 {
		t.Fatalf("Stage XML root/depth mismatch: seenRoot=%v depth=%d", seenRoot, depth)
	}
}

func checkStageNumericAttr(t *testing.T, isRoot bool, attr xml.Attr) {
	t.Helper()
	parseFinite := func(s string) float64 {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("non-finite attribute %s=%q (err=%v)", attr.Name.Local, attr.Value, err)
		}
		return v
	}
	switch attr.Name.Local {
	case "width", "height":
		v := parseFinite(attr.Value)
		if isRoot && !(v > 0) {
			t.Fatalf("root %s=%v, want > 0", attr.Name.Local, v)
		}
	case "x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry":
		_ = parseFinite(attr.Value)
	case "stroke-width", "font-size":
		if v := parseFinite(attr.Value); !(v > 0) {
			t.Fatalf("%s=%v, want > 0", attr.Name.Local, v)
		}
	case "opacity":
		if v := parseFinite(attr.Value); !(v > 0 && v < 1) {
			t.Fatalf("opacity=%v, want (0,1)", v)
		}
	case "viewBox":
		fields := strings.Fields(attr.Value)
		if len(fields) != 4 {
			t.Fatalf("viewBox=%q, want 4 numbers", attr.Value)
		}
		for i, f := range fields {
			v := parseFinite(f)
			if i >= 2 && !(v > 0) {
				t.Fatalf("viewBox[%d]=%v, want > 0", i, v)
			}
		}
	case "points":
		if attr.Value == "" {
			return
		}
		for _, pair := range strings.Fields(attr.Value) {
			xy := strings.Split(pair, ",")
			if len(xy) != 2 {
				t.Fatalf("malformed points pair %q", pair)
			}
			_ = parseFinite(xy[0])
			_ = parseFinite(xy[1])
		}
	}
}
