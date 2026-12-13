package calibracao

import (
	"math"
	"testing"

	"fresta/internal/optico"
)

// filmar fabrica quadros de vídeo (640 x 360) com a tela vista em perspectiva: fundo escuro,
// a área de transmissão e os quatro marcadores magenta, como a página real desenha.
func filmar(t *testing.T, m optico.Modo, semente uint64) []optico.QuadroCamera {
	carga := Carga(semente, TamanhoTela)
	tx, err := optico.NovaTransmissao(m, carga)
	if err != nil {
		t.Fatal(err)
	}
	ren := optico.NovoRenderizador(tx, "estatico", 5, 0.5)
	// Tela de lado e girada: cantos da área virtual (incluindo a margem dos marcadores).
	origem := [4][2]float64{{-12, -12}, {204, -12}, {-12, 120}, {204, 120}}
	destino := [4][2]float64{{90, 40}, {560, 70}, {110, 320}, {540, 300}}
	h, _ := HomografiaDe(origem, destino)
	inv, _ := HomografiaDe(destino, origem)
	_ = h
	dur := 0.5 + tx.Duracao() + 0.5
	var qs []optico.QuadroCamera
	img := Imagem{make([]byte, 640*360*3), 640, 360}
	for j := 0; float64(j)/30 < dur; j++ {
		quadro := ren.Quadro(int(float64(j) / 30 * optico.Atualizacao))
		for y := 0; y < 360; y++ {
			for x := 0; x < 640; x++ {
				vx, vy := inv.Aplicar(float64(x)+0.5, float64(y)+0.5)
				var r, g, b byte = 20, 20, 20
				if vx >= 0 && vy >= 0 && vx < optico.LarguraTela && vy < optico.AlturaTela {
					l := quadro[int(vy)*optico.LarguraTela+int(vx)]
					v := byte(255 * math.Pow(float64(l), 1/2.2))
					r, g, b = v, v, v
				}
				for _, mk := range Marcadores {
					if math.Abs(vx-mk[0]) < LadoMarcador/2 && math.Abs(vy-mk[1]) < LadoMarcador/2 {
						r, g, b = 230, 40, 220
					}
				}
				i := 3 * (y*640 + x)
				img.Pix[i], img.Pix[i+1], img.Pix[i+2] = r, g, b
			}
		}
		hh, ok := AcharMarcadores(img)
		if !ok {
			t.Fatalf("quadro %d: marcadores não achados", j)
		}
		qs = append(qs, optico.QuadroCamera{Pix: Endireitar(img, hh), L: optico.LarguraTela, A: optico.AlturaTela, T: float64(j) / 30})
	}
	return qs
}

func TestVideoComPerspectiva(t *testing.T) {
	for _, id := range []string{"grade", "sutil"} {
		m := optico.Modos[id]
		r := CompararTela(m, filmar(t, m, 7), 1.0/30, 7, "")
		if !r.Sucesso {
			t.Fatalf("%s: etapa %s, erro %.3f", id, r.Etapa, r.Erro)
		}
	}
}

func TestHomografiaIdaEVolta(t *testing.T) {
	o := [4][2]float64{{0, 0}, {10, 0}, {0, 10}, {10, 10}}
	d := [4][2]float64{{3, 4}, {50, 8}, {6, 40}, {45, 52}}
	h, ok := HomografiaDe(o, d)
	if !ok {
		t.Fatal("sem solução")
	}
	for i := range o {
		x, y := h.Aplicar(o[i][0], o[i][1])
		if math.Abs(x-d[i][0]) > 1e-6 || math.Abs(y-d[i][1]) > 1e-6 {
			t.Fatalf("ponto %d: %.3f %.3f", i, x, y)
		}
	}
}
