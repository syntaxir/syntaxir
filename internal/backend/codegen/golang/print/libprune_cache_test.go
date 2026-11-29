package print

import (
	"bytes"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// pruneFixture returns the library of TestPruneLib, the roots and the api of its parser.
func pruneFixture() ([]libFile, [][]byte, [][]byte) {
	files := []libFile{{"lib.go", []byte(strings.Replace(pruneSrc, usedFeaturesDecl, "", 1))}, {"features.go", []byte("package libgo\n\n" + usedFeaturesDecl)}}
	roots := [][]byte{[]byte("package p\nvar p rt.Parser\nfunc f() { p.Run() }\n"), []byte("package p\ntype Document = rt.Document\n")}
	return files, roots, roots[1:]
}

// uncachedPrune prunes without pruneCache: the analysis and the shake of pruneLib.
func uncachedPrune(t *testing.T, files []libFile, fs common.FeatureSet, roots, api [][]byte) []libFile {
	t.Helper()
	a, err := analysisOf(files, libDigest(files), fs)
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.shake(roots, api)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// resetPruneCache empties pruneCache for the test that follows.
func resetPruneCache() {
	pruneCache.mu.Lock()
	defer pruneCache.mu.Unlock()
	pruneCache.m, pruneCache.lru = nil, nil
}

func sameFiles(a, b []libFile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].name != b[i].name || !bytes.Equal(a[i].data, b[i].data) {
			return false
		}
	}
	return true
}

// TestPruneLibCacheMatchesUncached checks that a pruning served from pruneCache is the pruning
// computed without it, and that changing a returned pruning does not change the next one.
func TestPruneLibCacheMatchesUncached(t *testing.T) {
	resetPruneCache()
	files, roots, api := pruneFixture()
	fs := common.FeatureSet(common.FeatureDocument)
	want := uncachedPrune(t, files, fs, roots, api)
	first, err := pruneLib(files, fs, roots, api)
	if err != nil {
		t.Fatal(err)
	}
	if !sameFiles(first, want) {
		t.Fatalf("the first pruning differs from the uncached one:\n%s", first[0].data)
	}
	first[0].data[0] = 'X'
	second, err := pruneLib(files, fs, roots, api)
	if err != nil {
		t.Fatal(err)
	}
	if !sameFiles(second, want) {
		t.Fatalf("the cache returned a pruning that a caller had changed:\n%s", second[0].data)
	}
	pruneCache.mu.Lock()
	n := len(pruneCache.m)
	pruneCache.mu.Unlock()
	if n != 1 {
		t.Fatalf("the cache holds %d prunings, want 1", n)
	}
}

// TestPruneLibCacheKeysEveryInput checks that prunings of inputs that differ in the features, the
// roots, the api or the library never share an entry. Dropping one field from pruneKey makes a
// pruning return the entry of another one and fails here.
func TestPruneLibCacheKeysEveryInput(t *testing.T) {
	resetPruneCache()
	files, roots, api := pruneFixture()
	edited := []libFile{{"lib.go", []byte(strings.Replace(pruneSrc, "p.n = 4", "p.n = 5", 1))}, files[1]}
	otherRoots := [][]byte{[]byte("package p\nvar p rt.Parser\nfunc g() { p.Run() }\n")}
	cases := []struct {
		name  string
		files []libFile
		fs    common.FeatureSet
		roots [][]byte
		api   [][]byte
	}{
		{"features document", files, common.FeatureSet(common.FeatureDocument), roots, api},
		{"features all", files, common.FeatureSet(common.AllFeatures), roots, api},
		{"roots", files, common.FeatureSet(common.FeatureDocument), otherRoots, api},
		{"api", files, common.FeatureSet(common.FeatureDocument), roots, nil},
		{"library", edited, common.FeatureSet(common.FeatureDocument), roots, api},
	}
	// Every case first: each must match its own uncached pruning, not an entry of an earlier case.
	for _, c := range cases {
		want := uncachedPrune(t, c.files, c.fs, c.roots, c.api)
		got, err := pruneLib(c.files, c.fs, c.roots, c.api)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !sameFiles(got, want) {
			t.Errorf("%s: the pruning shares an entry with another input:\n%s", c.name, got[0].data)
		}
	}
	// Then the same cases again, served from the cache: still their own prunings.
	for _, c := range cases {
		want := uncachedPrune(t, c.files, c.fs, c.roots, c.api)
		got, err := pruneLib(c.files, c.fs, c.roots, c.api)
		if err != nil {
			t.Fatalf("%s (cached): %v", c.name, err)
		}
		if !sameFiles(got, want) {
			t.Errorf("%s (cached): the cached pruning differs from its own:\n%s", c.name, got[0].data)
		}
	}
}

// TestPruneLibCacheIsBounded checks that the cache never holds more than pruneCacheSize prunings.
func TestPruneLibCacheIsBounded(t *testing.T) {
	resetPruneCache()
	files, roots, api := pruneFixture()
	for i := 0; i < pruneCacheSize+8; i++ {
		fs := common.FeatureSet(uint32(i + 1))
		if _, err := pruneLib(files, fs, roots, api); err != nil {
			t.Fatal(err)
		}
	}
	pruneCache.mu.Lock()
	defer pruneCache.mu.Unlock()
	if n := len(pruneCache.m); n != pruneCacheSize {
		t.Fatalf("the cache holds %d prunings, want %d", n, pruneCacheSize)
	}
}

// TestPruneLibCacheConcurrent prunes the same and different inputs from several goroutines; under
// the race detector it checks the locking of pruneCache.
func TestPruneLibCacheConcurrent(t *testing.T) {
	resetPruneCache()
	files, roots, api := pruneFixture()
	fs := common.FeatureSet(common.FeatureDocument)
	want := uncachedPrune(t, files, fs, roots, api)
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 4; i++ {
				f := common.FeatureSet(common.FeatureDocument)
				if (g+i)%2 == 0 {
					f = common.FeatureSet(common.AllFeatures)
				}
				got, err := pruneLib(files, f, roots, api)
				if err != nil {
					errs <- err.Error()
					return
				}
				if f == fs && !sameFiles(got, want) {
					errs <- "a concurrent pruning differs from the uncached one"
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
