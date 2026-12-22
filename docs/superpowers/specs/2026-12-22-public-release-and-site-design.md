# Public release + GitHub Pages site

Make longbox-reader downloadable by others: public repo, GPL-3.0, tagged
GitHub Releases built by Actions, and a MkDocs Material site on GitHub Pages.

## Decisions

- **Repo goes public** (`kbuffington/yac-longbox-reader`), after an audit.
- **License: GPL-3.0.** Open source, no closed-source derivatives; matches YACReader.
- **Releases: GitHub Actions on tag push.** No local release script.
- **Site: MkDocs Material**, source in `site/`, deployed by Actions. Landing + user guide.
- Out of scope: code signing, auto-update, installer, macOS/Linux builds,
  Windows version resource, in-app About/version display.

## 1. Pre-public prep

1. **Audit** full git history (not just HEAD) for secrets (tokens, keys,
   `.env`, credentials), personal paths, personal data. Report findings to
   the user; no history rewrite without explicit approval.
2. **Tidy tree**: user decides fate of `todo.md`, `brainstorm-start.sh`,
   `brainstorm-stop.sh`, `gen-icon.exe` (root binary). `.gitignore` covers
   `bin/`, `scratch/`, `*.exe` build output, `site/` build dir (`site/site/`
   or configured `site_dir`).
3. **License**: `LICENSE` (full GPL-3.0 text); README license section;
   `THIRD_PARTY_LICENSES` generated from the module graph (e.g.
   `go-licenses report`/`save`, or a script) covering Fyne, go-pdfium,
   PDFium (WASM build embedded in the exe), rardecode, sevenzip, zenity,
   modernc sqlite, wazero, and transitive deps. Shipped in the release zip.
4. **Flip visibility** only after the audit is clean: user does it, or
   `gh repo edit --visibility public --accept-visibility-change-consequences`
   on explicit confirmation.

## 2. Release pipeline

- `.github/workflows/release.yml`, trigger `push: tags: ['v*']`, runner
  `windows-latest`.
- Steps: checkout; `actions/setup-go` with `go-version-file: go.mod`;
  run `scripts\verify.ps1`; run `scripts\build-gui.ps1 -Release`.
- **Script change**: `verify.ps1`, `test.ps1`, `build-gui.ps1` hard-code
  MinGW at `C:\ProgramData\mingw64\mingw64\bin`. Add an env override
  (e.g. `LONGBOX_MINGW_BIN`); default unchanged. CI points it at the
  runner's preinstalled MinGW (verify actual path on the runner image).
- **Version**: tag name (e.g. `v0.1.0`) injected via `-ldflags -X` into a
  `main.version` var (build-gui.ps1 gains a `-Version` param); used only in
  the artifact name for now.
- **Package**: `longbox-reader-<tag>-windows-x64.zip` containing
  `longbox-reader.exe`, `LICENSE`, `THIRD_PARTY_LICENSES`, `README.txt`
  (requirements, SmartScreen note, site link).
- **Publish**: `gh release create <tag> <zip> --generate-notes`; tags with
  a `-` suffix (`v0.2.0-beta`) get `--prerelease`. Needs
  `permissions: contents: write`.
- Site's download button targets `releases/latest` (skips pre-releases,
  so it 404s until the first non-pre-release tag exists).

## 3. Website

- `site/mkdocs.yml` + `site/docs/*.md`; `site/overrides/home.html` for the
  custom landing template.
- `.github/workflows/pages.yml`: on push to `master` touching `site/**`
  (+ `workflow_dispatch`); setup-python, `pip install mkdocs-material`
  (pinned), `mkdocs build`, `actions/upload-pages-artifact`,
  `actions/deploy-pages`. Pages source set to "GitHub Actions".
- URL: `https://kbuffington.github.io/yac-longbox-reader/`.
- `docs/` (internal specs/plans) is never published.

### Pages

- **Home**: icon, one-line pitch, "Download for Windows" button
  (`releases/latest`), hero screenshot, feature grid (from README),
  requirements, guide links.
- **Getting started**: install YACReaderLibrary + scan comics; download +
  unzip; SmartScreen ("More info -> Run anyway"); first launch + library
  pick; optional "Open with" default for .cbz/.cbr/.pdf.
- **Library**: browsing, filter/sort, bookmarks, multiple libraries,
  unindexed comics, folder backdrop, manga indicator, settings.
- **Reader**: single/spread/continuous, fit modes, manga mode, border
  cropping, continue to next issue, progress sync with YACReaderLibrary.
- **Keyboard shortcuts**: table derived from the actual key handlers
  (`internal/library` typedKey, `internal/reader`), not from memory.
- **FAQ / troubleshooting**: SmartScreen, library busy/locked during a
  YACReaderLibrary rescan, memory use (speed-over-memory philosophy),
  supported formats (.cbz/.cbr/.cb7/.cbt/.pdf).

### Look

- Material theme, dark default with light toggle, primary color app red
  `#be0e14`, app icon as logo + favicon.

### Screenshots

- 3-5 shots (library grid, reader, spread, manga indicator) via
  `scripts\debug\*.ps1`, from the **X-Men library only** (family-friendly;
  placeholder, to be replaced soon). Stored in `site/docs/assets/`.

## 4. README

Trim to pitch + features + download/site links + build-from-source
(developer section stays) + license.

## Verification

- `mkdocs build --strict` passes locally/CI (no broken links).
- Release workflow proven with a pre-release tag (e.g. `v0.1.0-rc1`):
  zip downloads, exe runs on a clean-ish machine, SmartScreen text matches docs.
- Pages URL loads; download button resolves to the latest release.
