//go:build windows

package fileassoc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Supported reports whether this platform can register file associations.
const Supported = true

// Registrar reads/writes this app's registration under HKCU\<base>.
// base is "Software" in production; tests point it at a throwaway key.
type Registrar struct {
	base   string
	exe    string
	notify func()
}

// New returns a Registrar for the running executable.
func New() (*Registrar, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return &Registrar{base: `Software`, exe: exe, notify: notifyAssocChanged}, nil
}

func (r *Registrar) classes() string          { return r.base + `\Classes` }
func (r *Registrar) progIDKey(g Group) string { return r.classes() + `\` + g.progID() }
func (r *Registrar) appsKey() string          { return r.classes() + `\Applications\` + filepath.Base(r.exe) }
func (r *Registrar) appKey() string           { return r.base + `\` + appKey }
func (r *Registrar) capabilities() string     { return r.appKey() + `\Capabilities` }
func (r *Registrar) regApps() string          { return r.base + `\RegisteredApplications` }
func (r *Registrar) command() string          { return `"` + r.exe + `" "%1"` }
func (r *Registrar) userChoice(ext string) string {
	return r.base + `\Microsoft\Windows\CurrentVersion\Explorer\FileExts\` + ext + `\UserChoice`
}

type regValue struct{ path, name, value string }

// Enable registers g for the running executable.
func (r *Registrar) Enable(g Group) error {
	prog := r.progIDKey(g)
	sets := []regValue{
		{prog, "", g.description()},
		{prog + `\DefaultIcon`, "", `"` + r.exe + `",0`},
		{prog + `\shell\open`, "FriendlyAppName", appName},
		{prog + `\shell\open\command`, "", r.command()},
		{r.appsKey() + `\shell\open`, "FriendlyAppName", appName},
		{r.appsKey() + `\shell\open\command`, "", r.command()},
		{r.capabilities(), "ApplicationName", appName},
		{r.capabilities(), "ApplicationDescription", appDescription},
		{r.regApps(), appKey, r.capabilities()},
	}
	for _, ext := range g.extensions() {
		sets = append(sets,
			regValue{r.classes() + `\` + ext + `\OpenWithProgids`, g.progID(), ""},
			regValue{r.appsKey() + `\SupportedTypes`, ext, ""},
			regValue{r.capabilities() + `\FileAssociations`, ext, g.progID()},
		)
	}
	for _, s := range sets {
		if err := r.setString(s.path, s.name, s.value); err != nil {
			return err
		}
	}
	r.notify()
	return nil
}

// Disable unregisters g. stillDefault reports that Windows still uses g's
// ProgID as some extension's default; that ProgID is kept so double-click
// keeps working until the user picks another app.
func (r *Registrar) Disable(g Group) (stillDefault bool, err error) {
	for _, ext := range g.extensions() {
		for _, v := range []regValue{
			{path: r.classes() + `\` + ext + `\OpenWithProgids`, name: g.progID()},
			{path: r.appsKey() + `\SupportedTypes`, name: ext},
			{path: r.capabilities() + `\FileAssociations`, name: ext},
		} {
			if err := r.deleteValue(v.path, v.name); err != nil {
				return false, err
			}
		}
		if choice, _ := r.getString(r.userChoice(ext), "ProgId"); strings.EqualFold(choice, g.progID()) {
			stillDefault = true
		}
	}
	if !stillDefault {
		if err := r.deleteTree(r.progIDKey(g)); err != nil {
			return false, err
		}
	}
	other, err := r.Status(g.other())
	if err != nil {
		return stillDefault, err
	}
	if other == Off {
		if err := r.deleteTree(r.appKey()); err != nil {
			return stillDefault, err
		}
		if err := r.deleteValue(r.regApps(), appKey); err != nil {
			return stillDefault, err
		}
		if err := r.deleteTree(r.appsKey()); err != nil {
			return stillDefault, err
		}
	}
	r.notify()
	return stillDefault, nil
}

// Status reports g's registration relative to the running executable.
func (r *Registrar) Status(g Group) (Status, error) {
	for _, ext := range g.extensions() {
		prog, err := r.getString(r.capabilities()+`\FileAssociations`, ext)
		if err != nil {
			return Off, err
		}
		if prog != g.progID() {
			return Off, nil
		}
	}
	cmd, err := r.getString(r.progIDKey(g)+`\shell\open\command`, "")
	if err != nil {
		return Off, err
	}
	if strings.EqualFold(cmd, r.command()) {
		return On, nil
	}
	return OnElsewhere, nil
}

func (r *Registrar) setString(path, name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

// getString returns "" for a missing key or value.
func (r *Registrar) getString(path, name string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return v, err
}

func (r *Registrar) deleteValue(path, name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// deleteTree deletes path and all its subkeys; a missing key is fine.
func (r *Registrar) deleteTree(path string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	subs, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil {
		return err
	}
	for _, s := range subs {
		if err := r.deleteTree(path + `\` + s); err != nil {
			return err
		}
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

var procSHChangeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

const (
	shcneAssocChanged = 0x08000000 // SHCNE_ASSOCCHANGED
	shcnfIDList       = 0x0000     // SHCNF_IDLIST
)

// notifyAssocChanged tells Explorer to drop its cached associations.
func notifyAssocChanged() {
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
