# Public Release + GitHub Pages Site Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make longbox-reader downloadable by others: GPL-3.0 public repo, tag-triggered GitHub Releases, and a MkDocs Material site on GitHub Pages.

**Architecture:** Release builds reuse the existing `scripts\*.ps1` (with a MinGW path override so they run on a GitHub `windows-latest` runner); a new `scripts\package-release.ps1` assembles the zip. The site lives in `site/` (never `docs/`, which holds internal specs) and is built by `mkdocs build --strict` in a Pages workflow.

**Tech Stack:** PowerShell 5.1 scripts, GitHub Actions, `gh` CLI, `github.com/google/go-licenses` v1.6.0, MkDocs Material 9.6.14 (Python).

**Spec:** `docs/superpowers/specs/2026-12-22-public-release-and-site-design.md`

**House rules (from CLAUDE.md / user memory):** run builds/tests via `scripts\*.ps1`, never bare `go` commands; temp output goes in `scratch\`; never `git commit` without the user's explicit OK in that turn; work on `master`, no worktrees; keep comments terse.

---

## File map

| File | Status | Responsibility |
|---|---|---|
| `LICENSE` | create | GPL-3.0 full text |
| `.gitignore` | modify | allow site screenshots; ignore MkDocs build dir |
| `scripts\verify.ps1`, `scripts\test.ps1`, `scripts\build-gui.ps1` | modify | `LONGBOX_MINGW_BIN` override |
| `scripts\build-gui.ps1` | modify | `-Version` param -> `-X main.version` |
| `cmd\longbox-reader\main.go` | modify | `var version = "dev"` |
| `scripts\gen-licenses.ps1` | create | writes `THIRD_PARTY_LICENSES` |
| `packaging\README.txt` | create | end-user readme shipped in the zip |
| `packaging\pdfium-notice.txt` | create (if needed) | PDFium notices go-licenses can't see |
| `scripts\package-release.ps1` | create | build + zip `longbox-reader-<ver>-windows-x64.zip` |
| `.github\workflows\release.yml` | create | tag -> verify, package, `gh release create` |
| `site\requirements.txt` | create | pinned MkDocs Material |
| `site\mkdocs.yml` | create | site config, nav, theme |
| `site\overrides\home.html` | create | custom landing template |
| `site\docs\index.md` | create | landing page (uses home.html) |
| `site\docs\getting-started.md`, `library.md`, `reader.md`, `shortcuts.md`, `faq.md` | create | guide |
| `site\docs\assets\` | create | icon, screenshots, `extra.css` |
| `scripts\build-site.ps1` | create | local `mkdocs build --strict` / `serve` |
| `.github\workflows\pages.yml` | create | build + deploy site |
| `README.md` | modify | trim; links to site/releases; license |

---

### Task 1: Pre-public audit (report only)

**Files:** none modified. Output: `scratch\audit\*.txt` + a summary to the user.

- [ ] **Step 1: Dump candidate secrets across all history**

```bash
mkdir -p scratch/audit
git log --all -p --no-color | grep -nEi "(api[_-]?key|secret|token|passw(or)?d|BEGIN (RSA|OPENSSH|EC) PRIVATE|ghp_[A-Za-z0-9]{20,}|github_pat_|AKIA[0-9A-Z]{16}|xox[bp]-)" > scratch/audit/secrets.txt; wc -l scratch/audit/secrets.txt
```

- [ ] **Step 2: Files ever committed (incl. deleted) that look sensitive**

```bash
git log --all --pretty=format: --name-only --diff-filter=A | sort -u > scratch/audit/all-files.txt
grep -Ei "\.env|credential|secret|\.pem$|\.key$|\.db$|\.ydb$|config\.json$|settings\.local" scratch/audit/all-files.txt
```

- [ ] **Step 3: Personal paths / data in current tree and history**

```bash
git grep -nIE "F:\\\\Comics|C:\\\\Users\\\\[A-Za-z]+|@gmail\.com" $(git rev-list --all) -- . ':!go.sum' | cut -c1-200 | sort -u > scratch/audit/personal.txt; wc -l scratch/audit/personal.txt
git log --all --format='%an <%ae>' | sort -u
```

- [ ] **Step 4: Review hits manually**

Read each file in `scratch\audit\`. Classify every hit: false positive (e.g. the word "token" in parser code), harmless (author email in commit metadata is normal on GitHub), or **sensitive**. Also note adult-content folder names (e.g. from this library) appearing in code, tests, or docs.

- [ ] **Step 5: Report to user and stop**

Summarize: counts, every sensitive item with commit + path. **Do not rewrite history.** User decides (accept / `git filter-repo` / abort going public). Continue to Task 2 only after their answer.

---

### Task 2: Tidy tree + .gitignore

**Files:** Modify `.gitignore`; possibly `todo.md`.

Already true: `gen-icon.exe`, `brainstorm-*.sh`, `bin/`, `scratch/` are ignored/untracked. `todo.md` is tracked.

- [ ] **Step 1: Ask the user about `todo.md`** — keep public, delete, or untrack (`git rm --cached` + ignore). Apply the answer.

- [ ] **Step 2: Edit `.gitignore`** — append:

```gitignore
!site/docs/assets/**
/site/site/
```

(`*.png` is ignored globally; site screenshots/icons must be tracked. `/site/site/` is MkDocs' default output dir.)

- [ ] **Step 3: Verify**

```bash
git check-ignore -v site/docs/assets/x.png || echo "not ignored (good)"
git check-ignore -v site/site/index.html
```

Expected: first prints `not ignored (good)`; second prints the `/site/site/` rule.

- [ ] **Step 4: Commit** (after user OK) — `git add .gitignore [todo.md]` / `git commit -m "Prep tree for public repo"`.

---

### Task 3: GPL-3.0 license

**Files:** Create `LICENSE`; modify `README.md` (append section).

- [ ] **Step 1: Fetch canonical text**

```bash
curl -fsSL https://www.gnu.org/licenses/gpl-3.0.txt -o LICENSE && head -3 LICENSE
```

Expected first line: `                    GNU GENERAL PUBLIC LICENSE`.

- [ ] **Step 2: Append to `README.md`**

```markdown
## License

Longbox Reader is free software, licensed under the [GNU General Public License v3.0](LICENSE). Third-party components and their licenses are listed in `THIRD_PARTY_LICENSES` in each release download.
```

- [ ] **Step 3: Commit** (after user OK) — `git add LICENSE README.md` / `git commit -m "License under GPL-3.0"`.

---

### Task 4: MinGW path override in scripts

**Files:** Modify `scripts\verify.ps1`, `scripts\test.ps1`, `scripts\build-gui.ps1` (each has the line `$env:PATH = "C:\ProgramData\mingw64\mingw64\bin;$env:PATH"`).

- [ ] **Step 1: Replace that line in all three files with**

```powershell
# LONGBOX_MINGW_BIN overrides the MinGW location (CI runners differ).
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
```

- [ ] **Step 2: Verify default path still works**

Run: `.\scripts\verify.ps1`
Expected: `All checks passed`.

- [ ] **Step 3: Verify override is honored** (bogus dir -> cgo build must fail)

```powershell
$env:LONGBOX_MINGW_BIN = "C:\nope"; $env:PATH = ($env:PATH -split ';' | ? { $_ -notlike '*mingw*' }) -join ';'; .\scripts\build-gui.ps1; Remove-Item Env:\LONGBOX_MINGW_BIN
```

Expected: `Build failed` (gcc not found). Run in a fresh PowerShell so the PATH edit doesn't stick.

- [ ] **Step 4: Update CLAUDE.md** — in the "Race detector" paragraph, after the MinGW path sentence add: "Override with `LONGBOX_MINGW_BIN` (CI does)."

- [ ] **Step 5: Commit** (after user OK) — `git commit -am "Scripts: LONGBOX_MINGW_BIN override for MinGW path"`.

---

### Task 5: Version injection

**Files:** Modify `cmd\longbox-reader\main.go`, `scripts\build-gui.ps1`.

- [ ] **Step 1: Add to `main.go`** (package level, near other top-level vars):

```go
// version is set by scripts\build-gui.ps1 -Version (release builds).
var version = "dev"
```

- [ ] **Step 2: `build-gui.ps1`** — add `[string]$Version = ""` to `param(...)`; build ldflags once and use them for both branches:

```powershell
$ldflags = @()
if ($Release) { $ldflags += "-H=windowsgui" }
if ($Version) { $ldflags += "-X main.version=$Version" }
go build -ldflags ($ldflags -join ' ') -o bin\longbox-reader.exe .\cmd\longbox-reader
```

(replaces the existing `if ($Release) { go build -ldflags "-H=windowsgui" ... } else { go build ... }` block). Document `-Version` in the header comment (one line).

- [ ] **Step 3: Verify injection**

```powershell
.\scripts\build-gui.ps1 -Release -Version v0.0.0-test
go version -m bin\longbox-reader.exe | Select-String "ldflags"
```

Expected: the ldflags line contains `-X main.version=v0.0.0-test`.

- [ ] **Step 4: `.\scripts\verify.ps1`** -> `All checks passed`.

- [ ] **Step 5: Commit** (after user OK) — `git commit -am "build-gui: -Version injects main.version"`.

---

### Task 6: Third-party license notices

**Files:** Create `scripts\gen-licenses.ps1`; maybe `packaging\pdfium-notice.txt`.

- [ ] **Step 1: Create `scripts\gen-licenses.ps1`**

```powershell
# Writes THIRD_PARTY_LICENSES (every Go dependency's license text) for the
# release zip. Usage: .\scripts\gen-licenses.ps1 -Out scratch\THIRD_PARTY_LICENSES
param([Parameter(Mandatory)][string]$Out)

Push-Location "$PSScriptRoot\.."
try {
$mingwBin = if ($env:LONGBOX_MINGW_BIN) { $env:LONGBOX_MINGW_BIN } else { "C:\ProgramData\mingw64\mingw64\bin" }
$env:PATH = "$mingwBin;$env:PATH"
$env:CGO_ENABLED = "1"
$env:GOFLAGS = "-tags=no_emoji,migrated_fynedo"

go install github.com/google/go-licenses@v1.6.0
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$tool = Join-Path (go env GOPATH) "bin\go-licenses.exe"

$dir = Join-Path $env:TEMP "longbox-licenses"
if (Test-Path $dir) { Remove-Item -Recurse -Force $dir }
& $tool save ./cmd/longbox-reader --save_path $dir --ignore longbox-reader
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$sb = New-Object System.Text.StringBuilder
[void]$sb.AppendLine("Longbox Reader includes the following third-party software.`n")
Get-ChildItem $dir -Recurse -File | Sort-Object FullName | ForEach-Object {
    $rel = $_.FullName.Substring($dir.Length + 1) -replace '\\', '/'
    [void]$sb.AppendLine(("=" * 78)); [void]$sb.AppendLine($rel); [void]$sb.AppendLine(("=" * 78))
    [void]$sb.AppendLine((Get-Content $_.FullName -Raw)); [void]$sb.AppendLine()
}
$extra = "packaging\pdfium-notice.txt"
if (Test-Path $extra) { [void]$sb.AppendLine((Get-Content $extra -Raw)) }
[IO.File]::WriteAllText((Join-Path (Get-Location) $Out), $sb.ToString())
Write-Host "Wrote $Out" -ForegroundColor Green
} finally {
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
    Remove-Item Env:\GOFLAGS -ErrorAction SilentlyContinue
    Pop-Location
}
```

- [ ] **Step 2: Run it**

Run: `.\scripts\gen-licenses.ps1 -Out scratch\THIRD_PARTY_LICENSES`
Expected: `Wrote scratch\THIRD_PARTY_LICENSES`. go-licenses v1.6.0 has known trouble with newer Go stdlib layouts; if it fails on stdlib packages, try `--ignore std`-style workarounds from its README or switch the pin to the v2 module (`github.com/google/go-licenses/v2`, an exact tagged version), and record why in the script comment. If go-licenses errors on an unknown license for some module, add `--ignore <module>` only after manually confirming that module's license file is still copied (inspect `$dir`), and note it in the script comment.

- [ ] **Step 3: Check coverage**

```bash
grep -E "^(fyne.io|github.com/klippa-app|github.com/tetratelabs|github.com/nwaples|github.com/bodgit|github.com/ncruces|modernc.org)" scratch/THIRD_PARTY_LICENSES | cut -d/ -f1-3 | sort -u
```

Expected: each of those module families present.

- [ ] **Step 4: PDFium notice** — go-licenses only sees go-pdfium's own MIT license, not the embedded `pdfium.wasm`. Inspect the go-pdfium module dir (`go list -m -f '{{.Dir}}' github.com/klippa-app/go-pdfium`, look under `webassembly/` for LICENSE/NOTICE files). If PDFium's BSD-3 notice (and its bundled third-party notices) is not already in the output, create `packaging\pdfium-notice.txt` with a header `PDFium (embedded as WebAssembly via go-pdfium)` and the license text(s) copied from that module dir or from https://pdfium.googlesource.com/pdfium/+/main/LICENSE. Re-run Step 2 and confirm it's appended.

- [ ] **Step 5: Commit** (after user OK) — `git add scripts/gen-licenses.ps1 packaging/` / `git commit -m "Add third-party license notice generator"`.

---

### Task 7: Release packaging script + end-user readme

**Files:** Create `packaging\README.txt`, `scripts\package-release.ps1`.

- [ ] **Step 1: Create `packaging\README.txt`**

```text
Longbox Reader
==============

A fast, native comic reader for large YACReaderLibrary libraries.
Website and guide: https://kbuffington.github.io/yac-longbox-reader/

Requirements
- Windows 10 or later (64-bit)
- An existing YACReaderLibrary library (https://www.yacreader.com/)

Install
1. Unzip anywhere and run longbox-reader.exe. No installer.
2. Windows may show "Windows protected your PC" because the app isn't
   code-signed. Click "More info", then "Run anyway".
3. On first launch, pick the folder YACReaderLibrary manages.

License: GPL-3.0 (see LICENSE). Third-party notices: THIRD_PARTY_LICENSES.
```

- [ ] **Step 2: Create `scripts\package-release.ps1`**

```powershell
# Builds a release exe and zips it with LICENSE, THIRD_PARTY_LICENSES and
# packaging\README.txt. Usage: .\scripts\package-release.ps1 -Version v0.1.0
# Output: bin\longbox-reader-<Version>-windows-x64.zip
param([Parameter(Mandatory)][string]$Version)

Push-Location "$PSScriptRoot\.."
try {
& .\scripts\build-gui.ps1 -Release -Version $Version
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$stage = "scratch\package"
if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
New-Item -ItemType Directory -Force $stage | Out-Null

& .\scripts\gen-licenses.ps1 -Out "$stage\THIRD_PARTY_LICENSES"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Copy-Item bin\longbox-reader.exe, LICENSE, packaging\README.txt $stage

$zip = "bin\longbox-reader-$Version-windows-x64.zip"
if (Test-Path $zip) { Remove-Item $zip }
Compress-Archive -Path "$stage\*" -DestinationPath $zip
Write-Host "Packaged $zip" -ForegroundColor Green
} finally {
    Pop-Location
}
```

- [ ] **Step 3: Run and inspect**

```powershell
.\scripts\package-release.ps1 -Version v0.0.0-test
Add-Type -A System.IO.Compression.FileSystem; [IO.Compression.ZipFile]::OpenRead("bin\longbox-reader-v0.0.0-test-windows-x64.zip").Entries.FullName
```

Expected entries: `LICENSE`, `longbox-reader.exe`, `README.txt`, `THIRD_PARTY_LICENSES`.

- [ ] **Step 4: Smoke-test the packaged exe** — unzip to `scratch\pkgtest`, launch via `Start-Process` (no console), open a PDF from the X-Men library or `engine\archive\testdata\sample.pdf` via Explorer "Open with" or `scripts\debug\*`; confirm it runs (the `-H=windowsgui` PDF regression from commit 3cc5799 is the thing to catch). Delete `scratch\pkgtest` and the test zip.

- [ ] **Step 5: Commit** (after user OK) — `git add packaging/README.txt scripts/package-release.ps1` / `git commit -m "Add release packaging script"`.

---

### Task 8: Release workflow

**Files:** Create `.github\workflows\release.yml`.

- [ ] **Step 1: Create the workflow**

```yaml
name: Release

on:
  push:
    tags: ['v*']

permissions:
  contents: write

jobs:
  release:
    runs-on: windows-latest
    defaults:
      run:
        shell: pwsh
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod

      - name: Locate MinGW
        run: |
          $gcc = (Get-Command gcc -ErrorAction Stop).Source
          "LONGBOX_MINGW_BIN=$(Split-Path $gcc)" >> $env:GITHUB_ENV
          & $gcc --version

      - name: Verify
        run: .\scripts\verify.ps1

      - name: Package
        run: .\scripts\package-release.ps1 -Version $env:GITHUB_REF_NAME

      - name: Publish release
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          $tag = $env:GITHUB_REF_NAME
          $zip = "bin\longbox-reader-$tag-windows-x64.zip"
          $flags = @('--generate-notes', '--title', $tag)
          if ($tag -like '*-*') { $flags += '--prerelease' }
          gh release create $tag $zip @flags
```

(`windows-latest` ships MinGW gcc on PATH; the "Locate MinGW" step fails loudly if that ever changes.)

- [ ] **Step 2: Lint** — `gh workflow view` can't lint offline; instead re-read the YAML for indentation and confirm `scripts\*.ps1` run under `pwsh` (they're 5.1-compatible; `pwsh` 7 runs them unchanged).

- [ ] **Step 3: Commit** (after user OK) — `git add .github/workflows/release.yml` / `git commit -m "Add tag-triggered release workflow"`. Do **not** push a tag yet (Task 15).

---

### Task 9: MkDocs scaffold + landing page

**Files:** Create `site\requirements.txt`, `site\mkdocs.yml`, `site\overrides\home.html`, `site\docs\index.md`, `site\docs\assets\extra.css`, `site\docs\assets\icon-128.png`, `site\docs\assets\favicon.png`, `scripts\build-site.ps1`.

- [ ] **Step 1: `site\requirements.txt`**

```text
mkdocs-material==9.6.14
```

- [ ] **Step 2: `site\mkdocs.yml`**

```yaml
site_name: Longbox Reader
site_url: https://kbuffington.github.io/yac-longbox-reader/
site_description: A fast, native comic reader for large YACReaderLibrary libraries.
repo_url: https://github.com/kbuffington/yac-longbox-reader
repo_name: yac-longbox-reader
copyright: Licensed under GPL-3.0

theme:
  name: material
  custom_dir: overrides
  logo: assets/icon-128.png
  favicon: assets/favicon.png
  palette:
    - scheme: slate
      primary: custom
      accent: custom
      toggle: { icon: material/weather-sunny, name: Light mode }
    - scheme: default
      primary: custom
      accent: custom
      toggle: { icon: material/weather-night, name: Dark mode }
  features:
    - navigation.instant
    - navigation.top
    - content.code.copy

extra_css:
  - assets/extra.css

markdown_extensions:
  - admonition
  - attr_list
  - md_in_html
  - tables
  - toc: { permalink: true }

nav:
  - Home: index.md
  - Getting started: getting-started.md
  - Library: library.md
  - Reader: reader.md
  - Keyboard shortcuts: shortcuts.md
  - FAQ: faq.md
```

- [ ] **Step 3: `site\docs\assets\extra.css`**

```css
:root {
  --md-primary-fg-color: #be0e14;
  --md-primary-fg-color--light: #dc1e24;
  --md-primary-fg-color--dark: #8f0a0f;
  --md-accent-fg-color: #dc1e24;
}
.lb-hero { text-align: center; padding: 2rem 0 1rem; }
.lb-hero img.lb-icon { width: 96px; }
.lb-hero h1 { margin: .5rem 0; font-weight: 700; }
.lb-hero p { font-size: 1.1rem; max-width: 40rem; margin: 0 auto 1.5rem; }
.lb-shot { display: block; max-width: 100%; margin: 1.5rem auto; border-radius: 6px; box-shadow: 0 4px 24px rgba(0,0,0,.4); }
.lb-features { display: grid; grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr)); gap: 1rem; margin: 2rem 0; }
.lb-features > div { padding: 1rem; border-radius: 6px; background: var(--md-code-bg-color); }
.lb-features h3 { margin-top: 0; }
```

- [ ] **Step 4: `site\overrides\home.html`**

```html
{% extends "main.html" %}
{% block tabs %}{{ super() }}{% endblock %}
{% block content %}
<div class="lb-hero">
  <img class="lb-icon" src="assets/icon-128.png" alt="">
  <h1>Longbox Reader</h1>
  <p>A fast, native desktop comic reader for very large libraries, built on top of YACReaderLibrary.</p>
  <a class="md-button md-button--primary" href="https://github.com/kbuffington/yac-longbox-reader/releases/latest">Download for Windows</a>
  <a class="md-button" href="getting-started/">Getting started</a>
</div>
{{ page.content }}
{% endblock %}
```

- [ ] **Step 5: `site\docs\index.md`** (features adapted from `README.md`'s Goals/Features; screenshot added in Task 12)

```markdown
---
template: home.html
hide: [navigation, toc]
---

<div class="lb-features" markdown>
<div markdown>
### Fast at every step
Browsing 10,000+ issues feels instant. Upcoming pages are decoded in the background, so page turns never wait.
</div>
<div markdown>
### Full image quality
Pages are decoded at your display size from the original archives. No artificial softening.
</div>
<div markdown>
### Works with YACReaderLibrary
Uses the library YACReaderLibrary already maintains, and writes your reading progress back so its apps and mobile sync stay current.
</div>
<div markdown>
### Every common format
.cbz, .cbr, .cb7, .cbt and .pdf, detected by content so misnamed files still open.
</div>
<div markdown>
### Flexible reading
Single page, two-page spreads with automatic spread detection, or continuous scrolling. Manga (right-to-left) mode per comic or per folder.
</div>
<div markdown>
### Native and light
A real Windows app built in Go. No Electron, no browser, no installer.
</div>
</div>

## Requirements

- Windows 10 or later (64-bit)
- An existing [YACReaderLibrary](https://www.yacreader.com/) library

Longbox Reader is free software under the [GPL-3.0](https://github.com/kbuffington/yac-longbox-reader/blob/master/LICENSE).
```

- [ ] **Step 6: Icons** — copy `cmd\longbox-reader\icon\icon-128.png` -> `site\docs\assets\icon-128.png` and `icon-32.png` -> `site\docs\assets\favicon.png`.

- [ ] **Step 7: Stub the other nav pages** so `--strict` passes now: create `getting-started.md`, `library.md`, `reader.md`, `shortcuts.md`, `faq.md` in `site\docs\`, each containing only its `# Title` line (filled in Tasks 10-11).

- [ ] **Step 8: `scripts\build-site.ps1`**

```powershell
# Builds the MkDocs site into site\site (strict: broken links fail).
# -Serve runs a live-reload preview at http://127.0.0.1:8000 instead.
# Python deps go in scratch\site-venv.
param([switch]$Serve)

Push-Location "$PSScriptRoot\.."
try {
$venv = "scratch\site-venv"
if (-not (Test-Path "$venv\Scripts\python.exe")) { python -m venv $venv }
& "$venv\Scripts\python.exe" -m pip install -q -r site\requirements.txt
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Push-Location site
if ($Serve) { & "..\$venv\Scripts\mkdocs.exe" serve } else { & "..\$venv\Scripts\mkdocs.exe" build --strict }
$code = $LASTEXITCODE
Pop-Location
exit $code
} finally {
    Pop-Location
}
```

- [ ] **Step 9: Build**

Run: `.\scripts\build-site.ps1`
Expected: `INFO - Documentation built in ...`, exit 0, `site\site\index.html` exists.

- [ ] **Step 10: Look at it** — `.\scripts\build-site.ps1 -Serve` (background), open http://127.0.0.1:8000 in Chrome (claude-in-chrome) or ask the user; check hero, red primary color, dark default, feature grid at desktop and ~390px width. Stop the server.

- [ ] **Step 11: Commit** (after user OK) — `git add site scripts/build-site.ps1` / `git commit -m "Add MkDocs site scaffold and landing page"`.

---

### Task 10: Guide pages

**Files:** Fill `site\docs\getting-started.md`, `library.md`, `reader.md`, `faq.md`.

Write plain, user-facing prose (no internal type names). Source every claim from the code/CLAUDE.md, not memory. Required content:

- [ ] **Step 1: `getting-started.md`**
  1. Install YACReaderLibrary, add your comics folder, let it scan (Longbox Reader reads its `.yacreaderlibrary` data; it never scans itself).
  2. Download the latest zip from Releases, unzip anywhere, run `longbox-reader.exe`.
  3. SmartScreen: `!!! note` admonition — "Windows protected your PC" -> More info -> Run anyway; why (unsigned).
  4. First launch: Settings dialog opens; Open Library -> pick the comics folder YACReaderLibrary manages; name it; Save.
  5. Optional: make it the default for .cbz/.cbr/.pdf — the app registers itself under "Open with" automatically; right-click a comic -> Open with -> Choose another app -> Longbox Reader -> Always (see CLAUDE.md "File association").
  6. Reading progress syncs back to YACReaderLibrary when you close a comic or mark read/unread.

- [ ] **Step 2: `library.md`** — sections: Browsing folders (grid, breadcrumb, Backspace up); Sort and filter (list the filter options from `internal/library/filter.go`: Everything/Unread/Read/Currently Reading/Recently Added/Recently Read; "Unread first"); Read status and progress bars, right-click menus (mark read/unread); Bookmarks; Multiple libraries (library switcher); Comics not yet indexed (orange border, progress kept until indexed); Folder backdrop; Manga folders (red 漫 in the toolbar + its tooltip text); Settings (gear: library path/name, "Hide duplicate series names", "Hide file extensions", Black/White background, "Select next unread in folder" — confirm each against `internal/settings`).

- [ ] **Step 3: `reader.md`** — sections: Turning pages (keys/clicks/scroll; tap zones); Page display (Single, Two-page spread with auto spread detection, Continuous scrolling + width 50/66/100%); Fit modes (height/width/both; hidden in Continuous); Manga mode (button, "Just this comic" vs "The entire folder"); Detect page borders (Standard/Sensitive); Progress bar, seek slider, neighbor covers, continuing to the next/previous issue; Black/White background; Progress sync and auto-mark-read on the last page.

- [ ] **Step 4: `faq.md`** — Q&As: SmartScreen warning; "Library is busy/locked" (YACReaderLibrary rescan in progress -> progress saved locally, pushed later); Why ~100MB browsing / 300-500MB reading (speed + quality over memory, from README); Supported formats; Does it modify my comics? (no; only four progress columns in library.ydb); macOS/Linux? (not yet); Where is data stored? (`%APPDATA%\longbox-reader\` config + progress.db; backdrop cache in `%LOCALAPPDATA%`); Reporting bugs (GitHub Issues link).

- [ ] **Step 5: Build** — `.\scripts\build-site.ps1` -> exit 0 (strict catches broken links).

- [ ] **Step 6: Commit** (after user OK) — `git commit -am "Site: guide pages"` (add new files first).

---

### Task 11: Keyboard shortcuts page

**Files:** Fill `site\docs\shortcuts.md`.

- [ ] **Step 1: Extract bindings from code** — read `internal/library/view.go` `typedKey` (~line 876) and any `desktop.CustomShortcut`/`AddShortcut` registrations; `internal/reader/view.go` `typedKey` (~line 612), `view_continuous.go` `continuousKey`, `view_fit.go` `fitKey`; `cmd/longbox-reader` for global shortcuts (fullscreen). `grep -rn "fyne.Key\|KeyModifier" internal cmd --include=*.go | grep -v _test`.

- [ ] **Step 2: Write two tables** (Library, Reader) with columns Key | Action; note manga-mode flipping (Left/Right and tap zones flip; Space/scroll/Home/End don't) and Continuous/Fit-width differences (arrows pan before turning).

- [ ] **Step 3: Cross-check** — every key in the tables appears in the grep output and vice versa (excluding test-only). 

- [ ] **Step 4: Build + commit** (after user OK) — `.\scripts\build-site.ps1`; `git commit -am "Site: keyboard shortcuts"`.

---

### Task 12: Screenshots (X-Men library, placeholders)

**Files:** Create `site\docs\assets\screenshot-library.png`, `screenshot-reader.png`, `screenshot-spread.png`, `screenshot-manga.png` (optional); modify `index.md`, `library.md`, `reader.md`.

**Content rule:** only the X-Men library. Before every capture, confirm via `/state` and a look at the screenshot that nothing from any other library is visible (breadcrumb root label, backdrop, covers). If the X-Men library isn't the active one, ask the user to switch to it (storage/library switcher button) — don't switch libraries by editing config.

- [ ] **Step 1: Launch** — `.\scripts\build-gui.ps1 -Debug`, `.\scripts\debug\run-gui.ps1 -LogPath scratch\gui.log`; `Invoke-WebRequest http://localhost:6061/state` -> confirm X-Men library. Set window to a reasonable size (e.g. 1600x1000) for consistent shots — ask the user if resizing needs doing by hand.

- [ ] **Step 2: Capture** with `.\scripts\debug\screenshot.ps1 -Path scratch\shot-*.png`:
  - library grid at a folder with good covers (`/nav?path=`);
  - reader single page (`/open?folder=&hash=` on an **already-read** comic — opening writes last-opened time; get folder/hash from `/folders` + the grid);
  - two-page spread;
  - optional: manga toolbar indicator (only if an X-Men folder is marked manga; don't mark one just for this).
  Close the reader with `/back`.

- [ ] **Step 3: Review each shot visually** (Read the PNG). Reject any with content outside the X-Men library. Crop window chrome if needed with `crop-zoom.ps1 -Scale 1`.

- [ ] **Step 4: Copy accepted shots** to `site\docs\assets\` with the names above. Keep each under ~500KB (re-save as JPEG if larger and update references).

- [ ] **Step 5: Reference them** — in `index.md` insert `![Library view](assets/screenshot-library.png){ .lb-shot }` right after the front matter (above the feature grid); add the reader/spread shots in `reader.md`, library shot in `library.md`. Add an HTML comment in each: `<!-- placeholder screenshots (X-Men library); replace -->`.

- [ ] **Step 6: Build + look** — `.\scripts\build-site.ps1 -Serve`, check images render in both themes. Stop server.

- [ ] **Step 7: Commit** (after user OK) — `git add site/docs` / `git commit -m "Site: placeholder screenshots"`.

---

### Task 13: Pages workflow

**Files:** Create `.github\workflows\pages.yml`.

- [ ] **Step 1: Create**

```yaml
name: Pages

on:
  push:
    branches: [master]
    paths: ['site/**', '.github/workflows/pages.yml']
  workflow_dispatch:

permissions:
  contents: read
  pages: write
  id-token: write

concurrency:
  group: pages
  cancel-in-progress: true

jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-python@v5
        with:
          python-version: '3.12'
      - run: pip install -r site/requirements.txt
      - run: mkdocs build --strict
        working-directory: site
      - uses: actions/upload-pages-artifact@v3
        with:
          path: site/site

  deploy:
    needs: build
    runs-on: ubuntu-latest
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    steps:
      - id: deployment
        uses: actions/deploy-pages@v4
```

- [ ] **Step 2: Commit** (after user OK) — `git add .github/workflows/pages.yml` / `git commit -m "Add Pages deploy workflow"`. Not pushed until Task 15.

---

### Task 14: README trim

**Files:** Modify `README.md`.

- [ ] **Step 1: Restructure** — keep: icon + title + one-line pitch; new `## Download` section ("Get the latest Windows build from [Releases](https://github.com/kbuffington/yac-longbox-reader/releases/latest). Guide: [kbuffington.github.io/yac-longbox-reader](https://kbuffington.github.io/yac-longbox-reader/)."); Why; design philosophy; Features; Requirements; Building (developer section, mention `LONGBOX_MINGW_BIN`); License (from Task 3). Drop "Goals" (moved to the site) only if the user agrees — ask. Replace "A personal project under active development" Status line with an Issues link.

- [ ] **Step 2: Commit** (after user OK) — `git commit -am "README: download + site links"`.

---

### Task 15: Go public, enable Pages, first release

Every step here is outward-facing: **get explicit user confirmation before each one.**

- [ ] **Step 1: Final check** — `.\scripts\verify.ps1` passes; `git status` clean; Task 1 findings resolved.

- [ ] **Step 2: Push master** — `git push`.

- [ ] **Step 3: Make public** (user confirms) —

```bash
gh repo edit kbuffington/yac-longbox-reader --visibility public --accept-visibility-change-consequences
gh repo view --json visibility
```

Expected: `"visibility":"PUBLIC"`.

- [ ] **Step 4: Enable Pages (Actions source) and set homepage**

```bash
gh api -X POST repos/kbuffington/yac-longbox-reader/pages -f build_type=workflow
gh repo edit kbuffington/yac-longbox-reader --homepage https://kbuffington.github.io/yac-longbox-reader/ --description "Fast native comic reader for large YACReaderLibrary libraries"
gh workflow run pages.yml && gh run watch $(gh run list --workflow pages.yml --limit 1 --json databaseId -q '.[0].databaseId')
```

Expected: run succeeds; `curl -sI https://kbuffington.github.io/yac-longbox-reader/ | head -1` -> `HTTP/2 200`.

- [ ] **Step 5: Pre-release dry run** (user confirms) —

```bash
git tag v0.1.0-rc1 && git push origin v0.1.0-rc1
gh run watch $(gh run list --workflow release.yml --limit 1 --json databaseId -q '.[0].databaseId')
gh release view v0.1.0-rc1 --json assets,isPrerelease
```

Expected: one asset `longbox-reader-v0.1.0-rc1-windows-x64.zip`, `isPrerelease: true`. Download it to `scratch\`, unzip, launch, open a PDF + a CBZ. If the "Locate MinGW" or Verify step fails, fix the workflow/scripts and retry with `-rc2` (delete the failed release/tag: `gh release delete v0.1.0-rc1 --cleanup-tag -y`, user confirms).

- [ ] **Step 6: First real release** (user confirms version) — `git tag v0.1.0 && git push origin v0.1.0`; watch; then confirm the site's Download button resolves (`curl -sIL https://github.com/kbuffington/yac-longbox-reader/releases/latest | grep -i location`).

- [ ] **Step 7: Optionally delete the rc release** (user confirms) — `gh release delete v0.1.0-rc1 --cleanup-tag -y`.

- [ ] **Step 8: Update CLAUDE.md** — short "Releases & site" section: tag `vX.Y.Z` -> release.yml; `scripts\package-release.ps1` for local packaging; site source `site/`, preview `scripts\build-site.ps1 -Serve`, deployed by pages.yml; screenshots are X-Men placeholders to replace. Commit (after user OK) and push.
