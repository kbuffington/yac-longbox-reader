# Reader continuous width

Top-bar width dropdown for Continuous scrolling: **50% width** (default), **66% width**, **Full width** -- page width as a share of window width. Replaces the old `min(window width, window height)` cap outright (no height cap).

## Design

- `ContinuousWidth` in `internal/reader/continuous_layout.go` (`ContinuousWidthHalf` = 0, `TwoThirds`, `Full`); `continuousPageWidth(w, cw)` = `w * fraction`. `continuousWidthFactor` is removed.
- Persisted as `config.ReaderContinuousWidth` (int, `omitempty`; 0 = 50%), wired via `Options.ContinuousWidth`/`OnContinuousWidthChanged` like `FitMode`.
- `topBar.widthDropdown` shares the fit dropdown's slot: `topBar.SetContinuous(bool)` shows the width dropdown in Continuous and the fit dropdown otherwise (replaces `SetFitVisible`). Icons: horizontal double arrows of 50%/66%/100% length, same style as the fit icons.
- `continuousArea.SetWidth(cw)` reflows through `reanchor` (top page keeps its position). `View.setContinuousWidth` reports, reflows, pushes the new display cap (`displayCapFor` uses the chosen width), and `Reload`s so pages refetch at the new cap.

## Testing

- `continuousPageWidth` per setting.
- `continuousArea.SetWidth` changes page width and keeps the top page.
- View: dropdown choice reports, updates cap, reflows; dropdown visibility swaps with page mode.
