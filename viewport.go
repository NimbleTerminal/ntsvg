// viewport.go: zoom + pan plumbing for RasterMode.
//
// The viewport is described in normalized [0, 1] source-image coords:
// (panX, panY) is the top-left corner of the visible rectangle and
// (1/2^zoom) is its width and height in normalized units. Storing pan
// as a fraction (rather than pixels) lets the viewport survive a
// re-render at a different render-edge or cell-rect size.

package ntsvg

import (
	"image"
	"image/draw"
	"math"

	tea "charm.land/bubbletea/v2"
)

const (
	// zoomMax bounds the magnification. 6 means a 64× zoom — at the
	// default 2000 px render edge that crops the source to a ~31 px
	// square, scaled back up to the cell rect with maximum chunkiness,
	// which is exactly the "inspect the rasterized pixels" affordance.
	zoomMax = 6

	// panStep is the fraction of a viewport that one PanLeft/Right/Up/Down
	// press travels. 0.25 means four presses traverse the full visible
	// area — fine for inspection without feeling sluggish.
	panStep = 0.25
)

// subImager is the SubImage signature implemented by concrete image
// types in image/. *image.RGBA (our rasterizer's output) and friends
// all satisfy it. Host-supplied images via SetImage that don't fall
// through to the draw.Draw path in cropToViewport.
type subImager interface {
	SubImage(r image.Rectangle) image.Image
}

// viewportSize returns the normalized [0, 1] side length of the current
// visible rectangle in source-image coords.
func (m Model) viewportSize() float64 {
	z := m.zoom
	if z < 0 {
		z = 0
	}
	if z > 30 {
		z = 30
	}
	return 1.0 / float64(uint(1)<<uint(z))
}

// viewportCenter returns the current viewport's center in normalized
// [0, 1] source-image coords.
func (m Model) viewportCenter() (cx, cy float64) {
	vp := m.viewportSize()
	return m.panX + vp/2, m.panY + vp/2
}

// recenterTo positions the viewport so its center sits at (cx, cy),
// clamping so the viewport stays inside [0, 1] on both axes. Called by
// ZoomIn / ZoomOut to keep what the user is looking at fixed across
// zoom transitions.
func (m *Model) recenterTo(cx, cy float64) {
	vp := m.viewportSize()
	m.panX = cx - vp/2
	m.panY = cy - vp/2
	m.clampPan()
}

// clampPan keeps the viewport rectangle inside [0, 1] × [0, 1]. Called
// after every mutation of zoom or pan.
func (m *Model) clampPan() {
	if math.IsNaN(m.panX) || math.IsInf(m.panX, 0) {
		m.panX = 0
	}
	if math.IsNaN(m.panY) || math.IsInf(m.panY, 0) {
		m.panY = 0
	}
	vp := m.viewportSize()
	if m.panX < 0 {
		m.panX = 0
	}
	if m.panY < 0 {
		m.panY = 0
	}
	if m.panX+vp > 1 {
		m.panX = 1 - vp
	}
	if m.panY+vp > 1 {
		m.panY = 1 - vp
	}
	// At zoom <= 0 the viewport is the whole image; force pan to origin.
	if m.zoom <= 0 {
		m.panX, m.panY = 0, 0
	}
}

// pan applies a (dx, dy) step where each unit is one panStep in
// viewport-size units. Direction sign follows screen convention:
// dx > 0 pans right, dy > 0 pans down.
func (m *Model) pan(dx, dy float64) tea.Cmd {
	if m.sourceImage == nil || m.zoom <= 0 {
		return nil
	}
	step := panStep * m.viewportSize()
	m.panX += dx * step
	m.panY += dy * step
	m.clampPan()
	return m.applyViewport()
}

// applyViewport presents the current viewport (zoom, panX, panY).
//
// With a document Renderer attached it re-rasterizes the viewport
// sub-rectangle for vector-sharp zoom — except at zoom 0, where the
// region is the whole document and the full-document bitmap already in
// hand is reused as-is. With no Renderer (a host bitmap installed via
// SetImage) it falls back to cropping the pixels it has via picture.Picture's
// native source-pixel Crop rectangle.
func (m *Model) applyViewport() tea.Cmd {
	m.ensurePicture()
	if m.cur != nil {
		if m.zoom <= 0 {
			if m.sourceImage == nil {
				return m.pic.ResetCrop()
			}
			return m.presentImageCropped(m.sourceImage, image.Rectangle{}, m.sourceImmutable)
		}
		return tea.Batch(m.pic.ResetCrop(), m.renderRegionCmd())
	}
	if m.sourceImage == nil {
		m.sourceImagePresented = false
		return m.presentImageCropped(nil, image.Rectangle{}, true)
	}
	crop := viewportCropRect(m.sourceImage, m.zoom, m.panX, m.panY)
	if !m.sourceImagePresented {
		m.sourceImagePresented = true
		return m.presentImageCropped(m.sourceImage, crop, m.sourceImmutable)
	}
	return m.pic.SetCrop(crop)
}

// viewportCropRect returns the source-pixel rectangle described by
// (zoom, panX, panY) in normalized source-image coords. At zoom 0 (or on an
// empty source image) it returns an empty rectangle.
func viewportCropRect(src image.Image, zoom int, panX, panY float64) image.Rectangle {
	if src == nil || zoom <= 0 {
		return image.Rectangle{}
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if b.Empty() || w <= 0 || h <= 0 {
		return image.Rectangle{}
	}
	if zoom > 30 {
		zoom = 30
	}
	vp := 1.0 / float64(uint(1)<<uint(zoom))
	maxPan := 1.0 - vp
	if math.IsNaN(panX) || math.IsInf(panX, 0) || panX < 0 {
		panX = 0
	} else if panX > maxPan {
		panX = maxPan
	}
	if math.IsNaN(panY) || math.IsInf(panY, 0) || panY < 0 {
		panY = 0
	} else if panY > maxPan {
		panY = maxPan
	}
	rectW := int(vp*float64(w) + 0.5)
	rectH := int(vp*float64(h) + 0.5)
	if rectW < 1 {
		rectW = 1
	} else if rectW > w {
		rectW = w
	}
	if rectH < 1 {
		rectH = 1
	} else if rectH > h {
		rectH = h
	}
	dx := int(panX*float64(w) + 0.5)
	if dx < 0 {
		dx = 0
	} else if dx > w-rectW {
		dx = w - rectW
	}
	dy := int(panY*float64(h) + 0.5)
	if dy < 0 {
		dy = 0
	} else if dy > h-rectH {
		dy = h - rectH
	}
	x0 := b.Min.X + dx
	y0 := b.Min.Y + dy
	return image.Rect(x0, y0, x0+rectW, y0+rectH)
}

// cropToViewport returns the sub-image described by (zoom, panX, panY)
// in normalized source-image coords. At zoom 0 it returns src unchanged.
func cropToViewport(src image.Image, zoom int, panX, panY float64) image.Image {
	cropRect := viewportCropRect(src, zoom, panX, panY)
	if cropRect.Empty() {
		return src
	}
	if si, ok := src.(subImager); ok {
		return si.SubImage(cropRect)
	}
	out := image.NewRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
	draw.Draw(out, out.Bounds(), src, cropRect.Min, draw.Src)
	return out
}
