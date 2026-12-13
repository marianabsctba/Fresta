package enlace

import (
	"bytes"
	"math/rand/v2"
	"testing"
)

func TestReedSolomonCorrigeErrosEApagamentos(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for rodada := 0; rodada < 300; rodada++ {
		k := 1 + r.IntN(191)
		p := 16 + 2*r.IntN(25)
		dados := make([]byte, k)
		for i := range dados {
			dados[i] = byte(r.IntN(256))
		}
		cod := Codificar(dados, p)
		erros := r.IntN(p/2 + 1)
		apag := r.IntN(p - 2*erros + 1)
		pos := r.Perm(len(cod))
		conf := make([]float64, len(cod))
		for i := range conf {
			conf[i] = 10
		}
		for _, i := range pos[:erros] {
			cod[i] ^= byte(1 + r.IntN(255))
		}
		for _, i := range pos[erros : erros+apag] {
			cod[i] ^= byte(1 + r.IntN(255))
		}
		var apagados []int
		apagados = append(apagados, pos[erros:erros+apag]...)
		got, _, err := Decodificar(cod, p, apagados)
		if err != nil || !bytes.Equal(got, dados) {
			t.Fatalf("rodada %d: k=%d p=%d erros=%d apagados=%d: %v", rodada, k, p, erros, apag, err)
		}
	}
}

func TestQuadroIdaEVolta(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, tam := range []int{1, 50, 191, 192, 1000, 5000} {
		carga := make([]byte, tam)
		for i := range carga {
			carga[i] = byte(r.IntN(256))
		}
		ar, err := BytesNoAr(carga, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(ar) != TotalNoAr(tam) {
			t.Fatalf("tamanho no ar %d, esperado %d", len(ar), TotalNoAr(tam))
		}
		conf := make([]float64, len(ar))
		for i := range conf {
			conf[i] = 1
		}
		// Estraga alguns bytes do corpo: a correção tem que dar conta.
		for i := 0; i < len(ar)/40; i++ {
			ar[CabNoAr+r.IntN(len(ar)-CabNoAr)] ^= 0x5a
		}
		cab, err := LerCabecalho(ar, conf)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := LerCorpo(ar[CabNoAr:], conf[CabNoAr:], cab)
		if err != nil || !bytes.Equal(got, carga) {
			t.Fatalf("tamanho %d: %v", tam, err)
		}
	}
}
