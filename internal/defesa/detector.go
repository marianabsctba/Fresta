// Package defesa reúne os controles avaliados contra o canal acústico. Os controles físicos
// (filtro de saída, limite de volume, interferência e mascaramento) moram no cenário da sala;
// aqui fica o detector, que escuta o ambiente e dá uma pontuação de suspeita.
package defesa

import (
	"math"

	"fresta/internal/dsp"
)

// Pontuacao do detector para uma gravação.
type Pontuacao struct {
	// Ultrassom: maior fração de quadros, numa janela de 1 s, com tom saliente entre 17 e 21,5 kHz.
	Ultrassom float64
	// Tonal: maior taxa (por segundo, numa janela de 2 s) de trilhas tonais curtas entre
	// 300 Hz e 12 kHz. MFSK produz muitos tons que nascem e morrem em poucas dezenas de ms;
	// música e voz produzem trilhas mais longas.
	Tonal float64
}

const (
	tamQuadro   = 1024
	saltoQuadro = 512
	saliencia   = 15.0 // dB acima do piso local para contar como tom
	raioPiso    = 24   // bins de cada lado para estimar o piso
	vidaCurta   = 5    // quadros: trilhas até esse tamanho contam como curtas
)

// Analisar calcula as pontuações. É de propósito um detector simples, sem aprendizado de
// máquina: a pergunta da tese é o que um controle barato consegue pegar.
func Analisar(x []float32, taxa float64) Pontuacao {
	quadros := (len(x)-tamQuadro)/saltoQuadro + 1
	if quadros < 2 {
		return Pontuacao{}
	}
	bins := tamQuadro / 2
	bin := func(f float64) int { return int(math.Round(f * tamQuadro / taxa)) }
	uA, uB := bin(17000), min(bin(21500), bins-2)
	tA, tB := max(1, bin(300)), min(bin(12000), bins-2)

	hann := make([]float64, tamQuadro)
	for i := range hann {
		hann[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/tamQuadro)
	}
	buf := make([]complex128, tamQuadro)
	db := make([]float64, bins)
	soma := make([]float64, bins+1)
	pico := make([]bool, bins)
	vida := make([]int, bins)
	nova := make([]int, bins)
	ativoU := make([]bool, quadros)
	curtas := make([]int, quadros)

	for q := 0; q < quadros; q++ {
		o := q * saltoQuadro
		for i := 0; i < tamQuadro; i++ {
			buf[i] = complex(float64(x[o+i])*hann[i], 0)
		}
		dsp.FFT(buf, false)
		for k := 0; k < bins; k++ {
			re, im := real(buf[k]), imag(buf[k])
			db[k] = 10 * math.Log10(re*re+im*im+1e-30)
			soma[k+1] = soma[k] + db[k]
		}
		for k := 0; k < bins; k++ {
			pico[k] = false
			if k < 1 || k > bins-2 || db[k] < db[k-1] || db[k] < db[k+1] {
				continue
			}
			a, b := max(0, k-raioPiso), min(bins, k+raioPiso+1)
			c, e := max(0, k-2), min(bins, k+3)
			cont := (b - a) - (e - c)
			if cont <= 0 {
				continue
			}
			piso := ((soma[b] - soma[a]) - (soma[e] - soma[c])) / float64(cont)
			pico[k] = db[k]-piso > saliencia
		}
		for k := uA; k <= uB; k++ {
			if pico[k] {
				ativoU[q] = true
				break
			}
		}
		// Trilhas tonais: um pico continua a trilha de um vizinho (±1 bin) do quadro anterior.
		for k := tA; k <= tB; k++ {
			if vida[k] > 0 && !pico[k-1] && !pico[k] && !pico[k+1] && vida[k] <= vidaCurta {
				curtas[q]++
			}
		}
		for k := tA; k <= tB; k++ {
			nova[k] = 0
			if pico[k] {
				nova[k] = 1 + max(vida[k-1], vida[k], vida[k+1])
			}
		}
		copy(vida[tA:tB+1], nova[tA:tB+1])
	}

	var p Pontuacao
	porSeg := taxa / saltoQuadro
	jU := max(1, int(math.Round(porSeg)))
	jT := max(1, int(math.Round(2*porSeg)))
	cU, cT := 0, 0
	for q := 0; q < quadros; q++ {
		if ativoU[q] {
			cU++
		}
		cT += curtas[q]
		if q >= jU && ativoU[q-jU] {
			cU--
		}
		if q >= jT {
			cT -= curtas[q-jT]
		}
		p.Ultrassom = math.Max(p.Ultrassom, float64(cU)/float64(min(q+1, jU)))
		if q+1 >= min(jT, quadros) {
			p.Tonal = math.Max(p.Tonal, float64(cT)/(float64(min(q+1, jT))/porSeg))
		}
	}
	return p
}
