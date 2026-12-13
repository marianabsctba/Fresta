package optico

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func carga(n int, s uint64) []byte {
	r := rand.New(rand.NewPCG(s, s))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	return b
}

func TestModosNaCenaPadrao(t *testing.T) {
	c := carga(64, 1)
	for _, id := range OrdemModos {
		m := Modos[id]
		tx, err := NovaTransmissao(m, c)
		if err != nil {
			t.Fatal(err)
		}
		cena := CenaPadrao()
		cena.PPM = 50
		qs := Filmar(tx, cena)
		r := Receber(m, qs, cena.Camera.Exposicao)
		t.Logf("%s: %.1f s, %d quadros, etapa %s", id, tx.Duracao(), len(qs), r.Etapa)
		if r.Etapa != "ok" || !bytes.Equal(r.Carga, c) {
			t.Fatalf("%s falhou: %s", id, r.Etapa)
		}
	}
}

func TestFiltroDePrivacidadeNoAngulo(t *testing.T) {
	c := carga(64, 2)
	m := Modos["sutil"]
	tx, _ := NovaTransmissao(m, c)
	cena := CenaPadrao()
	cena.Angulo = 50
	cena.FiltroPrivacidade = true
	r := Receber(m, Filmar(tx, cena), cena.Camera.Exposicao)
	if r.Etapa == "ok" {
		t.Fatal("a grade sutil passou pelo filtro de privacidade a 50 graus")
	}
}
