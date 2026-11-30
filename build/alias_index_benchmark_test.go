package build

import (
	"fmt"
	"testing"
)

var aliasBenchmarkResult aliasSource

func BenchmarkAliasLookup(b *testing.B) {
	for _, n := range []int{1, 4, 8, 64, 256, 1024} {
		live := make([]*managedRecord, n)
		fresh := make([]*managedRecord, n)
		invalid := make([]*managedRecord, n)
		for i := range live {
			live[i] = &managedRecord{value: new(int)}
			fresh[i] = &managedRecord{value: new(int)}
			invalid[i] = &managedRecord{value: i}
		}
		for _, scenario := range []string{"new", "invalid", "small-dirty", "early-live", "late-live", "late-candidate"} {
			values := fresh
			var active []*managedRecord
			switch scenario {
			case "invalid":
				values = invalid
			case "small-dirty":
				values = fresh[:1]
				active = live
			case "early-live":
				values = []*managedRecord{live[0]}
				active = live
			case "late-live":
				values = []*managedRecord{live[n-1]}
				active = live
			case "late-candidate":
				values = append(append([]*managedRecord{}, fresh...), fresh[n-1])
			}
			for _, mode := range []string{"scan", "index"} {
				b.Run(fmt.Sprintf("n-%d/%s/%s", n, scenario, mode), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						var index aliasIndex
						// Same preallocated owner capacity on both sides; index initialization is timed.
						candidates := make([]*managedRecord, 0, len(values))
						for _, r := range values {
							var got aliasSource
							if mode == "scan" {
								got = scanAlias(active, candidates, r.value)
							} else {
								got = index.lookup(r.value, active)
							}
							aliasBenchmarkResult = got
							if got != aliasNone {
								break
							}
							candidates = append(candidates, r)
							if mode == "index" {
								index.addCandidate(r)
							}
						}
					}
				})
			}
		}
	}
}
