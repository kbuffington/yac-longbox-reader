//go:build windows

package fileassoc

import (
	"testing"
)

const testExe = `C:\fake\longbox-reader.exe`

func newTestRegistrar(t *testing.T, exe string) (*Registrar, *int) {
	t.Helper()
	notified := new(int)
	r := &Registrar{base: `Software\LongboxReaderTest\` + t.Name(), exe: exe, notify: func() { *notified++ }}
	t.Cleanup(func() {
		if err := r.deleteTree(`Software\LongboxReaderTest`); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	return r, notified
}

func wantStatus(t *testing.T, r *Registrar, g Group, want Status) {
	t.Helper()
	got, err := r.Status(g)
	if err != nil {
		t.Fatalf("Status(%d) error = %v", g, err)
	}
	if got != want {
		t.Errorf("Status(%d) = %d, want %d", g, got, want)
	}
}

func wantString(t *testing.T, r *Registrar, path, name, want string) {
	t.Helper()
	got, err := r.getString(path, name)
	if err != nil {
		t.Fatalf("getString(%s, %s) error = %v", path, name, err)
	}
	if got != want {
		t.Errorf("%s\\%s = %q, want %q", path, name, got, want)
	}
}

func TestEnable_Comics(t *testing.T) {
	r, notified := newTestRegistrar(t, testExe)
	if err := r.Enable(Comics); err != nil {
		t.Fatalf("Enable() error = %v", err)
	}
	wantStatus(t, r, Comics, On)
	wantStatus(t, r, PDF, Off)
	if *notified != 1 {
		t.Errorf("notify called %d times, want 1", *notified)
	}

	wantString(t, r, r.classes()+`\LongboxReader.Comic\shell\open\command`, "", `"C:\fake\longbox-reader.exe" "%1"`)
	wantString(t, r, r.classes()+`\.cbr\OpenWithProgids`, "LongboxReader.Comic", "")
	wantString(t, r, r.classes()+`\Applications\longbox-reader.exe\shell\open\command`, "", `"C:\fake\longbox-reader.exe" "%1"`)
	wantString(t, r, r.capabilities()+`\FileAssociations`, ".cbz", "LongboxReader.Comic")
	wantString(t, r, r.regApps(), "LongboxReader", r.capabilities())
}

func TestDisable_OneGroupKeepsShared(t *testing.T) {
	r, _ := newTestRegistrar(t, testExe)
	for _, g := range []Group{Comics, PDF} {
		if err := r.Enable(g); err != nil {
			t.Fatalf("Enable(%d) error = %v", g, err)
		}
	}
	if still, err := r.Disable(PDF); err != nil || still {
		t.Fatalf("Disable(PDF) = %v, %v", still, err)
	}
	wantStatus(t, r, PDF, Off)
	wantStatus(t, r, Comics, On)
	wantString(t, r, r.classes()+`\.pdf\OpenWithProgids`, "LongboxReader.PDF", "")
	wantString(t, r, r.classes()+`\LongboxReader.PDF\shell\open\command`, "", "")
	wantString(t, r, r.regApps(), "LongboxReader", r.capabilities())
}

func TestDisable_BothRemovesShared(t *testing.T) {
	r, _ := newTestRegistrar(t, testExe)
	if err := r.Enable(Comics); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Disable(Comics); err != nil {
		t.Fatalf("Disable() error = %v", err)
	}
	wantStatus(t, r, Comics, Off)
	wantString(t, r, r.regApps(), "LongboxReader", "")
	wantString(t, r, r.capabilities(), "ApplicationName", "")
	wantString(t, r, r.classes()+`\Applications\longbox-reader.exe\shell\open\command`, "", "")
	wantString(t, r, r.classes()+`\LongboxReader.Comic\shell\open\command`, "", "")
}

func TestDisable_KeepsProgIDWhileUserChoicePointsAtIt(t *testing.T) {
	r, _ := newTestRegistrar(t, testExe)
	if err := r.Enable(Comics); err != nil {
		t.Fatal(err)
	}
	if err := r.setString(r.userChoice(".cbz"), "ProgId", "LongboxReader.Comic"); err != nil {
		t.Fatal(err)
	}
	still, err := r.Disable(Comics)
	if err != nil || !still {
		t.Fatalf("Disable() = %v, %v; want stillDefault", still, err)
	}
	wantStatus(t, r, Comics, Off)
	wantString(t, r, r.classes()+`\LongboxReader.Comic\shell\open\command`, "", `"C:\fake\longbox-reader.exe" "%1"`)
}

func TestStatus_OnElsewhere(t *testing.T) {
	r, _ := newTestRegistrar(t, testExe)
	if err := r.Enable(Comics); err != nil {
		t.Fatal(err)
	}
	moved := &Registrar{base: r.base, exe: `D:\other\longbox-reader.exe`, notify: func() {}}
	wantStatus(t, moved, Comics, OnElsewhere)
	if err := moved.Enable(Comics); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, moved, Comics, On)
}
