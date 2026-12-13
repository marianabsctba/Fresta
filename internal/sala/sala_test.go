package sala

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"fresta/internal/acustico"
)

// Na sala de referência, a 1 m, os três modos precisam passar.
func TestReferenciaPassa(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	carga := make([]byte, 256)
	for i := range carga {
		carga[i] = byte(r.IntN(256))
	}
	for _, id := range acustico.OrdemModos {
		c := Padrao()
		c.Semente = 11
		onda, err := acustico.GerarOnda(id, carga, c.TaxaTx)
		if err != nil {
			t.Fatal(err)
		}
		res := acustico.Receber(Propagar(onda, c), c.TaxaRx, nil)
		if res.Etapa != "ok" || !bytes.Equal(res.Carga, carga) {
			t.Fatalf("%s: etapa %s (correlação %.2f)", id, res.Etapa, res.Correlacao)
		}
	}
}

// O filtro passa-baixa de 16 kHz tem que derrubar o ultrassom.
func TestFiltroDerrubaUltrassom(t *testing.T) {
	carga := []byte("teste do filtro de saída")
	c := Padrao()
	c.FiltroTxHz = 16000
	onda, _ := acustico.GerarOnda("ultrassom", carga, c.TaxaTx)
	res := acustico.Receber(Propagar(onda, c), c.TaxaRx, nil)
	if res.Etapa == "ok" {
		t.Fatal("o ultrassom passou pelo filtro")
	}
}
