// Package fileassoc registers this app as a per-user (HKCU) "Open with"
// handler for comic file types on Windows. It never sets the default
// (UserChoice is protected; the user picks it themselves).
package fileassoc

// Group is a set of extensions registered together.
type Group int

const (
	Comics Group = iota // .cbz, .cbr, .cb7, .cbt
	PDF                 // .pdf
)

// Status is a Group's current registration.
type Status int

const (
	Off Status = iota
	On
	OnElsewhere // registered to a different exe path (moved, or a dev build)
)

const (
	appName        = "Longbox Reader"
	appDescription = "Comic reader for YACReaderLibrary libraries"
	appKey         = "LongboxReader"
)

func (g Group) progID() string {
	if g == PDF {
		return "LongboxReader.PDF"
	}
	return "LongboxReader.Comic"
}

func (g Group) extensions() []string {
	if g == PDF {
		return []string{".pdf"}
	}
	return []string{".cbz", ".cbr", ".cb7", ".cbt"}
}

func (g Group) description() string {
	if g == PDF {
		return "PDF document"
	}
	return "Comic book archive"
}

func (g Group) other() Group {
	if g == PDF {
		return Comics
	}
	return PDF
}
