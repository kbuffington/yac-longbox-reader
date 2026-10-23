# File Association Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Double-clicking a .cbz/.cbr (optionally .pdf) in Explorer opens it in longbox-reader, forwarded to a running instance if there is one.

**Architecture:** Spec: `docs/superpowers/specs/2026-10-21-file-association-design.md`. Four pure-ish units (`internal/singleinstance`, `internal/fileassoc`, `internal/openpath`, small `engine/yacreader`/`enginestate`/`library`/`reader`/`settings` additions), wired together in `cmd/longbox-reader/openfile.go` as one serialized open-file pipeline.

**Tech Stack:** Go, Fyne v2.8, `golang.org/x/sys/windows` (+ `/registry`), AF_UNIX sockets.

**Commands:** `.\test.ps1 <pkgs> -run X -v` for a subset; `.\verify.ps1` (and `-Race`) before done. Never bare `go test`.

**Deviation from spec:** Settings rows use `widget.Check` (matches the dialog's other boolean rows) rather than `toggleSwitch`, which there means a two-sided White/Black choice.

---

### Task 1: `yacreader.DB.FindComicInFolder`

**Files:** Modify `engine/yacreader/query.go`; Test `engine/yacreader/query_test.go`

Looks up by folder.path + fileName (not comic.path, untrusted -- see `Comic.Path`), case-insensitive (Windows paths).

- [ ] Test (fixture from `newTestDB`):

```go
func TestFindComicInFolder(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	c, ok, err := db.FindComicInFolder("/saga", "SAGA 01.cbz")
	if err != nil || !ok {
		t.Fatalf("FindComicInFolder() = ok %v, err %v; want found", ok, err)
	}
	if c.Hash != "hash-saga-1" || c.CurrentPage != 4 {
		t.Errorf("got hash %q page %d, want hash-saga-1 page 4", c.Hash, c.CurrentPage)
	}
	if _, ok, _ := db.FindComicInFolder("/Saga", "missing.cbz"); ok {
		t.Error("missing file: ok = true")
	}
	if _, ok, _ := db.FindComicInFolder("/NullFolder", "Saga 01.cbz"); ok {
		t.Error("wrong folder: ok = true")
	}
}
```

- [ ] Run, expect compile failure. Implement:

```go
// FindComicInFolder returns the comic named fileName directly inside the
// folder at folderPath (library-relative, e.g. "/Saga"). Case-insensitive,
// since it's fed Windows filesystem paths. ok is false if none matches.
func (db *DB) FindComicInFolder(folderPath, fileName string) (c Comic, ok bool, err error) {
	rows, err := db.sql.Query(`
		SELECT `+db.comicSelectColumns()+`
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		JOIN folder f ON c.parentId = f.id
		WHERE f.path = ? COLLATE NOCASE AND c.fileName = ? COLLATE NOCASE
		LIMIT 1`, folderPath, fileName)
	if err != nil {
		return Comic{}, false, wrapQueryErr("find comic in folder", err)
	}
	defer rows.Close()
	comics, err := scanComics(rows)
	if err != nil || len(comics) == 0 {
		return Comic{}, false, err
	}
	return comics[0], true, nil
}
```

- [ ] `.\test.ps1 ./engine/yacreader/... -run TestFindComicInFolder -v` passes.

### Task 2: `enginestate` -- `FindComicInFolder`, `OpenExternalComic`

**Files:** Modify `internal/enginestate/state.go`; Test `internal/enginestate/state_test.go`

- [ ] Tests:
  - `TestFindComicInFolder_ReturnsComicAndRealFolderPath`: `newTestLibrary`, look up a seeded comic with differently-cased folder; returns comic + the DB's own folder path.
  - `TestOpenExternalComic_OpensAbsolutePath`: `writeSampleCbz` into `t.TempDir()` (outside the library), `OpenExternalComic(abs, "ext-hash")`, `PageCount()==5`; `CloseComic`; no folder-resume row for the dir (`GetFolderResume` ok=false).
  - `TestOpenExternalComic_AlreadyOpen_ReturnsError`.
- [ ] Implement:

```go
// FindComicInFolder looks up a comic by library-relative folder path and
// file name (see yacreader.DB.FindComicInFolder), returning library.ydb's
// own spelling of its folder path.
func (s *State) FindComicInFolder(folderPath, fileName string) (c yacreader.Comic, realFolderPath string, ok bool, err error) {
	c, ok, err = s.db.FindComicInFolder(folderPath, fileName)
	if err != nil || !ok {
		return c, "", ok, err
	}
	realFolderPath, err = s.db.FolderPath(c.FolderID)
	return c, realFolderPath, err == nil, err
}

// OpenExternalComic opens a comic by absolute path -- one outside the
// library, or one in it the Library view couldn't navigate to. Tracked
// like an unindexed comic (see OpenUnindexedComic).
func (s *State) OpenExternalComic(path, hash string) (image.Image, error) {
	return s.openUntracked(path, hash)
}
```

  and refactor `OpenUnindexedComic`'s body into `openUntracked(path, hash string)` (everything after the `path :=` line), so both share it.

- [ ] `.\test.ps1 ./internal/enginestate/... -v` passes.

### Task 3: `internal/openpath.Classify`

**Files:** Create `internal/openpath/openpath.go`, `internal/openpath/openpath_test.go`

- [ ] Tests (table, all on `t.TempDir()` dirs so `EvalSymlinks` works; libraries' `Dir` = `<root>\.yacreaderlibrary`):
  - file directly in root -> FolderPath `"/"`
  - nested `<root>\A\B\x.cbz` -> `"/A/B"`
  - differently-cased root -> still matches
  - sibling `<root>2\x.cbz` -> not matched
  - outside -> `ok=false`
  - nested libraries (`<root>` and `<root>\A` both configured) -> inner wins, FolderPath relative to it
  - library index reported correctly
- [ ] Implement:

```go
// Package openpath maps a comic file path to the configured library
// containing it, in YACReaderLibrary's folder-path format.
package openpath

// Location is a file's place inside a configured library.
type Location struct {
	Library    int    // index into the libraries passed to Classify
	FolderPath string // library-relative, "/"-separated, root = "/"
	FileName   string
}

// Classify returns the library whose root (the parent of its
// .yacreaderlibrary dir) contains path. Longest root wins when libraries
// nest. Symlinks/junctions are resolved on both sides; UNC vs. mapped
// drive aliases are not.
func Classify(libraries []config.LibraryConfig, path string) (Location, bool) {
	file := resolve(path)
	dir := filepath.Dir(file)
	best, bestLen := Location{}, -1
	for i, lib := range libraries {
		root := resolve(filepath.Dir(lib.Dir))
		folder, ok := within(root, dir)
		if ok && len(root) > bestLen {
			best, bestLen = Location{Library: i, FolderPath: folder, FileName: filepath.Base(file)}, len(root)
		}
	}
	return best, bestLen >= 0
}

func resolve(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// within returns dir's YACReader-style path under root. filepath.Rel is
// case-insensitive on Windows and fails across volumes.
func within(root, dir string) (string, bool) {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	if rel == "." {
		return "/", true
	}
	return "/" + filepath.ToSlash(rel), true
}
```

- [ ] `.\test.ps1 ./internal/openpath/... -v` passes.

### Task 4: `internal/singleinstance`

**Files:** Create `singleinstance.go`, `mutex_windows.go`, `mutex_other.go`, `singleinstance_test.go` in `internal/singleinstance`

- [ ] Tests (unique mutex name per test: `"Local\\LongboxReaderTest-" + t.Name()`; socket in `t.TempDir()`):
  - `TestAcquire_ForwardsToOwner`: owner `Serve`s into a chan; second `Acquire(..., `C:\x.cbz`)` returns `forwarded=true`; chan receives the path.
  - `TestAcquire_EmptyArgForwardsFocus`: receives `""`.
  - `TestAcquire_RemovesStaleSocket`: write a plain file at the socket path first; owner still listens.
  - `TestAcquire_OwnerReleasedAfterClose`: Close owner; next Acquire is owner.
  - `TestAcquire_ConcurrentOneOwner`: 8 goroutines; exactly one owner, the rest forwarded (owner's Serve started as soon as it's known -- dial retries absorb the gap).
- [ ] Implement:

```go
// Package singleinstance keeps one running app per user: later launches
// hand their argument to the owner and exit. Ownership is a named mutex
// (Windows); transport is an AF_UNIX socket.
package singleinstance

const (
	dialAttempts = 20
	dialDelay    = 100 * time.Millisecond
	readTimeout  = 5 * time.Second
)

// Server is the owning instance's listener.
type Server struct {
	ln       net.Listener
	release  func()
	sockPath string
}

// Acquire becomes the owner (srv non-nil) or forwards arg to the existing
// owner (forwarded true). On error the caller should run normally.
func Acquire(mutexName, sockPath, arg string) (srv *Server, forwarded bool, err error) {
	release, owner, err := acquireMutex(mutexName)
	if err != nil {
		return nil, false, err
	}
	if !owner {
		if err := forward(sockPath, arg); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
	_ = os.MkdirAll(filepath.Dir(sockPath), 0o755)
	_ = os.Remove(sockPath) // stale from a crashed owner; the mutex says nobody owns it
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		release()
		return nil, false, err
	}
	return &Server{ln: ln, release: release, sockPath: sockPath}, false, nil
}

func forward(sockPath, arg string) error {
	var conn net.Conn
	var err error
	for i := 0; i < dialAttempts; i++ {
		if conn, err = net.Dial("unix", sockPath); err == nil {
			break
		}
		time.Sleep(dialDelay) // owner may still be starting
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	allowForeground()
	_, err = io.WriteString(conn, arg+"\n")
	return err
}

// Serve calls handle with each forwarded argument ("" = just focus), on
// its own goroutine. Returns immediately.
func (s *Server) Serve(handle func(arg string)) {
	go func() {
		for {
			conn, err := s.ln.Accept()
			if err != nil {
				return // Close
			}
			go func() {
				defer conn.Close()
				_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
				line, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil {
					return
				}
				handle(strings.TrimSuffix(line, "\n"))
			}()
		}
	}()
}

// Close stops listening, removes the socket and releases ownership.
func (s *Server) Close() {
	s.ln.Close()
	os.Remove(s.sockPath)
	s.release()
}
```

`mutex_windows.go`:

```go
func acquireMutex(name string) (release func(), owner bool, err error) {
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(name))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return func() { windows.CloseHandle(h) }, true, nil
}

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// allowForeground lets the owner take focus (Windows' foreground lock
// otherwise only flashes its taskbar button).
func allowForeground() { procAllowSetForegroundWindow.Call(uintptr(asfwAny)) }

const asfwAny = 0xFFFFFFFF // ASFW_ANY
```

`mutex_other.go`: `acquireMutex` always owner (`func(){}`); `allowForeground` no-op.

- [ ] `.\test.ps1 ./internal/singleinstance/... -v -race`-equivalent via `.\verify.ps1 -Race` later; now `.\test.ps1 ./internal/singleinstance/... -v` passes.

### Task 5: `internal/fileassoc`

**Files:** Create `fileassoc.go` (Group/Status, shared), `fileassoc_windows.go`, `fileassoc_other.go`, `fileassoc_windows_test.go`

```go
// Group is a set of extensions registered together.
type Group int

const (
	Comics Group = iota // .cbz, .cbr
	PDF                 // .pdf
)

type Status int

const (
	Off Status = iota
	On
	OnElsewhere // registered to a different exe path
)

func (g Group) progID() string { ... "LongboxReader.Comic" / "LongboxReader.PDF" }
func (g Group) extensions() []string { ... }
func (g Group) description() string { ... "Comic book archive" / "PDF document" }
func (g Group) other() Group
```

Windows `Registrar{base, exe string; notify func()}`; `New()` resolves `os.Executable` + `EvalSymlinks`, base `Software`, notify = `SHChangeNotify(SHCNE_ASSOCCHANGED=0x08000000, SHCNF_IDLIST=0, 0, 0)`. `Supported = true` (other: `false`; `New` errors; methods unreachable).

Paths under `HKCU\<base>`: `Classes`, `Classes\Applications\<exe base name>`, `LongboxReader\Capabilities`, `RegisteredApplications`, `Microsoft\Windows\CurrentVersion\Explorer\FileExts\<ext>\UserChoice`. Registered-apps value = capabilities path relative to HKCU.

- `Enable(g)`: per spec §3 (ProgID default/DefaultIcon/`shell\open` FriendlyAppName/command; OpenWithProgids; Applications\SupportedTypes + command; Capabilities name/description/FileAssociations; RegisteredApplications), then notify.
- `Disable(g) (stillDefault bool, err error)`: delete group's OpenWithProgids/SupportedTypes/FileAssociations values; `stillDefault` = any ext's UserChoice ProgId == ours; delete ProgID tree unless stillDefault; if `Status(g.other()) == Off`, delete LongboxReader tree, RegisteredApplications value, Applications key; notify. Not-found errors ignored throughout.
- `Status(g)`: Off unless every ext of g has a Capabilities FileAssociations value; then On if ProgID command equals ours (EqualFold) else OnElsewhere.
- Helpers: `setString(path, name, value)`, `deleteValue(path, name)`, `deleteTree(path)` (recursive via `ReadSubKeyNames(-1)`), `isNotExist(err)` (`registry.ErrNotExist`).

- [ ] Tests (test `Registrar{base: `Software\LongboxReaderTest\` + t.Name(), exe: `C:\fake\longbox-reader.exe`, notify: counter}`, `t.Cleanup(deleteTree(base))`):
  - `TestEnable_Comics_StatusOn_PDFOff`; registry values spot-checked (command string, OpenWithProgids, Capabilities, RegisteredApplications).
  - `TestDisable_OneGroupKeepsShared` / `TestDisable_BothRemovesShared`.
  - `TestDisable_KeepsProgIDWhileUserChoicePointsAtIt`: write fake `UserChoice\ProgId` under test base; Disable returns `stillDefault=true`, ProgID key still exists, Status Off.
  - `TestStatus_OnElsewhere`: enable with exe A, check Status from Registrar with exe B.
  - `TestNotifyCalled`.
- [ ] `.\test.ps1 ./internal/fileassoc/... -v` passes.

### Task 6: `library.View.NavigateToPathThen`

**Files:** Modify `internal/library/view.go`; Test `internal/library/view_test.go`

- [ ] Change `refreshComicsAndGrid(enteringFolder bool, then func())` -> `done func(loaded bool)`, called on every outcome (`loaded` = no error and still current). Update callers: `Refresh`/tree-load/`enterFolder`/mark-read pass `nil`-safe no-op; `RefreshThen` keeps old semantics: `func(loaded bool) { ... }` -- old code called `then` on success regardless of stillCurrent and not on error, so wrap as an error-only skip: pass a `done` that receives `(err == nil)` separately. Concretely: `done func(err error, stillCurrent bool)`; `RefreshThen` -> `func(err error, _ bool) { if err == nil { then() } }`. Test helpers' calls updated.
- [ ] `enterFolder(mutatePath func())` -> `enterFolderThen(mutatePath func(), done func(err error, stillCurrent bool))`; `enterFolder` wraps with a no-op.
- [ ] Add:

```go
// NavigateToPathThen is NavigateToPath plus a completion callback, called
// once path's items have loaded (ok true) or navigation failed (ok false:
// no such folder, load error, or navigated away first). Waits for the
// folder tree if it hasn't loaded yet.
func (v *View) NavigateToPathThen(path string, then func(ok bool)) {
	if v.root == nil {
		v.pendingNav = &pendingNav{path: path, then: then}
		return
	}
	chain := FindPathChain(v.root, path)
	if chain == nil {
		then(false)
		return
	}
	v.enterFolderThen(func() { v.path = chain }, func(err error, stillCurrent bool) {
		then(err == nil && stillCurrent)
	})
}
```

  `pendingNav` field on View (latest wins). In `refreshTree`'s callback: on success, if `v.pendingNav != nil`, take it, clear it, and after the normal setup call `v.NavigateToPathThen(p.path, p.then)` instead of the default `refreshComicsAndGrid` load; on error, call `p.then(false)`.
- [ ] Tests (existing view_test harness): tree already loaded -> callback ok and `v.path` ends at target with `cachedItems` populated; unknown path -> false; called before tree load -> fires after it with ok.
- [ ] `.\test-quiet.ps1 ./internal/library/...` passes.

### Task 7: Reader -- `CloseThen`, `MangaComicOnly`

**Files:** Modify `internal/reader/view.go`; Test `internal/reader/view_test.go`

- [ ] `func (v *View) CloseThen(then func()) { v.closeComicThen(then) }` -- exported so the app can close the comic for an incoming file.
- [ ] `Options.MangaComicOnly bool` -> `View.mangaComicOnly`; `openMangaDialog` skips the dialog when set: `v.setMangaMode(!v.mangaMode, MangaScopeComic); return`.
- [ ] Test: with `MangaComicOnly`, `openMangaDialog` flips mode, reports `MangaScopeComic`, `v.mangaDialog` stays nil.
- [ ] `.\test-quiet.ps1 ./internal/reader/...` passes.

### Task 8: Settings -- file association rows

**Files:** Modify `internal/settings/settings.go`; Test `internal/settings/settings_test.go`

```go
// FileAssociation is one "Open .x files with Longbox Reader" row.
type FileAssociation struct {
	Label     string
	Enabled   bool // current registry state (On or OnElsewhere)
	Elsewhere bool // registered to a different exe
	// Set applies immediately; note (may be "") is shown under the row.
	Set func(enabled bool) (note string, err error)
}
```

`Options.FileAssociations []FileAssociation` (empty hides the section), `Options.OpenDefaultApps func()`.

- Each row: `widget.Check`; `Elsewhere` -> muted note "Registered to a different location -- uncheck and check to update". OnChanged calls Set; error -> `dialog.ShowError`, revert check without re-firing (clear OnChanged, SetChecked, restore); success -> note label text = returned note (empty -> hidden).
- After the rows: "Choose default apps..." button (calls `OpenDefaultApps`) with muted hint "Windows asks you to confirm the default app yourself."
- Form item label "File associations".
- [ ] Tests: section absent when empty; checking calls Set(true) and shows returned note; Set error reverts the check and doesn't call Set again.
- [ ] `.\test-quiet.ps1 ./internal/settings/...` passes.

### Task 9: App wiring

**Files:** Create `cmd/longbox-reader/openfile.go`, `cmd/longbox-reader/fileassoc.go`; Modify `main.go`, `windowplacement*.go`

- [ ] `windowplacement`: `bringToFront(handle)` -- `IsIconic` -> `ShowWindow(SW_RESTORE=9)`; `SetForegroundWindow`; on failure `FlashWindowEx(FLASHW_ALL|FLASHW_TIMERNOFG)`. Stub elsewhere. Documented in `nativeWindowHandle`'s list.
- [ ] `main`:
  - Before `app.NewWithID`: `arg` = abs of `os.Args[1]` if present; `singleinstance.Acquire("Local\\LongboxReader", <UserCacheDir>\longbox-reader\instance.sock, arg)`; forwarded -> `return`; error -> log to stderr and continue without a server.
  - After `a` built: `srv.Serve(func(p string) { fyne.Do(func() { a.focusWindow(); if p != "" { a.requestOpenFile(p) } }) })`; `defer srv.Close()` effect: call `srv.Close()` after `fyneApp.Run()` returns.
  - After the library/settings startup branch: `if arg != "" { a.requestOpenFile(arg) }`.
- [ ] `openfile.go` -- application fields `pendingFile string; fileOpenBusy, comicOpening, settingsOpen bool`:
  - `requestOpenFile(path)`: set slot, `drainOpenFile()`.
  - `drainOpenFile()`: return if slot empty / busy / `comicOpening` / `settingsOpen` / `a.state == nil`. Else take path, busy=true, `closeReaderThen(func(){ a.routeFile(path, done) })`, `done` = busy=false + drain.
  - `closeReaderThen`: `readerView != nil` -> `readerView.CloseThen(func(){ a.backToLibrary(); then() })`, else `then()`.
  - `routeFile`: `openpath.Classify`; outside -> `openExternal`. Non-active library -> `a.cfg.LastFolderPath = ""`, `if !a.openLibrary(...) { done(); return }`. Worker: `state.FindComicInFolder`. Callback (fyne.Do): error -> dialog + done; `NavigateToPathThen(realFolder or loc.FolderPath, ...)`: !ok -> `openExternal`; found -> `openComicInReader(c, false)`; else hash on worker -> `onOpenUnindexedComic(folder, file, hash)`; then `done()`.
  - `openExternal(path, done)`: shares a helper with `onOpenUnindexedComic` (`openStandalone(title string, open func() (image.Image, error), hash, mangaFolder string, mangaHashes []string, comicOnly bool)`) -- hash computed on the worker inside `open`. `MangaComicOnly: true`, `MangaMode(hash, "")`.
  - `comicOpening` set true at the start of `openComicInReader`/`openStandalone`, false in their result callbacks, followed by `drainOpenFile()`.
- [ ] `openLibrary` returns `bool`; ends with `a.drainOpenFile()` (first-run: file queued until a library exists). Existing callers ignore the result.
- [ ] `openSettings`: `settingsOpen = true`; OnSave/OnCancel set false then `drainOpenFile()`. Pass `FileAssociations`/`OpenDefaultApps` from `fileassoc.go`: builds rows from `fileassoc.New()` (skipped when `!fileassoc.Supported` or New errors) with labels "Open .cbz / .cbr files with Longbox Reader" / "Open .pdf files with Longbox Reader"; Set -> Enable (note "") or Disable (stillDefault -> note "Still the default app for these files -- choose another in Default Apps"). `OpenDefaultApps` -> `windows.ShellExecute(0, "open", "ms-settings:defaultapps", ...)` (stub elsewhere).
- [ ] `focusWindow()`: `a.win.RequestFocus()` + `bringToFront` via `findOwnWindow`.
- [ ] `.\build-gui.ps1` builds; `.\verify.ps1` passes.

### Task 10: Docs + manual verification

- [ ] CLAUDE.md: short "File association + single instance" section (packages, mutex/socket, serialized open pipeline, registry is source of truth, dev exe shows OnElsewhere).
- [ ] Manual: `run-gui.ps1` can't pass args -- launch `bin\longbox-reader.exe <file>` directly via `Start-Process`; second launch with another file forwards and focuses (also while minimized); open while a comic is open; register via Settings and double-click in Explorer: indexed, unindexed, outside library, other library; screenshots via `screenshot.ps1`.
- [ ] `.\verify.ps1 -Race` passes.
