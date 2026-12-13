package bancada

import "testing"

func BenchmarkEnsaio(b *testing.B) {
	lista := Montar(1, map[string]bool{"limite_volume": true})
	for i := 0; i < b.N; i++ {
		Executar(lista[(i%3)*4])
	}
}
