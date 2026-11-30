package build

import (
	"math/rand"
	"reflect"
	"runtime"
	"testing"
)

func scanAlias(live, candidates []*managedRecord, value any) aliasSource {
	for _, r := range live {
		if originalSameObject(value, r.value) {
			return aliasLive
		}
	}
	for _, r := range candidates {
		if originalSameObject(value, r.value) {
			return aliasCandidate
		}
	}
	return aliasNone
}
func aliasPool() []any {
	a, b := new(int), new(int)
	var nilInt *int
	return []any{nil, a, b, identityPointer(a), nilInt, (*string)(nil), new(struct{}), 1, map[string]int{}, []int{1}, func() {}, make(chan int), reflectOpaque(a)}
}
func reflectOpaque(p *int) any { return reflect.ValueOf(p).UnsafePointer() }
func checkAliasSequence(t *testing.T, data []byte) {
	t.Helper()
	pool := aliasPool()
	var live, candidates []*managedRecord
	split := 0
	if len(data) > 0 {
		split = int(data[0]) % (len(data) + 1)
	}
	for _, b := range data[:split] {
		live = append(live, &managedRecord{value: pool[int(b)%len(pool)]})
	}
	var index aliasIndex
	for i, b := range data[split:] {
		value := pool[int(b)%len(pool)]
		want := scanAlias(live, candidates, value)
		if got := index.lookup(value, live); got != want {
			t.Fatalf("step %d: got %v want %v data=%v", i, got, want, data)
		}
		if want == aliasNone {
			r := &managedRecord{value: value}
			candidates = append(candidates, r)
			index.addCandidate(r)
		}
	}
	// Force GC while entries (and therefore their borrowed records) remain live.
	runtime.GC()
	for key, entry := range index {
		got, ok := objectKey(entry.record.value)
		if !ok || got != key {
			t.Fatal("entry lost record identity")
		}
	}
	runtime.KeepAlive(index)
}
func TestAliasIndexMatchesScan(t *testing.T) {
	for _, data := range [][]byte{{}, {0, 1, 1}, {1, 1, 1}, {2, 1, 2, 1, 2, 3}, {0, 4, 4, 5, 5, 6, 6, 8, 8, 9, 9}} {
		checkAliasSequence(t, data)
	}
	r := rand.New(rand.NewSource(91))
	for i := 0; i < 100; i++ {
		data := make([]byte, r.Intn(80))
		r.Read(data)
		checkAliasSequence(t, data)
	}
}
func TestAliasIndexLazy(t *testing.T) {
	var index aliasIndex
	for _, v := range []any{nil, 1, new(struct{}), map[string]int{}, []int{1}} {
		if index.lookup(v, nil) != aliasNone {
			t.Fatal("invalid key matched")
		}
		index.addCandidate(&managedRecord{value: v})
		if index != nil {
			t.Fatal("allocated for invalid identity")
		}
	}
	p := new(int)
	r := &managedRecord{value: p}
	if index.lookup(p, []*managedRecord{r}) != aliasLive {
		t.Fatal("did not seed live")
	}
	k, _ := objectKey(p)
	if index[k].record != r {
		t.Fatal("did not retain borrowed record")
	}
	q := new(int)
	c := &managedRecord{value: q}
	if index.lookup(q, nil) != aliasNone {
		t.Fatal("new candidate matched")
	}
	index.addCandidate(c)
	if index.lookup(q, nil) != aliasCandidate {
		t.Fatal("candidate missing")
	}
	if index[k].source != aliasLive {
		t.Fatal("live priority lost")
	}
}
func FuzzAliasIndexMatchesScan(f *testing.F) {
	for _, d := range [][]byte{{0, 1, 1}, {1, 1, 1}, {2, 4, 5, 4, 6, 8, 9}} {
		f.Add(d)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256 {
			data = data[:256]
		}
		checkAliasSequence(t, data)
	})
}
