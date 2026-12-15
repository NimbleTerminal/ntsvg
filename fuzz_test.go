package ntsvg

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"nimbleterminal.dev/ntmediabox"
)

// Keep XML mutation inputs bounded so each iteration tests parser behavior
// rather than exhausting memory. Normal tests cover the larger wire limits.
const maxFuzzSVGBytes = 64 << 10

func FuzzMetadataDecode(f *testing.F) {
	valid, err := encodeMetadataWithWarning(testMetadata(), "partial SVG")
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range [][]byte{
		valid, nil, []byte(`null`), []byte(`{"version":99}`),
		[]byte(`{"version":1,"metadata":{"view_box":[0,0,100,10],"element_counts":{"svg":-1},"total_elements":-1}}`),
		[]byte(`{"version":1,"metadata":{"view_box":[0,0,1e999,10]}}`),
		[]byte(`{"version":1,"metadata":{"view_box":[0,0,100,10],"element_counts":{"svg":1},"total_elements":2}}`),
		[]byte("\xff\x00{"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxMetadataBytes+1 {
			return
		}
		envelope, err := decodeMetadataEnvelope(data)
		if err != nil {
			return
		}
		// An accepted envelope must survive canonical JSON serialization with
		// no lost fields or numeric changes. Encoding can expand escapes past
		// the byte limit, so that separate size rejection is permitted.
		canonical, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("accepted metadata cannot be serialized: %v", err)
		}
		if len(canonical) > maxMetadataBytes {
			return
		}
		again, err := decodeMetadataEnvelope(canonical)
		if err != nil || !reflect.DeepEqual(envelope, again) {
			t.Fatalf("unstable metadata round trip: %v", err)
		}
	})
}

func FuzzSVGMetadata(f *testing.F) {
	for _, seed := range []string{
		`<svg viewBox="0 0 100 10"><title>Example</title><rect width="100%" height="100%"/></svg>`,
		`<svg viewBox="NaN 0 100 10"><desc>A & B</desc>`,
		`<svg viewBox="0 0 NaN 10" width="1e2px" height="1e1px"/>`,
		`<s:svg xmlns:s="http://www.w3.org/2000/svg"><s:title>Text</s:title></s:svg>`,
		"<svg><title>\x00</title></svg>", ``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxFuzzSVGBytes {
			return
		}
		doc, _ := scanMetadata("fuzz.svg", data, 128)
		if doc == nil {
			return
		}
		metadata := doc.metadata()
		encoded, err := encodeMetadata(metadata)
		if err != nil {
			t.Fatalf("extracted metadata cannot cross the wire: %v", err)
		}
		decoded, err := decodeMetadata(encoded)
		if err != nil || !reflect.DeepEqual(metadata, decoded) {
			t.Fatalf("metadata changed across the wire: %v", err)
		}
		if decoded.TotalElements != doc.TotalElements() || decoded.CountCapped != doc.CountCapped() {
			t.Fatal("metadata lost element totals")
		}
	})
}

func FuzzDimensions(f *testing.F) {
	for _, seed := range [][3]string{
		{"0 0 100 10", "100", "10"}, {"NaN 2 100 10", "100", "10"},
		{"0 0 NaN 10", "1e2px", "1e1px"}, {"", "1e-2", "1E+2"},
		{"", "100%", "NaN"}, {"0 0 1e309 10", "1e999", "1e-999"},
		{"", "1em", "2ex"}, {"", "1e+px", ".5e2"},
	} {
		f.Add(seed[0], seed[1], seed[2])
	}
	f.Fuzz(func(t *testing.T, box, width, height string) {
		if len(box)+len(width)+len(height) > maxFuzzSVGBytes {
			return
		}
		for _, text := range []string{width, height} {
			v := parseLength(text)
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatal("length parser returned an unusable size")
			}
		}
		doc := &Document{viewBox: box, rawWidth: width, rawHeight: height}
		doc.deriveSize()
		metadata := doc.metadata()
		if err := validateMetadata(metadata); err != nil {
			t.Fatalf("dimension fallback produced invalid metadata: %v", err)
		}
		if metadata.ViewBox[2] != doc.viewW || metadata.ViewBox[3] != doc.viewH {
			t.Fatal("metadata and document dimensions disagree")
		}
	})
}

func FuzzFitDims(f *testing.F) {
	f.Add(16.0, 9.0, uint16(8191), uint16(8191), uint16(8191), uint32((4<<20)-1))
	f.Add(10000.0, 1.0, uint16(8191), uint16(0), uint16(8191), uint32(2))
	f.Add(1.0, 10000.0, uint16(0), uint16(8191), uint16(8191), uint32(2))
	f.Add(math.NaN(), math.Inf(1), uint16(63), uint16(63), uint16(63), uint32(4095))
	f.Add(math.SmallestNonzeroFloat64, math.MaxFloat64, uint16(8191), uint16(8191), uint16(8191), uint32(0))
	f.Fuzz(func(t *testing.T, vw, vh float64, width, height, edge uint16, pixels uint32) {
		maxW, maxH, maxEdge := 1+int(width%8192), 1+int(height%8192), 1+int(edge%8192)
		maxPixels := 1 + int(pixels%(16<<20))
		w, h := fitDims(vw, vh, maxW, maxH, maxEdge, maxPixels)
		if w < 1 || h < 1 || w > maxW || h > maxH || w > maxEdge || h > maxEdge || w > maxPixels/h {
			t.Fatalf("fitDims(%g,%g,%d,%d,%d,%d) = %dx%d exceeds bounds", vw, vh, maxW, maxH, maxEdge, maxPixels, w, h)
		}
	})
}

func FuzzRootViewBox(f *testing.F) {
	for _, seed := range []string{
		`<svg viewBox="NaN 0 100 10"><rect width="100%"/></svg>`,
		`<?xml version="1.0"?><!-- <svg/> --><svg width='1e2px' height='10'/>`,
		`<s:svg xmlns:s="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="a&amp;b"><s:rect/>`,
		`<svg data-note='a &amp; &quot;b&quot; &gt;'><title>A & B</title>`,
		`<svg viewBox="bad" viewBox="0 0 20 10"/>`, ``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxFuzzSVGBytes {
			return
		}
		box := [4]float64{3, 4, 100, 10}
		normalized, err := withRootViewBox(data, box)
		if err != nil {
			return
		}
		before, start, end, err := fuzzRootToken(data)
		if err != nil {
			t.Fatal(err)
		}
		after, nextStart, nextEnd, err := fuzzRootToken(normalized)
		if err != nil {
			t.Fatalf("normalization broke the opening tag: %v", err)
		}
		if before.Name != after.Name || !bytes.Equal(data[:start], normalized[:nextStart]) || !bytes.Equal(data[end:], normalized[nextEnd:]) {
			t.Fatal("normalization changed content outside the opening tag")
		}
		var original, actual []xml.Attr
		for _, attr := range before.Attr {
			if attr.Name.Local != "viewBox" {
				original = append(original, attr)
			}
		}
		viewBoxes := 0
		for _, attr := range after.Attr {
			if attr.Name.Local == "viewBox" {
				viewBoxes++
				parsed, ok := parseViewBoxRect(attr.Value)
				if !ok || parsed != box {
					t.Fatal("resolved viewport was lost")
				}
			} else {
				actual = append(actual, attr)
			}
		}
		if viewBoxes != 1 || !reflect.DeepEqual(original, actual) {
			t.Fatal("normalization changed unrelated attributes")
		}
		again, err := withRootViewBox(normalized, box)
		if err != nil || !bytes.Equal(normalized, again) {
			t.Fatalf("normalization is not idempotent: %v", err)
		}
	})
}

func fuzzRootToken(data []byte) (xml.StartElement, int64, int64, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		start := dec.InputOffset()
		token, err := dec.RawToken()
		if err != nil {
			return xml.StartElement{}, 0, 0, err
		}
		if root, ok := token.(xml.StartElement); ok && root.Name.Local == "svg" {
			return root, start, dec.InputOffset(), nil
		}
	}
}

func FuzzSanitizeForTerminal(f *testing.F) {
	for _, seed := range []string{
		"",
		"plain-diagram.svg",
		"\x1b]0;pwned\x07\x1b[2J\x1b[H",
		"\x1b]52;c;cHduZWQ=\x07",
		"line1\r\nline2\tcol\v\fend",
		"\u202e\u2066trojan\u2069\u200b\ufeff",
		string([]byte{0xff, 0xfe, 0x00, 0x7f, 0x80, 0x9b, 0xed, 0xa0, 0x80}),
		"emoji 🚀✨ café",
	} {
		f.Add(seed, uint8(40), uint8(10))
	}
	f.Fuzz(func(t *testing.T, input string, colsRaw, rowsRaw uint8) {
		if len(input) > 16<<10 {
			return
		}
		out := SanitizeForTerminal(input)
		if !utf8.ValidString(out) {
			t.Fatal("SanitizeForTerminal emitted invalid UTF-8")
		}
		if SanitizeForTerminal(out) != out {
			t.Fatal("SanitizeForTerminal is not idempotent")
		}
		for _, r := range out {
			if !unicode.IsPrint(r) {
				t.Fatalf("SanitizeForTerminal kept non-printable rune %U", r)
			}
		}

		cols := int(colsRaw % 80)
		rows := int(rowsRaw % 30)
		doc := &Document{
			name:      input,
			viewW:     300,
			viewH:     150,
			rawWidth:  input,
			rawHeight: input,
			titles:    []string{input},
			descs:     []string{input},
			counts:    map[string]int{input: 3, "svg": 1},
			total:     4,
			capped:    true,
		}
		// Unstyled Model: renderInfoView must never emit ESC or non-printable
		// runes other than '\n', even when every Document string is hostile.
		m := Model{cols: cols, rows: rows, doc: doc}
		info := m.renderInfoView()
		if !utf8.ValidString(info) {
			t.Fatal("renderInfoView emitted invalid UTF-8")
		}
		for _, r := range info {
			if r != '\n' && !unicode.IsPrint(r) {
				t.Fatalf("renderInfoView leaked non-printable rune %U", r)
			}
		}
		if rows > 0 && strings.Count(info, "\n")+1 > rows {
			t.Fatalf("renderInfoView height %d exceeded rows=%d", strings.Count(info, "\n")+1, rows)
		}
		overlaid := m.overlayInfoView("base row 0\nbase row 1\nbase row 2")
		if !utf8.ValidString(overlaid) {
			t.Fatal("overlayInfoView emitted invalid UTF-8")
		}
	})
}

type boundsOnlyImage struct {
	bounds image.Rectangle
}

func (b boundsOnlyImage) ColorModel() color.Model { return color.RGBAModel }
func (b boundsOnlyImage) Bounds() image.Rectangle { return b.bounds }
func (b boundsOnlyImage) At(int, int) color.Color { return color.RGBA{} }

type noSubImage struct {
	img image.Image
}

func (n noSubImage) ColorModel() color.Model { return n.img.ColorModel() }
func (n noSubImage) Bounds() image.Rectangle { return n.img.Bounds() }
func (n noSubImage) At(x, y int) color.Color { return n.img.At(x, y) }

func FuzzViewportCrop(f *testing.F) {
	f.Add(int16(0), int16(0), uint16(100), uint16(80), 0, 0.0, 0.0)
	f.Add(int16(0), int16(0), uint16(100), uint16(80), 2, 0.25, 0.5)
	f.Add(int16(0), int16(0), uint16(0), uint16(0), 3, 0.5, 0.5)
	f.Add(int16(-50), int16(-40), uint16(100), uint16(100), 2, 1e100, -1e100)
	f.Add(int16(-10), int16(20), uint16(1), uint16(1), 64, math.NaN(), math.Inf(1))

	f.Fuzz(func(t *testing.T, minX, minY int16, w, h uint16, zoom int, panX, panY float64) {
		b := image.Rect(int(minX), int(minY), int(minX)+int(w), int(minY)+int(h))
		crop := viewportCropRect(boundsOnlyImage{bounds: b}, zoom, panX, panY)
		if zoom <= 0 || b.Empty() {
			if !crop.Empty() {
				t.Fatalf("viewportCropRect(%v, zoom=%d) = %v, want empty", b, zoom, crop)
			}
		} else {
			if crop.Empty() || !crop.In(b) {
				t.Fatalf("viewportCropRect(%v, zoom=%d, pan=%g,%g) = %v, want non-empty inside bounds",
					b, zoom, panX, panY, crop)
			}
		}

		if w <= 32 && h <= 32 {
			rgba := image.NewRGBA(b)
			sub1 := cropToViewport(rgba, zoom, panX, panY)
			sub2 := cropToViewport(noSubImage{img: rgba}, zoom, panX, panY)
			if sub1 == nil || sub2 == nil {
				t.Fatal("cropToViewport returned nil")
			}
			if sub1.Bounds().Dx() != sub2.Bounds().Dx() || sub1.Bounds().Dy() != sub2.Bounds().Dy() {
				t.Fatalf("cropToViewport subImager vs draw fallback mismatch: %v vs %v", sub1.Bounds(), sub2.Bounds())
			}
		}
	})
}

func FuzzRasterizeAndWorker(f *testing.F) {
	for _, seed := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 80"><title>Demo</title><rect x="5" y="5" width="40" height="30" fill="#4e79a7"/><circle cx="70" cy="40" r="20" fill="#e15759" opacity="0.6"/></svg>`,
		`<svg viewBox="0 0 100 100"><defs><linearGradient id="g"><stop offset="0%" stop-color="red"/><stop offset="100%" stop-color="blue"/></linearGradient></defs><path d="M10 10 C 20 80, 80 20, 90 90 Z" fill="url(#g)" stroke="black" stroke-dasharray="4 2"/></svg>`,
		`<svg viewBox="0 0 100 100"><defs><pattern id="p" width="10" height="10" patternUnits="userSpaceOnUse"><line x1="0" y1="0" x2="10" y2="10" stroke="green" stroke-dasharray="2 2"/></pattern></defs><rect width="100" height="100" fill="url(#p)"/></svg>`,
		`<svg viewBox="0 0 100 100"><defs><pattern id="p" width="10" height="10" patternUnits="userSpaceOnUse"><path transform="scale(1000000)" d="M0 0 L40 0" stroke="black" stroke-dasharray="1 1"/></pattern></defs><rect width="100" height="100" fill="url(#p)"/></svg>`,
		`<svg viewBox="0 0 100 100"><line x1="0" y1="0" x2="30000000" y2="0" stroke="black" stroke-dasharray="0.02" stroke-dashoffset="30000000"/></svg>`,
		`<svg viewBox="0 0 100 100"><path transform="scale(1000000)" d="M0 0 L100 100" stroke="black" stroke-dasharray="1 1"/></svg>`,
		`<svg viewBox="NaN 0 100 10" width="1e2px" height="1e1px"><text x="10" y="10">hello</text></svg>`,
		`<svg><g opacity="0.5"><use href="#a"/><polygon id="a" points="0,0 20,10 10,30"/></g>`,
		"",
	} {
		f.Add([]byte(seed), 0.25, 0.25, 0.5, 0.5, int16(48), int16(48))
	}

	f.Fuzz(func(t *testing.T, data []byte, nx, ny, nw, nh float64, reqW, reqH int16) {
		if len(data) > maxFuzzSVGBytes {
			return
		}
		lim := Limits{
			MaxFileBytes:    maxFuzzSVGBytes,
			MaxElements:     256,
			MaxRenderEdge:   64,
			MaxRenderPixels: 2048,
		}
		factory := DefaultRendererFactoryWithLimits(lim)
		r, _ := factory("fuzz.svg", data)
		if r != nil {
			defer r.Close()
			vbW, vbH := r.ViewBox()
			if !(vbW > 0 && vbH > 0) || math.IsInf(vbW, 0) || math.IsInf(vbH, 0) {
				t.Fatalf("invalid renderer ViewBox %v×%v", vbW, vbH)
			}
			if mp, ok := r.(MetadataProvider); ok {
				if err := validateMetadata(mp.Metadata()); err != nil {
					t.Fatalf("renderer produced invalid metadata: %v", err)
				}
			}
			if img, err := r.Render(int(reqW), int(reqH)); err == nil {
				if img == nil {
					t.Fatal("Render returned nil image without error")
				}
				b := img.Bounds()
				if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > lim.MaxRenderEdge || b.Dy() > lim.MaxRenderEdge || b.Dx()*b.Dy() > lim.MaxRenderPixels {
					t.Fatalf("Render bounds %v exceeded limits", b)
				}
			}
			nonFiniteRegion := math.IsNaN(nx) || math.IsNaN(ny) || math.IsNaN(nw) || math.IsNaN(nh) ||
				math.IsInf(nx, 0) || math.IsInf(ny, 0) || math.IsInf(nw, 0) || math.IsInf(nh, 0)
			sub, regErr := r.RenderRegion(48, 48, nx, ny, nw, nh)
			if nonFiniteRegion && regErr == nil {
				t.Fatal("RenderRegion accepted non-finite coordinates")
			}
			if regErr == nil {
				if sub == nil {
					t.Fatal("RenderRegion returned nil image without error")
				}
				b := sub.Bounds()
				if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > 48 || b.Dy() > 48 || b.Dx()*b.Dy() > lim.MaxRenderPixels {
					t.Fatalf("RenderRegion bounds %v exceeded limits", b)
				}
			}
		}

		// Exercise the confined worker RPC handler in-memory.
		h := &svgWorkerHandler{limits: lim}
		defer h.Close()
		openResp, openErr := h.Handle(ntmediabox.RenderRequest{
			Kind:      "svg-open",
			Name:      "fuzz.svg",
			Width:     64,
			Height:    64,
			MaxPixels: 2048,
			Data:      data,
		})
		if openErr == nil {
			if openResp.Ended || !(openResp.Width > 0 && openResp.Height > 0) ||
				math.IsInf(openResp.Width, 0) || math.IsInf(openResp.Height, 0) {
				t.Fatalf("invalid worker svg-open response: %+v", openResp)
			}
			if _, err := decodeMetadataEnvelope(openResp.Meta); err != nil {
				t.Fatalf("worker svg-open emitted invalid metadata envelope: %v", err)
			}
			regResp, regErr := h.Handle(ntmediabox.RenderRequest{
				Kind:      "svg-region",
				Width:     int(reqW),
				Height:    int(reqH),
				MaxPixels: 1024,
				Region:    [4]float64{nx, ny, nw, nh},
			})
			if regErr == nil {
				if regResp.Image == nil {
					t.Fatal("worker svg-region returned nil image without error")
				}
				b := regResp.Image.Bounds()
				if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > 64 || b.Dy() > 64 || b.Dx()*b.Dy() > 1024 {
					t.Fatalf("worker svg-region image %v exceeded budget", b)
				}
			}
		}

		h2 := &svgWorkerHandler{limits: lim}
		defer h2.Close()
		oneResp, oneErr := h2.Handle(ntmediabox.RenderRequest{
			Kind:      "svg",
			Name:      "fuzz.svg",
			Width:     32,
			Height:    32,
			MaxPixels: 1024,
			Data:      data,
		})
		if oneErr == nil {
			if !oneResp.Ended || oneResp.Image == nil {
				t.Fatalf("invalid one-shot worker response: %+v", oneResp)
			}
			b := oneResp.Image.Bounds()
			if b.Dx() < 1 || b.Dy() < 1 || b.Dx() > 32 || b.Dy() > 32 || b.Dx()*b.Dy() > 1024 {
				t.Fatalf("worker one-shot image %v exceeded budget", b)
			}
		}
	})
}
