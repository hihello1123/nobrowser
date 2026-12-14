package bbs

import (
	"io"
	"sync"
)

// syncReadWriter serializes concurrent writes (e.g., LineReader echo vs live
// chat broadcasts) while allowing blocking Reads on the underlying stream.
type syncReadWriter struct {
	rw io.ReadWriter
	mu sync.Mutex
}

func newSyncReadWriter(rw io.ReadWriter) *syncReadWriter {
	return &syncReadWriter{rw: rw}
}

func (s *syncReadWriter) Read(p []byte) (int, error) {
	return s.rw.Read(p)
}

func (s *syncReadWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rw.Write(p)
}
