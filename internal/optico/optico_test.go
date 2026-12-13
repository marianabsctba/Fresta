package optico

import (
	"bytes"
	"math"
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

// TestGradeComReflexo imita o que o celular real mostrou: véu de reflexo (o preto vira cinza),
// um ponto de luz forte num canto e quadros com duas imagens misturadas. Os quadros de treino
// precisam dar conta.
func TestGradeComReflexo(t *testing.T) {
	carga := make([]byte, 64)
	for i := range carga {
		carga[i] = byte(i*37 + 11)
	}
	tx, _ := NovaTransmissao(Modos["grade"], carga)
	ren := NovoRenderizador(tx, "estatico", 5, 0.7)
	var qs []QuadroCamera
	for j := 0; float64(j)/30 < 0.7+tx.Duracao()+0.5; j++ {
		m := int(float64(j) / 30 * Atualizacao)
		a, b := ren.Quadro(m), ren.Quadro(m+4)
		pix := make([]float32, PixelsTela)
		for i := range pix {
			x, y := float64(i%LarguraTela), float64(i/LarguraTela)
			l := float64(a[i])
			if j%4 == 3 && y > 70 { // sensor linha a linha: metade de baixo já é o próximo quadro
				l = float64(b[i])
			}
			v := 255 * math.Pow(l, 1/2.2)
			v = 120 + 0.5*v                                                // véu: preto em 120, branco em 247
			v += 70 * math.Exp(-((x-150)*(x-150)+(y-25)*(y-25))/(2*30*30)) // ponto de luz
			pix[i] = float32(math.Min(255, v))
		}
		qs = append(qs, QuadroCamera{Pix: pix, L: LarguraTela, A: AlturaTela, T: float64(j) / 30})
	}
	r := Receber(Modos["grade"], qs, 1.0/60)
	if r.Etapa != "ok" || !bytes.Equal(r.Carga, carga) {
		t.Fatalf("etapa %s", r.Etapa)
	}
}
