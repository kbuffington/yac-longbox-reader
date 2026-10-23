//go:build !windows

package singleinstance

// No named mutex here: every launch owns, and Listen failing on a live
// socket surfaces as Acquire's error.
func acquireMutex(string) (release func(), owner bool, err error) {
	return func() {}, true, nil
}

func allowForeground() {}
