//go:build !windows

package fileassoc

import "errors"

// Supported reports whether this platform can register file associations.
const Supported = false

// Registrar is unavailable on this platform; New always fails.
type Registrar struct{}

func New() (*Registrar, error) {
	return nil, errors.New("file associations are only supported on Windows")
}

func (r *Registrar) Status(Group) (Status, error)                 { return Off, nil }
func (r *Registrar) Enable(Group) error                           { return nil }
func (r *Registrar) Disable(Group) (stillDefault bool, err error) { return false, nil }
