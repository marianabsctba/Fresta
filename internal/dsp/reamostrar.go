package dsp

import "math"

// Interpolação de Lanczos com 8 lóbulos: preserva bem até perto de Nyquist, o que importa
// para o ultrassom (19 kHz amostrado a 48 kHz).
const (
	lancA   = 8
	lancRes = 512
)

var lancTab []float64

func init() {
	lancTab = make([]float64, 2*lancA*lancRes+2)
	for i := range lancTab {
		lancTab[i] = lanczos(float64(i)/lancRes - lancA)
	}
}

func sinc(u float64) float64 {
	if u == 0 {
		return 1
	}
	return math.Sin(math.Pi*u) / (math.Pi * u)
}

func lanczos(u float64) float64 {
	if math.Abs(u) >= lancA {
		return 0
	}
	return sinc(u) * sinc(u/lancA)
}

// Reamostrar lê x num relógio diferente: a amostra i da saída fica na posição (i-inicio)*fator
// da entrada. corte < 1 limita a banda quando a taxa de saída é menor.
func Reamostrar(x []float32, fator float64, inicio, n int, corte float64) []float32 {
	if corte <= 0 || corte > 1 {
		corte = 1
	}
	meia := int(math.Ceil(lancA / corte))
	y := make([]float32, n)
	for i := 0; i < n; i++ {
		t := float64(i-inicio) * fator
		if t < -float64(meia) || t > float64(len(x)+meia) {
			continue
		}
		b := int(math.Floor(t))
		s := 0.0
		for k := b - meia + 1; k <= b+meia; k++ {
			if k < 0 || k >= len(x) {
				continue
			}
			u := (t - float64(k)) * corte
			if u <= -lancA || u >= lancA {
				continue
			}
			idx := (u + lancA) * lancRes
			i0 := int(idx)
			fr := idx - float64(i0)
			w := lancTab[i0] + (lancTab[i0+1]-lancTab[i0])*fr
			s += float64(x[k]) * w
		}
		y[i] = float32(s * corte)
	}
	return y
}
