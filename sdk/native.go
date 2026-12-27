package update

import (
	"encoding/json"
	"io"
	"sync"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// A source can open only the URLs from its own authenticated manifest.
// Changes to the selected policy invalidate the binding.
type nativeState struct {
	mu         sync.Mutex
	generation uint64
	policy     string
	sizes      map[string]int64
}

func digestPolicy(p *verify.NativePolicy) string {
	raw, _ := json.Marshal(p)
	return verify.Digest(raw)
}
func (s *nativeState) begin() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	s.sizes = nil
	return s.generation
}
func (s *nativeState) bind(generation uint64, m verify.Manifest, p *verify.NativePolicy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != generation {
		return verify.Failure{Code: verify.SessionStale}
	}
	s.policy = digestPolicy(p)
	s.sizes = map[string]int64{m.URL: m.Size}
	for _, d := range m.Deltas {
		s.sizes[d.URL] = d.Size
	}
	return nil
}
func (s *nativeState) length(addr string, p *verify.NativePolicy) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if digestPolicy(p) != s.policy {
		return 0
	}
	return s.sizes[addr]
}

type boundedArchive struct {
	io.Reader
	io.Closer
}
