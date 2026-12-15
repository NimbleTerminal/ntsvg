package stage

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStageToSVG(t *testing.T) {
	s := New(100, 80).
		Background("white").
		SetTitle("test stage").
		Rect(10, 10, 30, 20, Fill("#f00")).
		Circle(50, 40, 15, Fill("blue").WithOpacity(0.5)).
		Line(0, 0, 100, 80, Stroke("black", 2).WithDash("4 2").WithLineCap("round")).
		Text(50, 70, "hi", Paint{}.WithFont("sans-serif", 10))

	if got := s.Title(); got != "test stage" {
		t.Errorf("Title() = %q, want %q", got, "test stage")
	}

	out := s.ToSVG()
	if s.String() != out {
		t.Error("String() did not match ToSVG()")
	}
	var buf bytes.Buffer
	if _, err := s.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if buf.String() != out {
		t.Error("WriteTo() did not match ToSVG()")
	}

	for _, want := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"`,
		`viewBox="0 0 100 80"`,
		"<title>test stage</title>",
		`<rect`, `<circle`, `<line`, `<text`,
		`opacity="0.5"`,
		`stroke-dasharray="4 2"`,
		`stroke-linecap="round"`,
		`font-size="10"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ToSVG() missing %q\n---\n%s", want, out)
		}
	}
}

func TestStageEscaping(t *testing.T) {
	s := New(50, 50).Text(0, 10, `a<b>&"c`, Paint{})
	out := s.ToSVG()
	if strings.Contains(out, "<b>") {
		t.Errorf("text content not escaped:\n%s", out)
	}
	if !strings.Contains(out, "&lt;b&gt;") {
		t.Errorf("expected escaped text in:\n%s", out)
	}
}

func TestStageClampsDimensions(t *testing.T) {
	s := New(-5, 0)
	w, h := s.Size()
	if w < 1 || h < 1 {
		t.Errorf("New(-5,0) Size = %g×%g, want >= 1×1", w, h)
	}
}

func TestChartBarStage(t *testing.T) {
	s := NewChart(320, 200).
		SetTitle("bars").
		SetLabels("a", "b", "c").
		AddSeries("s1", "", 3, 7, 5).
		AddSeries("s2", "#f80", 6, 2, 8).
		BarStage()

	out := s.ToSVG()
	if !strings.Contains(out, "<title>bars</title>") {
		t.Errorf("bar chart missing title:\n%s", out)
	}
	if strings.Count(out, "<rect") < 6 {
		t.Errorf("bar chart should have >= 6 bar rects, got:\n%s", out)
	}
}

func TestChartLineStage(t *testing.T) {
	s := NewChart(320, 200).
		SetLabels("jan", "feb", "mar", "apr").
		AddSeries("temp", "", 1, 4, 9, 16).
		LineStage()

	out := s.ToSVG()
	if !strings.Contains(out, "<polyline") {
		t.Errorf("line chart missing polyline:\n%s", out)
	}
}

func TestEmptyChartIsValid(t *testing.T) {
	s := NewChart(200, 120).BarStage()
	if !strings.Contains(s.ToSVG(), "<svg") {
		t.Error("empty bar chart did not emit <svg>")
	}
	s = NewChart(200, 120).LineStage()
	if !strings.Contains(s.ToSVG(), "<svg") {
		t.Error("empty line chart did not emit <svg>")
	}
}

func assertStrictStageXML(t *testing.T, svg []byte) {
	t.Helper()
	if !utf8.Valid(svg) {
		t.Fatalf("emitted invalid UTF-8:\n%s", svg)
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
			t.Fatalf("strict XML parse failed: %v\n---\n%s", err, svg)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if depth == 0 && el.Name.Local == "svg" {
				seenRoot = true
			}
			depth++
			for _, attr := range el.Attr {
				switch attr.Name.Local {
				case "width", "height", "viewBox", "x", "y", "x1", "y1", "x2", "y2",
					"cx", "cy", "r", "rx", "ry", "points", "stroke-width", "font-size", "opacity":
					if strings.Contains(attr.Value, "NaN") || strings.Contains(attr.Value, "Inf") {
						t.Fatalf("non-finite %s=%q\n---\n%s", attr.Name.Local, attr.Value, svg)
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	if !seenRoot || depth != 0 {
		t.Fatalf("unexpected XML structure (seenRoot=%v depth=%d)", seenRoot, depth)
	}
}

func TestStageNonFiniteAndControlCharacters(t *testing.T) {
	for _, dim := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -10} {
		st := New(dim, dim)
		w, h := st.Size()
		if !(w >= 1 && h >= 1) || math.IsInf(w, 0) || math.IsInf(h, 0) {
			t.Fatalf("New(%v,%v) Size = %v×%v", dim, dim, w, h)
		}
		ch := NewChart(dim, dim)
		assertStrictStageXML(t, ch.BarStage().Bytes())
		assertStrictStageXML(t, ch.LineStage().Bytes())
	}

	var zero Stage
	assertStrictStageXML(t, zero.Bytes())

	hostile := "bad\x00\x01\x08\x0b\x0c\x1f]]>\r\n\t\"'<>&\ufffe\uffff" + string([]byte{0xff, 0xfe, 0xed, 0xa0, 0x80})
	p := Paint{
		Fill:        hostile,
		Stroke:      hostile,
		StrokeWidth: math.NaN(),
		Opacity:     math.Inf(1),
		Dash:        hostile,
		LineCap:     hostile,
		FontFamily:  hostile,
		FontSize:    math.Inf(1),
		TextAnchor:  hostile,
	}
	st := New(math.NaN(), math.Inf(1)).
		Background(hostile).
		SetTitle(hostile).
		Line(math.NaN(), math.Inf(1), math.Inf(-1), math.Copysign(0, -1), Paint{StrokeWidth: math.Inf(1)}).
		Rect(1e30, -1e-9, math.NaN(), math.Inf(-1), p).
		RoundRect(0, 0, 10, 10, math.NaN(), math.Inf(1), p).
		Circle(math.NaN(), 0, math.Inf(1), p).
		Ellipse(0, math.Inf(-1), 1, 2, p).
		Polyline([]Point{{X: math.NaN(), Y: math.Inf(1)}, {X: 1, Y: 2}}, Paint{}).
		Polygon([]Point{{X: -0.0, Y: 1e-12}}, p).
		Path(hostile, p).
		Text(math.NaN(), math.Inf(1), hostile, p)

	assertStrictStageXML(t, st.Bytes())
}

func TestChartExtremeAndNonFiniteSeries(t *testing.T) {
	cases := [][]float64{
		{math.NaN(), math.Inf(1), math.Inf(-1)},
		{math.NaN(), 42, math.Inf(1)},
		{-math.MaxFloat64, math.MaxFloat64},
		{math.MaxFloat64, math.MaxFloat64},
		{-math.MaxFloat64, -math.MaxFloat64},
		{1e18, 2e18, -3e18},
	}
	for _, vals := range cases {
		ch := NewChart(320, 200).
			SetTitle("extreme\x00title").
			SetLabels("l1\x00", "l2]]>", "l3\xff").
			AddSeries("s\x07", "", vals...)
		bar := ch.BarStage().Bytes()
		line := ch.LineStage().Bytes()
		assertStrictStageXML(t, bar)
		assertStrictStageXML(t, line)
	}
	// Verify roundTo does not overflow int64 for large values.
	if got := trimNum(1e18); strings.HasPrefix(got, "-") {
		t.Fatalf("trimNum(1e18) wrapped negative: %q", got)
	}
}
