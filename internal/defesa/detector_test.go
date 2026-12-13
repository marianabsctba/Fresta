package defesa

import (
	"math/rand/v2"
	"testing"

	"fresta/internal/acustico"
	"fresta/internal/sala"
)

func ouvir(onda []float32, semente uint64) Pontuacao {
	c := sala.Padrao()
	c.Mic = sala.MicMedicao
	c.Semente = semente
	return Analisar(sala.Propagar(onda, c), c.TaxaRx)
}

func TestDetectorSeparaUltrassomDoSilencio(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	carga := make([]byte, 128)
	for i := range carga {
		carga[i] = byte(r.IntN(256))
	}
	onda, _ := acustico.GerarOnda("ultrassom", carga, 48000)
	p := ouvir(onda, 3)
	q := ouvir(Silencio(48000, 5, r), 3)
	t.Logf("ultrassom: %+v  silêncio: %+v", p, q)
	if p.Ultrassom < 0.5 || q.Ultrassom > 0.1 {
		t.Fatal("o detector não separou o ultrassom do silêncio")
	}
}

func TestPontuacoesDoCorpus(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	for _, b := range Benignos {
		t.Logf("%-12s %+v", b.ID, ouvir(b.Gerar(48000, 6, r), 5))
	}
	carga := make([]byte, 256)
	for _, id := range acustico.OrdemModos {
		onda, _ := acustico.GerarOnda(id, carga, 48000)
		t.Logf("%-12s %+v", id, ouvir(onda, 5))
	}
}
