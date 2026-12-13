package defesa

import (
	"testing"

	"fresta/internal/optico"
)

func gravarSaida(tx optico.Transmissao, conteudo string, semente uint64, seg float64) [][]float32 {
	ren := optico.NovoRenderizador(tx, conteudo, semente, 0.5)
	n := int(seg * optico.Atualizacao)
	q := make([][]float32, n)
	for i := range q {
		q[i] = append([]float32(nil), ren.Quadro(i)...)
	}
	return q
}

func TestDetectorDeTela(t *testing.T) {
	carga := make([]byte, 64)
	for _, id := range optico.OrdemModos {
		tx, _ := optico.NovaTransmissao(optico.Modos[id], carga)
		t.Logf("%-10s %+v", id, AnalisarTela(gravarSaida(tx, "digitacao", 3, 8)))
	}
	for _, c := range optico.Conteudos {
		t.Logf("%-10s %+v", c.ID, AnalisarTela(gravarSaida(nil, c.ID, 3, 8)))
	}
}
