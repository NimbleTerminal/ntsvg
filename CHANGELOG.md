# CHANGELOG

## v0.8.0 (2027-01-01)

 * Require Go 1.27. TinyGo builds use it too, with an Ultraviolet fork that TinyGo 0.45.0 can compile.
 * Upgrade `nimbleterminal.dev/ntmediabox` to v0.8.0, `nimbleterminal.dev/ntpicture` to v0.4.0, `github.com/NimbleMarkets/oksvg` to v0.1.7, Bubble Tea to v2.4.2, and Lip Gloss to v2.1.2, and the demos to `nimbleterminal.dev/booba` v0.16.1.

## v0.7.0 (2026-12-15)

 * Add optional TinyGo 0.45.0+ WebAssembly tasks and CI checks (`task test-tinygo`, `task build-wasm-site-tinygo`, `task check-tinygo`) covering `js/wasm` and `wasip1` tests and all five browser demos, pin `nimbleterminal.dev/ntconfine/pkg/confine` with TinyGo `js/wasm` support, and fix unspecified Go evaluation order when mutating a model alongside a value `Update` return.
 * Expand fuzz coverage from five to ten targets across `.` and `./stage`, adding `FuzzSanitizeForTerminal`, `FuzzViewportCrop`, `FuzzRasterizeAndWorker`, `FuzzStageXML`, and `FuzzChartXML` in `task fuzz` and GitHub CI.
 * Bound `oksvg`/`rasterx` stroke and zoom amplification: normalize `stroke-dashoffset` modulo dash period, drop sub-pixel or million-cycle dashes, clear dashes on `<pattern>` tile paths that rasterize outside the main scanner budget, cap `RenderRegion` virtual target edges against 26.6 fixed-point overflow, and bound total `rasterx` scanner segments per render.
 * Harden `nimbleterminal.dev/ntsvg/stage` and `stage.Chart` to clamp non-finite dimensions and numbers, enforce XML 1.0 §2.2 rune validity, filter non-finite series values, avoid `float64` span overflow, and prevent `int64` wraparound when rounding large axis labels.
 * Fix `viewportCropRect` on empty source bounds and clamp pan coordinates in `float64` before integer conversion so extreme pan values stay inside negative-origin bounds.
 * Upgrade `nimbleterminal.dev/booba` to v0.14.0, `nimbleterminal.dev/ntpicture` to v0.3.1, `nimbleterminal.dev/ntmediabox` to v0.3.0, and Charm v2 / `golang.org/x` dependencies, removing the `wasm.work` Bubble Tea `replace` workspace.

## v0.6.0 (2026-11-04)

 * Add five fuzz targets for worker metadata, SVG metadata round trips, dimension parsing, raster budgets, and root viewport normalization. Run bounded mutation campaigns in `task ci` and GitHub CI, with configurable durations through `task fuzz`.
 * Add opt-in SVG parsing and rasterization in an OS-confined `ntmediabox` worker through `WorkerRendererFactory`, `WorkerConfig`, `ServeWorker`, and `ServeWorkerWithFactory`.
 * Add `Metadata` and the optional `MetadataProvider` renderer interface. Built-in renderers supply InfoMode summaries; workers return bounded, versioned metadata without host XML parsing or host fallback on worker failure. Existing custom renderers retain host metadata scanning.
 * Add the `ntsvg-worker` example to `task build-examples` and document host/worker limits, platform setup, lifecycle, and the requirement to build host and worker from the same release.
 * Preserve usable renderers and partial metadata on SVG parse errors, including bounded diagnostics across the worker protocol. Compact oversized metadata strings and histograms while rejecting invalid worker replies.
 * Use one finite viewBox for metadata, raster fitting, and drawing. Preserve valid dimensions when origins are non-finite, support exponent notation in root dimensions, and normalize the viewport before parsing percentage geometry.
 * Enforce pixel budgets after rounding and return recoverable errors for oversized worker images. Allow `Close` to interrupt blocked rendering immediately.
 * Upgrade `nimbleterminal.dev/ntpicture` to v0.1.5, pin `nimbleterminal.dev/ntmediabox` v0.1.0 and `nimbleterminal.dev/ntconfine` v0.1.1, and remove sibling-checkout dependency replacements.
 * Migrate browser demos and the asset tool to `nimbleterminal.dev/booba` v0.12.1, including validation and cleanup of its `ntwebterm/` browser assets.

## v0.5.5 (2026-10-30)

 * Upgrade `github.com/NimbleMarkets/oksvg` to v0.1.5, `nimbleterminal.dev/ntpicture` to v0.1.4, and `github.com/xo/terminfo` to v1.3.0.
 * Update the browser Bubble Tea fork to the latest `nm-wasm` commit (`536722b0bdb6`).
 * Add `task ci` to run native and WASM tests, vet, builds, and browser demo smoke tests.

## v0.5.4 (2026-10-28)

 * Add `DefaultRendererFactoryWithImages` for host-supplied decoded SVG image resources, without implicit network, file, or data URL loading.
 * Pin `github.com/NimbleMarkets/oksvg` to `v0.1.4-0.20261028204714-7ff6358034d2`.
 * Upgrade `nimbleterminal.dev/ntpicture` to v0.1.3.
 * Upgrade the browser demo's `go-booba` and `booba-assets` tool to v0.10.7 (examples module only).

## v0.5.3 (2026-10-28)

 * Upgrade `github.com/NimbleMarkets/oksvg` to v0.1.3.
 * Pin `github.com/srwiley/rasterx` to the `github.com/neomantra/rasterx` v0.1.0 fork via `replace` in the library and examples modules.
 * Upgrade `nimbleterminal.dev/ntpicture` to v0.1.2 and `charm.land/bubbletea/v2` to v2.1.1.
 * Upgrade the browser demo's `go-booba` and `booba-assets` tool to v0.10.5 (examples module only).
 * Update transitive dependencies, including `ultraviolet` and `golang.org/x/net`.

## v0.5.2 (2026-10-19)

 * Upgrade `nimbleterminal.dev/ntpicture` to v0.1.1.
 * Upgrade the browser demo's `go-booba` to v0.10.3 (examples module only).

## v0.5.1 (2026-10-18)

 * Upgrade `github.com/NimbleMarkets/oksvg` to v0.1.2, adding SVG marker rendering (including Mermaid arrowheads) and percentage-sized backgrounds.
 * Add a native and browser Mermaid diagram gallery (`task run-mermaid`) with five diagram types, five themes, zoom, pan, and Raster/Info modes.
 * Generate SVG with upstream `go-mermaid` v0.1.6 and pass it directly to ntsvg for rasterization, including zoomed viewports; keep the dependency in the examples module.
 * Include the Mermaid demo in the browser gallery, CI, and Pages builds, with rendering coverage across all diagrams/themes and browser interaction smoke tests.

## v0.5.0 (2026-10-17)

 * **Breaking:** rename module from `github.com/NimbleMarkets/ntcharts-svg` to `nimbleterminal.dev/ntsvg` (`package ntsvg` at the module root).
 * **Breaking:** extract the immediate-mode vector `Canvas` into `nimbleterminal.dev/ntsvg/stage` (`stage.Stage`, `stage.New`, `Chart.BarStage`, `Chart.LineStage`), keeping `stage` stdlib-only and pairing with `ntsvg.Model.ShowStage`, `ntsvg.RasterizeStage`, and `ntsvg.WriteStagePNG`.
 * Migrate terminal picture rendering from `github.com/NimbleMarkets/ntcharts/v2/picture` to `nimbleterminal.dev/ntpicture` `v0.1.0`.
 * Isolate `go-booba` and browser asset tools in `examples/go.mod` so library consumers only pull core dependencies.
 * Expose `ntpicture.Picture` configuration and lifecycle controls on `Config` and `Model` (`RenderAuto`, `AutoRenderMode`, `Crop`, `Viewport`, `Stop`, `Keep`, `KeepOnMainScreen`, `Dispose`, `Session`, `TerminalState`, `SetTerminal`, `SetCellSize`, `CellPixelSize`, `SetKittyCapability`, `Resolution`, `SetResolution`, `MaxRasterPixels`, `SetMaxRasterPixels`, `Background`, `SetBackground`, `Visible`, `SetVisible`, `Size`, `RasterGeometry`, and `PictureStatus`).
 * Add `gallery`, `stage`, and `charts` demos alongside `svgview`, `InfoMode` overlay over rasterized SVGs, and flicker-free document transitions.

## v0.4.0 (2026-10-14)

 * Move the browser Bubble Tea `replace` directive out of `go.mod` into `wasm.work` so native consumers use upstream `charm.land/bubbletea/v2` v2.1.0.
 * Upgrade `ntcharts/v2` to v2.8.0, `go-booba` to v0.9.2, and `charm.land/bubbletea/v2` to v2.1.0 (plus transitive dependencies).

## v0.3.0 (2026-09-28)

 * Default the demo to Kitty graphics once support is detected, preserving manual `g` toggles and glyph fallback.
 * Upgrade ntcharts to v2.4.0, gaining faster Kitty PNG encoding and opt-in RGBA/shared-memory transport.
 * Upgrade the WASM demo to booba v0.7.0 and the matching Bubble Tea fork; use shared-memory RGBA frames in the browser with direct PNG fallback.
 * Release picture transport resources in `Model.Close`, including caller-supplied images without an SVG renderer.
 * Require Go 1.26.8 or newer.

## v0.2.2 (2026-05-28)

 * feat: Add Fit and Anchor properties

## v0.2.1 (2026-05-25)

 * Improve error handling with more leniency to allow rasterizing of somewhat malformed SVG
 * Switch to `github.com/NimbleMarkets/oksvg` fork for Pattern, Text, Emoji, and Image support.

## v0.2.0 (2026-05-24)

 * Add Patterns and Text with `replace` to NimbleMarkets fork of `srwiley/oksvg`
 * Input hardening

## v0.1.2 (2026-05-19)

 * Add `Image()` getter to extract the rendered SVG image.  Handy for caching.
 * Implement `Renderer.RenderRegion` for vector-sharp zoom
 * Reduce `DefaultRenderEdge` to `1024` to optimize rasterization performance

## v0.1.1 (2026-05-17)

 * Add [GitHub pages demo](https://nimblemarkets.github.io/ntcharts-svg/) using [`booba`](https://github.com/NimbleMarkets/go-booba)

## v0.1.0 (2026-05-17)

  * Initial release
  * `svg.Model` Bubble Tea widget with RasterMode and InfoMode
  * Pure-Go SVG rasterization via `oksvg`/`rasterx` (works on native, WASM, WASI)
  * Zoom / pan viewport for inspecting rasterized pixels
  * Immediate-mode `Canvas` SVG generator with bar / line `Chart` helpers
  * `Config.Limits` resource caps for untrusted documents
