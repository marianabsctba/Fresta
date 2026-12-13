package acustico

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestIdaEVoltaSemSala(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	carga := make([]byte, 300)
	for i := range carga {
		carga[i] = byte(r.IntN(256))
	}
	for _, taxa := range []float64{44100, 48000} {
		for _, id := range OrdemModos {
			onda, err := GerarOnda(id, carga, taxa)
			if err != nil {
				t.Fatal(err)
			}
			// Silêncio antes e depois, com um pouco de ruído.
			x := make([]float32, len(onda)+int(taxa))
			for i := range x {
				x[i] = float32(0.001 * r.NormFloat64())
			}
			ini := int(0.37 * taxa)
			for i, v := range onda {
				x[ini+i] += 0.3 * v
			}
			res := Receber(x, taxa, nil)
			if res.Etapa != "ok" || res.Modo != id || !bytes.Equal(res.Carga, carga) {
				t.Fatalf("%s a %.0f Hz: etapa %s, modo %s", id, taxa, res.Etapa, res.Modo)
			}
		}
	}
}
