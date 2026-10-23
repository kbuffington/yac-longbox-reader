// Package singleinstance keeps one running app per user: later launches
// hand their argument to the owner and exit. Ownership is a named mutex
// (Windows); transport is an AF_UNIX socket.
package singleinstance

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
// owner (forwarded true). On error the caller should just run normally.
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

// Serve calls handle with each forwarded argument ("" = just focus), off
// the calling goroutine. Returns immediately.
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
