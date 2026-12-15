// render.go: the Renderer abstraction and the default oksvg/rasterx
// rasterizer.
//
// The widget owns a per-document Renderer whose lifetime is tied to the
// loaded SVG — SetSVG closes the previous one and opens a new one via
// the configured RendererFactory. The default backend (oksvg + rasterx)
// is pure Go with no system dependencies, so RasterMode works on every
// build target, including GOOS=js and GOOS=wasip1.

package ntsvg

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/NimbleMarkets/oksvg" // fork of github.com/srwiley/oksvg
	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
)

// Renderer rasterizes a single parsed SVG document. Implementations are
// constructed via a RendererFactory (which parses the document) and
// released via Close.
type Renderer interface {
	// Render rasterizes the SVG into an RGBA bitmap that fits within
	// maxW × maxH pixels while preserving the document's aspect ratio.
	// The renderer may return a smaller image when its own resource
	// caps (pixel budget, edge length) bind first. Equivalent to
	// RenderRegion over the full 0, 0, 1, 1 viewBox rectangle.
	Render(maxW, maxH int) (image.Image, error)

	// RenderRegion rasterizes only the sub-rectangle of the document
	// given in normalized [0, 1] viewBox coordinates — top-left
	// (nx, ny), size (nw, nh) — into a bitmap fitted to maxW × maxH.
	// Re-rasterizing the region (rather than upscaling a crop of a
	// fixed bitmap) keeps zoomed-in views vector-sharp.
	RenderRegion(maxW, maxH int, nx, ny, nw, nh float64) (image.Image, error)

	// ViewBox reports the document's intrinsic dimensions in user
	// units (its viewBox, or width/height attributes, or the SVG
	// spec's 300 × 150 default when the document declares neither).
	ViewBox() (w, h float64)

	// Close releases any resources held by the renderer. Safe to call
	// more than once.
	Close() error
}

// RendererFactory parses an SVG from raw bytes and returns a Renderer
// bound to it. name is a human-readable label (typically the filename
// or "embedded"), used for diagnostics; it is not parsed.
//
// The widget invokes the factory on every SetSVG / SetSVGData call. For
// path-based loads the widget reads the file once (subject to
// Limits.MaxFileBytes) and passes the bytes here, so factories never
// have to do their own I/O.
type RendererFactory func(name string, data []byte) (Renderer, error)

// DefaultRendererFactory returns a RendererFactory backed by
// oksvg/rasterx with default Limits applied. Pure Go, no CGO, no system
// dependencies — works on native, WASM, and WASI builds alike.
func DefaultRendererFactory() RendererFactory {
	return DefaultRendererFactoryWithLimits(Limits{})
}

// DefaultRendererFactoryWithLimits is the same factory parameterised by
// resource caps. MaxRenderPixels and MaxRenderEdge are enforced inside
// the renderer (the only layer that knows the document's aspect ratio);
// MaxFileBytes is enforced upstream of the factory by the loader.
func DefaultRendererFactoryWithLimits(limits Limits) RendererFactory {
	return DefaultRendererFactoryWithImages(limits, nil)
}

// DefaultRendererFactoryWithImages adds a host-supplied allowlist of decoded
// raster images, keyed by SVG image href. No resources are fetched or decoded.
// Images must remain immutable for the lifetime of the returned renderers.
func DefaultRendererFactoryWithImages(limits Limits, images map[string]image.Image) RendererFactory {
	limits.applyDefaults()
	return func(name string, data []byte) (Renderer, error) {
		if len(data) == 0 {
			return nil, fmt.Errorf("parse %q: empty svg data", name)
		}
		doc, scanErr := scanMetadata(name, data, limits.MaxElements)
		if doc == nil {
			return nil, fmt.Errorf("parse %q: %w", name, scanErr)
		}
		metadata := doc.metadata()
		normalized, err := withRootViewBox(data, metadata.ViewBox)
		if err != nil {
			return nil, fmt.Errorf("normalize %q: %w", name, err)
		}
		icon, err := parseIconWithImages(normalized, images)
		if icon == nil {
			return nil, fmt.Errorf("parse %q: %w", name, err)
		}
		// Use one resolved viewBox for metadata, fitting, and draw transforms.
		// oksvg may retain a zero or partially parsed box after an invalid
		// root attribute; repairing only vbW/vbH leaves SetTarget unscaled.
		icon.ViewBox.X, icon.ViewBox.Y = metadata.ViewBox[0], metadata.ViewBox[1]
		icon.ViewBox.W, icon.ViewBox.H = metadata.ViewBox[2], metadata.ViewBox[3]
		sanitizeIcon(icon, limits.MaxRenderEdge)
		vbW, vbH := icon.ViewBox.W, icon.ViewBox.H
		r := &oksvgRenderer{
			icon:      icon,
			metadata:  metadata,
			vbW:       vbW,
			vbH:       vbH,
			maxPixels: limits.MaxRenderPixels,
			maxEdge:   limits.MaxRenderEdge,
		}
		if err = errors.Join(scanErr, err); err != nil {
			return r, fmt.Errorf("parse %q: %w", name, err)
		}
		return r, nil
	}
}

// parseIcon wraps oksvg.ReadIconStream with a panic recover. The oksvg
// parser is robust for well-formed input but a hostile or truncated
// document can trip an unguarded slice index deep in the path parser;
// turning that into an error keeps the load goroutine alive.
func parseIcon(data []byte) (*oksvg.SvgIcon, error) {
	return parseIconWithImages(data, nil)
}

func parseIconWithImages(data []byte, images map[string]image.Image) (icon *oksvg.SvgIcon, err error) {
	defer func() {
		if r := recover(); r != nil {
			icon, err = nil, fmt.Errorf("svg parser panic: %v", r)
		}
	}()
	// IgnoreErrorMode: skip elements oksvg doesn't understand rather
	// than failing the whole parse — a viewer should render what it
	// can of a partially-supported document.
	return oksvg.ReadIconStreamWithImages(bytes.NewReader(data), images, oksvg.IgnoreErrorMode)
}

// oksvgRenderer rasterizes one parsed SVG icon. The icon is immutable
// after parse except for SetTarget, which Render mutates under mu so
// concurrent Render calls (e.g. an in-flight render racing a resize-
// triggered one) can't corrupt the shared transform.
type oksvgRenderer struct {
	mu        sync.Mutex
	icon      *oksvg.SvgIcon
	metadata  Metadata
	vbW, vbH  float64
	maxPixels int
	maxEdge   int
}

// ViewBox reports the parsed document's intrinsic dimensions.
func (r *oksvgRenderer) ViewBox() (w, h float64) { return r.vbW, r.vbH }

// Metadata returns an independent document summary.
func (r *oksvgRenderer) Metadata() Metadata { return cloneMetadata(r.metadata) }

// Render rasterizes the whole icon into a bitmap fitted to maxW × maxH
// and clamped by the renderer's pixel / edge budget. It is exactly
// RenderRegion over the full 0, 0, 1, 1 viewBox rectangle.
func (r *oksvgRenderer) Render(maxW, maxH int) (image.Image, error) {
	return r.RenderRegion(maxW, maxH, 0, 0, 1, 1)
}

// RenderRegion rasterizes the sub-rectangle of the icon given in
// normalized [0, 1] viewBox coords into a bitmap fitted to maxW × maxH
// and clamped by the renderer's pixel / edge budget.
func (r *oksvgRenderer) RenderRegion(maxW, maxH int, nx, ny, nw, nh float64) (img image.Image, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.icon == nil {
		return nil, errors.New("svg renderer closed")
	}
	if math.IsNaN(nx) || math.IsNaN(ny) || math.IsNaN(nw) || math.IsNaN(nh) ||
		math.IsInf(nx, 0) || math.IsInf(ny, 0) || math.IsInf(nw, 0) || math.IsInf(nh, 0) {
		return nil, errors.New("invalid region coordinates: NaN or Inf")
	}
	if nw < 1e-6 {
		nw = 1e-6
	} else if nw > 1.0 {
		nw = 1.0
	}
	if nh < 1e-6 {
		nh = 1e-6
	} else if nh > 1.0 {
		nh = 1.0
	}
	if nx < -2.0 {
		nx = -2.0
	} else if nx > 2.0 {
		nx = 2.0
	}
	if ny < -2.0 {
		ny = -2.0
	} else if ny > 2.0 {
		ny = 2.0
	}
	// The region carries the document's aspect ratio (the viewport is a
	// square fraction of an aspect-correct bitmap), so it fits into the
	// budget exactly as a full render would.
	w, h := fitDims(r.vbW, r.vbH, maxW, maxH, r.maxEdge, r.maxPixels)

	defer func() {
		if rec := recover(); rec != nil {
			if berr, ok := rec.(error); ok && errors.Is(berr, errRasterSegmentBudget) {
				img, err = nil, berr
				return
			}
			img, err = nil, fmt.Errorf("svg rasterizer panic: %v", rec)
		}
	}()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	scanner := &boundedScanner{
		Scanner: rasterx.NewScannerGV(w, h, dst, dst.Bounds()),
		maxSegs: maxRasterSegments,
	}
	raster := rasterx.NewDasher(w, h, scanner)
	// Map the whole viewBox onto a (w/nw) × (h/nh) rect, shifted so the
	// requested sub-region's top-left lands on the bitmap origin;
	// rasterx clips everything outside 0..w / 0..h for free. Cap the
	// virtual target edge so extreme zoom fractions cannot overflow
	// rasterx's signed 26.6 fixed-point coordinates.
	fullW := float64(w) / nw
	fullH := float64(h) / nh
	if maxFull := max(fullW, fullH); maxFull > maxRegionVirtualEdge {
		scale := maxRegionVirtualEdge / maxFull
		fullW *= scale
		fullH *= scale
	}
	r.icon.SetTarget(-nx*fullW, -ny*fullH, fullW, fullH)
	r.icon.DrawTarget = dst
	defer func() { r.icon.DrawTarget = nil }()
	r.icon.Draw(raster, 1.0)
	return dst, nil
}

const (
	maxDashEntries       = 256
	maxDashValue         = 1e6
	minDashCyclePixels   = 0.5
	maxDashCyclesPerPath = 16384
	maxRasterSegments    = 1 << 20
	maxRegionVirtualEdge = 1 << 20
	maxPatternTileEdge   = 4096.0
)

var errRasterSegmentBudget = errors.New("svg rasterizer exceeded segment budget")

type boundedScanner struct {
	rasterx.Scanner
	segs    int
	maxSegs int
}

func (s *boundedScanner) Line(b fixed.Point26_6) {
	s.segs++
	if s.segs > s.maxSegs {
		panic(errRasterSegmentBudget)
	}
	s.Scanner.Line(b)
}

// sanitizeIcon normalizes stroke and dash parameters across all parsed paths
// (including compiled <pattern> tiles) so extreme dash offsets, sub-pixel dash
// cycles, or massive off-canvas dashed segments cannot stall rasterx.Dasher or
// overflow fixed.Int26_6.
func sanitizeIcon(icon *oksvg.SvgIcon, maxEdge int) {
	edge := maxEdge
	if edge <= 0 || edge > DefaultRenderEdge {
		edge = DefaultRenderEdge
	}
	w, h := fitDims(icon.ViewBox.W, icon.ViewBox.H, edge, edge, edge, 0)
	scaleX, scaleY := 1.0, 1.0
	if icon.ViewBox.W > 0 {
		scaleX = float64(w) / icon.ViewBox.W
	}
	if icon.ViewBox.H > 0 {
		scaleY = float64(h) / icon.ViewBox.H
	}
	baseScale := max(scaleX, scaleY)
	for i := range icon.SVGPaths {
		sanitizeSvgPath(&icon.SVGPaths[i], baseScale)
	}
	for _, pat := range icon.Patterns {
		if pat == nil {
			continue
		}
		patScale := 1.0
		if pat.ContentUnits == "objectBoundingBox" {
			patScale = maxPatternTileEdge
		} else if minDim := min(pat.Width, pat.Height); minDim > 0 && !math.IsNaN(minDim) && !math.IsInf(minDim, 0) {
			patScale = min(maxPatternTileEdge/minDim, maxPatternTileEdge)
		}
		for i := range pat.Paths {
			sanitizeSvgPath(&pat.Paths[i], patScale)
		}
	}
}

func sanitizeSvgPath(p *oksvg.SvgPath, scale float64) {
	if math.IsNaN(p.LineWidth) || p.LineWidth < 0 {
		p.LineWidth = 0
	} else if p.LineWidth > maxDashValue {
		p.LineWidth = maxDashValue
	}
	if math.IsNaN(p.MiterLimit) || p.MiterLimit < 0 {
		p.MiterLimit = 0
	} else if p.MiterLimit > maxDashValue {
		p.MiterLimit = maxDashValue
	}
	if len(p.Dash) == 0 {
		p.DashOffset = 0
		return
	}
	n := min(len(p.Dash), maxDashEntries)
	clean := make([]float64, n)
	var sum float64
	for i := 0; i < n; i++ {
		v := p.Dash[i]
		if math.IsNaN(v) || v <= 0 {
			continue
		}
		if v > maxDashValue {
			v = maxDashValue
		}
		fv := fixed.Int26_6(v * 64)
		if fv <= 0 {
			continue
		}
		qv := float64(fv) / 64.0
		clean[i] = qv
		sum += qv
	}
	if sum < minDashCyclePixels {
		p.Dash = nil
		p.DashOffset = 0
		return
	}
	devLen := approxPathChordLength(p.Path) * max(scale, 1e-6)
	if math.IsNaN(devLen) || math.IsInf(devLen, 0) || devLen/sum > maxDashCyclesPerPath {
		p.Dash = nil
		p.DashOffset = 0
		return
	}
	p.Dash = clean
	period := 2 * sum
	if math.IsNaN(p.DashOffset) || math.IsInf(p.DashOffset, 0) {
		p.DashOffset = 0
	} else {
		off := math.Mod(p.DashOffset, period)
		if off < 0 {
			off += period
		}
		p.DashOffset = off
	}
}

// approxPathChordLength returns an upper-bound control-polygon length of p in
// user units so sanitizeSvgPath can detect million-dash segments before draw.
func approxPathChordLength(p rasterx.Path) float64 {
	pt := func(i int) (float64, float64) { return float64(p[i]) / 64.0, float64(p[i+1]) / 64.0 }
	var total, curX, curY, startX, startY float64
	for i := 0; i < len(p); {
		switch rasterx.PathCommand(p[i]) {
		case rasterx.PathMoveTo:
			if i+2 >= len(p) {
				return total
			}
			curX, curY = pt(i + 1)
			startX, startY = curX, curY
			i += 3
		case rasterx.PathLineTo:
			if i+2 >= len(p) {
				return total
			}
			nx, ny := pt(i + 1)
			total += math.Hypot(nx-curX, ny-curY)
			curX, curY = nx, ny
			i += 3
		case rasterx.PathQuadTo:
			if i+4 >= len(p) {
				return total
			}
			cx, cy := pt(i + 1)
			ex, ey := pt(i + 3)
			total += math.Hypot(cx-curX, cy-curY) + math.Hypot(ex-cx, ey-cy)
			curX, curY = ex, ey
			i += 5
		case rasterx.PathCubicTo:
			if i+6 >= len(p) {
				return total
			}
			c1x, c1y := pt(i + 1)
			c2x, c2y := pt(i + 3)
			ex, ey := pt(i + 5)
			total += math.Hypot(c1x-curX, c1y-curY) + math.Hypot(c2x-c1x, c2y-c1y) + math.Hypot(ex-c2x, ey-c2y)
			curX, curY = ex, ey
			i += 7
		case rasterx.PathClose:
			total += math.Hypot(startX-curX, startY-curY)
			curX, curY = startX, startY
			i++
		default:
			return total
		}
	}
	return total
}

// Close drops the parsed icon so subsequent Render calls fail cleanly.
func (r *oksvgRenderer) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.icon = nil
	return nil
}

// fitDims projects an SVG of intrinsic size (vbW × vbH) onto the
// largest integer pixel rectangle that (a) preserves the aspect ratio,
// (b) fits inside maxW × maxH, (c) keeps either edge ≤ maxEdge, and
// (d) keeps the total pixel count ≤ maxPixels. maxEdge / maxPixels ≤ 0
// disable that clamp. The result is always at least 1 × 1.
func fitDims(vbW, vbH float64, maxW, maxH, maxEdge, maxPixels int) (int, int) {
	if math.IsNaN(vbW) || math.IsNaN(vbH) || math.IsInf(vbW, 0) || math.IsInf(vbH, 0) || vbW <= 0 || vbH <= 0 {
		vbW, vbH = 300, 150
	}
	if maxW < 1 {
		maxW = 1
	}
	if maxH < 1 {
		maxH = 1
	}
	aspect := vbW / vbH
	w := float64(maxW)
	h := w / aspect
	if h > float64(maxH) {
		h = float64(maxH)
		w = h * aspect
	}
	if maxEdge > 0 {
		if w > float64(maxEdge) {
			w, h = float64(maxEdge), float64(maxEdge)/aspect
		}
		if h > float64(maxEdge) {
			w, h = float64(maxEdge)*aspect, float64(maxEdge)
		}
	}
	if maxPixels > 0 && w*h > float64(maxPixels) {
		scale := math.Sqrt(float64(maxPixels) / (w * h))
		w *= scale
		h *= scale
	}
	iw, ih := int(w+0.5), int(h+0.5)
	if iw < 1 {
		iw = 1
	}
	if ih < 1 {
		ih = 1
	}
	// Rounding and the minimum one-pixel edge must not exceed the budget.
	if maxPixels > 0 && iw > maxPixels/ih {
		if iw >= ih {
			ih = min(ih, maxPixels)
			iw = max(1, maxPixels/ih)
		} else {
			iw = min(iw, maxPixels)
			ih = max(1, maxPixels/iw)
		}
	}
	return iw, ih
}
