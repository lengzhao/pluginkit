package manager

import (
	"testing"
)

func BenchmarkManagerServiceConstruction(b *testing.B) {
	for _, mode := range []string{"empty", "document"} {
		b.Run(mode, func(b *testing.B) {
			cfg := serviceConfig{Addr: "127.0.0.1:0"}
			if mode == "document" {
				cfg.RootID = "main"
				cfg.InitialYAML = []byte("main: {use: missing, config: {n: 9007199254740993}}")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := newService(cfg); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
