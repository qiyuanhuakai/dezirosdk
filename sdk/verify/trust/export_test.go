package trust

import "testing"

// TaggedFixture is restricted to tests and always generates disposable keys.
func TaggedFixture(t *testing.T, archive []byte, revision string) (Config, Bundle) {
	t.Helper()
	k := keys(t)
	return config(t, k), makeWithBinding(t, k, [3]int64{1, 1, 1}, string(archive), []string{testTarget}, func(b *Binding) {
		b.Revision = revision
	}, "v1.0.0")
}

// PortableFixture is visible only to the black-box adapter tests.
func PortableFixture(t *testing.T) (Config, Bundle, Bundle) {
	t.Helper()
	k := keys(t)
	return config(t, k), makeBundle(t, k, [3]int64{1, 1, 1}, "hello", "v1.0.0"), makeBundle(t, k, [3]int64{2, 2, 2}, "updated", "v2.0.0")
}
