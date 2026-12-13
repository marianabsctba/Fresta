package defesa

import (
	"math"
	"math/rand/v2"
)

// Sons legítimos que um computador ou uma sala produzem. Servem para medir falso positivo:
// um detector que dispara com música ou com a sala de reunião não serve para operar.
// São sintéticos e reprodutíveis; a validação com gravações reais é etapa posterior.

// Benignos lista os geradores na ordem do relatório.
var Benignos = []struct {
	ID, Nome string
	Gerar    func(taxa, dur float64, r *rand.Rand) []float32
}{
	{"silencio", "só o ambiente", Silencio},
	{"voz", "voz (reunião, vídeo)", Voz},
	{"musica", "música", Musica},
	{"notificacao", "notificações e teclado", Notificacao},
	{"beacon", "beacon ultrassônico legítimo (sala de reunião)", Beacon},
}

func Silencio(taxa, dur float64, r *rand.Rand) []float32 {
	return make([]float32, int(dur*taxa))
}

func normalizar(x []float64) []float32 {
	pico := 0.0
	for _, v := range x {
		pico = math.Max(pico, math.Abs(v))
	}
	if pico == 0 {
		pico = 1
	}
	y := make([]float32, len(x))
	for i, v := range x {
		y[i] = float32(0.9 * v / pico)
	}
	return y
}

func midi(n float64) float64 { return 440 * math.Pow(2, (n-69)/12) }

// nota soma uma nota com harmônicos que decaem, com ataque curto e decaimento.
func nota(x []float64, taxa, ini, dur, f, amp float64, harmonicos int) {
	a := int(ini * taxa)
	n := int(dur * taxa)
	ataque := 0.01 * taxa
	for h := 1; h <= harmonicos; h++ {
		fh := f * float64(h)
		if fh > 0.45*taxa {
			break
		}
		ah := amp / float64(h)
		w := 2 * math.Pi * fh / taxa
		for i := 0; i < n && a+i < len(x); i++ {
			env := math.Exp(-3 * float64(i) / float64(n))
			if float64(i) < ataque {
				env *= float64(i) / ataque
			}
			if i > n-int(0.01*taxa) {
				env *= float64(n-i) / (0.01 * taxa)
			}
			x[a+i] += ah * env * math.Sin(w*float64(i))
		}
	}
}

// Musica: acordes sustentados e uma melodia com notas rápidas (o pior caso para o detector).
func Musica(taxa, dur float64, r *rand.Rand) []float32 {
	x := make([]float64, int(dur*taxa))
	escala := []float64{0, 2, 4, 5, 7, 9, 11}
	tom := 57 + float64(r.IntN(7))
	for t := 0.0; t < dur; {
		d := 0.5 + 0.5*r.Float64()
		raiz := escala[r.IntN(7)]
		for _, intervalo := range []float64{0, 4, 7} {
			nota(x, taxa, t, d, midi(tom-12+raiz+intervalo), 0.25, 8)
		}
		t += d
	}
	for t := 0.0; t < dur; {
		d := 0.08 + 0.2*r.Float64()
		grau := escala[r.IntN(7)] + 12*float64(r.IntN(2))
		nota(x, taxa, t, d, midi(tom+grau), 0.4, 6)
		t += d
	}
	return normalizar(x)
}

// Voz: pulsos glotais com entonação, harmônicos moldados por formantes e sílabas de ~4 por segundo.
func Voz(taxa, dur float64, r *rand.Rand) []float32 {
	n := int(dur * taxa)
	x := make([]float64, n)
	f0base := 110.0
	if r.IntN(2) == 1 {
		f0base = 200
	}
	fases := make([]float64, 60)
	var f1, f2, f3 float64 = 500, 1500, 2500
	silabaFim, env, alvo := 0, 0.0, 0.0
	deriva := 0.0
	for i := 0; i < n; i++ {
		if i >= silabaFim {
			d := 0.12 + 0.18*r.Float64()
			silabaFim = i + int(d*taxa)
			f1 = 300 + 500*r.Float64()
			f2 = 900 + 1400*r.Float64()
			f3 = 2400 + 400*r.Float64()
			alvo = 1
			if r.Float64() < 0.2 {
				alvo = 0 // pausa
			}
		}
		env += (alvo - env) * 0.002
		if silabaFim-i < int(0.03*taxa) {
			env *= 0.999
		}
		deriva += (r.Float64() - 0.5) * 0.0005
		deriva = math.Max(-0.2, math.Min(0.2, deriva))
		f0 := f0base * (1 + deriva + 0.08*math.Sin(2*math.Pi*1.3*float64(i)/taxa))
		s := 0.0
		for h := 1; h < len(fases); h++ {
			fh := f0 * float64(h)
			if fh > 5000 {
				break
			}
			fases[h] += 2 * math.Pi * fh / taxa
			g := 0.0
			for _, fm := range []float64{f1, f2, f3} {
				u := math.Log2(fh / fm)
				g += math.Exp(-u * u / 0.02)
			}
			s += (g + 0.05) / math.Sqrt(float64(h)) * math.Sin(fases[h])
		}
		x[i] = env * s
		// Fricativas: chiado curto de vez em quando.
		if env > 0.5 && silabaFim-i < int(0.05*taxa) && r.Float64() < 0.5 {
			x[i] += 0.3 * r.NormFloat64()
		}
	}
	return normalizar(x)
}

// Notificacao: bipes de dois tons e cliques de teclado.
func Notificacao(taxa, dur float64, r *rand.Rand) []float32 {
	x := make([]float64, int(dur*taxa))
	for t := 0.3; t < dur-0.3; t += 1.2 + r.Float64() {
		nota(x, taxa, t, 0.1, 880, 0.5, 2)
		nota(x, taxa, t+0.1, 0.12, 1320, 0.5, 2)
	}
	for t := 0.0; t < dur; t += 0.08 + 0.25*r.Float64() {
		a := int(t * taxa)
		for i := 0; i < int(0.004*taxa) && a+i < len(x); i++ {
			x[a+i] += 0.4 * r.NormFloat64() * math.Exp(-float64(i)/(0.001*taxa))
		}
	}
	return normalizar(x)
}

// Beacon: rajada FSK ultrassônica de 200 ms a cada segundo, como os sinais de proximidade
// que sistemas de sala de reunião emitem para o celular achar a sala.
func Beacon(taxa, dur float64, r *rand.Rand) []float32 {
	x := make([]float64, int(dur*taxa))
	if 0.45*taxa < 19500 {
		return normalizar(x)
	}
	for t := 0.2; t < dur-0.3; t += 1 {
		for b := 0; b < 10; b++ {
			f := 18600.0
			if r.IntN(2) == 1 {
				f = 19200
			}
			a := int((t + float64(b)*0.02) * taxa)
			m := int(0.02 * taxa)
			for i := 0; i < m && a+i < len(x); i++ {
				env := math.Sin(math.Pi * float64(i) / float64(m))
				x[a+i] += env * math.Sin(2*math.Pi*f*float64(i)/taxa)
			}
		}
	}
	return normalizar(x)
}
