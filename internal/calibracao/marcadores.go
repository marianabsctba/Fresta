package calibracao

import (
	"math"

	"fresta/internal/optico"
)

// Imagem RGB de 8 bits, linha a linha.
type Imagem struct {
	Pix  []byte
	L, A int
}

// Marcadores: quatro quadrados magenta fora da área de transmissão, centrados nestas
// coordenadas da tela simulada (192 x 108). A página de transmissão desenha nos mesmos lugares.
var Marcadores = [4][2]float64{{-7, -7}, {199, -7}, {-7, 115}, {199, 115}}

// LadoMarcador em pixels da tela simulada.
const LadoMarcador = 10

func magenta(r, g, b byte) bool {
	mn := min(r, b)
	return r > 110 && b > 100 && float64(g) < 0.6*float64(mn) && int(mn)-int(g) > 50
}

// AcharMarcadores acha os quatro marcadores magenta (um por quadrante em torno do centro de
// todos eles) e devolve a homografia da tela simulada para a imagem.
func AcharMarcadores(img Imagem) (*Homografia, bool) {
	var sx, sy, n float64
	for y := 0; y < img.A; y++ {
		for x := 0; x < img.L; x++ {
			i := 3 * (y*img.L + x)
			if magenta(img.Pix[i], img.Pix[i+1], img.Pix[i+2]) {
				sx += float64(x)
				sy += float64(y)
				n++
			}
		}
	}
	if n < 16 {
		return nil, false
	}
	cx, cy := sx/n, sy/n
	var q [4][3]float64 // soma x, soma y, contagem por quadrante
	for y := 0; y < img.A; y++ {
		for x := 0; x < img.L; x++ {
			i := 3 * (y*img.L + x)
			if !magenta(img.Pix[i], img.Pix[i+1], img.Pix[i+2]) {
				continue
			}
			k := 0
			if float64(x) > cx {
				k++
			}
			if float64(y) > cy {
				k += 2
			}
			q[k][0] += float64(x) + 0.5
			q[k][1] += float64(y) + 0.5
			q[k][2]++
		}
	}
	var destino [4][2]float64
	for k := range q {
		if q[k][2] < 4 {
			return nil, false
		}
		destino[k] = [2]float64{q[k][0] / q[k][2], q[k][1] / q[k][2]}
	}
	h, ok := HomografiaDe(Marcadores, destino)
	return h, ok
}

// Homografia projetiva 3 x 3 (h[8] = 1).
type Homografia [9]float64

// Aplicar leva (x, y) da origem ao destino.
func (h *Homografia) Aplicar(x, y float64) (float64, float64) {
	w := h[6]*x + h[7]*y + h[8]
	return (h[0]*x + h[1]*y + h[2]) / w, (h[3]*x + h[4]*y + h[5]) / w
}

// HomografiaDe resolve a homografia que leva os 4 pontos de origem aos 4 de destino.
func HomografiaDe(o, d [4][2]float64) (*Homografia, bool) {
	var A [8][9]float64
	for i := 0; i < 4; i++ {
		x, y, u, v := o[i][0], o[i][1], d[i][0], d[i][1]
		A[2*i] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		A[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	for c := 0; c < 8; c++ {
		p := c
		for r := c + 1; r < 8; r++ {
			if math.Abs(A[r][c]) > math.Abs(A[p][c]) {
				p = r
			}
		}
		if math.Abs(A[p][c]) < 1e-12 {
			return nil, false
		}
		A[c], A[p] = A[p], A[c]
		for r := 0; r < 8; r++ {
			if r == c {
				continue
			}
			f := A[r][c] / A[c][c]
			for k := c; k < 9; k++ {
				A[r][k] -= f * A[c][k]
			}
		}
	}
	var h Homografia
	for i := 0; i < 8; i++ {
		h[i] = A[i][8] / A[i][i]
	}
	h[8] = 1
	return &h, true
}

// Endireitar amostra a imagem em cada pixel da tela simulada (luma, 0 a 255).
func Endireitar(img Imagem, h *Homografia) []float32 {
	out := make([]float32, optico.PixelsTela)
	for vy := 0; vy < optico.AlturaTela; vy++ {
		for vx := 0; vx < optico.LarguraTela; vx++ {
			x, y := h.Aplicar(float64(vx)+0.5, float64(vy)+0.5)
			out[vy*optico.LarguraTela+vx] = float32(luma(img, x-0.5, y-0.5))
		}
	}
	return out
}

func luma(img Imagem, x, y float64) float64 {
	x = math.Max(0, math.Min(float64(img.L)-1.001, x))
	y = math.Max(0, math.Min(float64(img.A)-1.001, y))
	x0, y0 := int(x), int(y)
	fx, fy := x-float64(x0), y-float64(y0)
	l := func(xx, yy int) float64 {
		i := 3 * (yy*img.L + xx)
		return 0.2126*float64(img.Pix[i]) + 0.7152*float64(img.Pix[i+1]) + 0.0722*float64(img.Pix[i+2])
	}
	a := l(x0, y0)*(1-fx) + l(x0+1, y0)*fx
	b := l(x0, y0+1)*(1-fx) + l(x0+1, y0+1)*fx
	return a*(1-fy) + b*fy
}
