package acustico

import (
	"fmt"
	"math"
	"sync"

	"fresta/internal/dsp"
	"fresta/internal/enlace"
)

const (
	limiarSincronia = 0.28 // correlação normalizada mínima para aceitar a varredura
	ajusteRelogio   = 8    // símbolos entre ajustes de tempo
)

// Resultado de uma recepção.
type Resultado struct {
	Sincronizou bool
	Modo        string
	Correlacao  float64 // melhor correlação da varredura encontrada
	Inicio      int     // amostra onde a varredura começa
	Etapa       string  // ok, sem_sincronia, cabecalho, corpo ou sinal
	Carga       []byte
	Nibbles     []int // símbolos lidos, antes de qualquer correção
	Corrigidos  int
	Segundos    float64
}

// Receber procura a primeira transmissão na gravação e tenta decodificá-la.
// Com modos nil, procura todos os modos que cabem na taxa.
func Receber(x []float32, taxa float64, modos []string) Resultado {
	if modos == nil {
		modos = ModosPossiveis(taxa)
	}
	pos, c, id := sincronizar(x, taxa, modos)
	r := Resultado{Correlacao: c}
	if id == "" {
		r.Etapa = "sem_sincronia"
		return r
	}
	r.Sincronizou = true
	r.Modo = id
	r.Inicio = pos
	d := novoDemod(x, taxa, Modos[id], pos)
	total := d.modo.SimbolosCabecalho()
	var cab enlace.Cabecalho
	fase := "cabecalho"
	for k := 0; k < total; k++ {
		if !d.passo(k) || d.fracos > 40 {
			r.Etapa = "sinal"
			r.Nibbles = d.nib
			return r
		}
		if k == total-1 && fase == "cabecalho" {
			b, cf := d.bytes(0, enlace.CabNoAr)
			var err error
			cab, err = enlace.LerCabecalho(b, cf)
			if err != nil {
				r.Etapa = "cabecalho"
				r.Nibbles = d.nib
				return r
			}
			fase = "corpo"
			total += d.modo.SimbolosCorpo(cab.Tamanho)
		}
	}
	r.Nibbles = d.nib
	r.Segundos = (d.janela(total) - float64(pos)) / taxa
	g := enlace.Geo(cab.Tamanho)
	b, cf := d.bytes(2*enlace.CabNoAr, g.Total)
	carga, corr, err := enlace.LerCorpo(b, cf, cab)
	r.Corrigidos = corr
	if err != nil {
		r.Etapa = "corpo"
		return r
	}
	r.Etapa = "ok"
	r.Carga = carga
	return r
}

type modelo struct {
	H     []complex128
	norma float64
}

var modelos sync.Map // chave: modo e taxa

func pegarModelo(id string, taxa float64, M int) modelo {
	chave := fmt.Sprintf("%s|%g|%d", id, taxa, M)
	if m, ok := modelos.Load(chave); ok {
		return m.(modelo)
	}
	h := Modos[id].VarreduraOnda(taxa)
	H := make([]complex128, M)
	norma := 0.0
	for i, v := range h {
		H[i] = complex(float64(h[len(h)-1-i]), 0)
		norma += float64(v) * float64(v)
	}
	dsp.FFT(H, false)
	m := modelo{H, math.Sqrt(norma)}
	modelos.Store(chave, m)
	return m
}

// sincronizar correlaciona a gravação com a varredura de cada modo (FFT por blocos, sobreposição
// e descarte) e devolve a posição, a correlação normalizada e o modo da melhor varredura.
func sincronizar(x []float32, taxa float64, modos []string) (int, float64, string) {
	L := int(math.Round(Chirp * taxa))
	if len(x) < L {
		return 0, 0, ""
	}
	M := dsp.ProximaPotencia(2 * L)
	passo := M - L + 1
	soma := make([]float64, len(x)+1)
	for i, v := range x {
		soma[i+1] = soma[i] + float64(v)*float64(v)
	}
	ms := make([]modelo, len(modos))
	for i, id := range modos {
		ms[i] = pegarModelo(id, taxa, M)
	}
	melhorPos, melhorC, melhorID := 0, 0.0, ""
	X := make([]complex128, M)
	Y := make([]complex128, M)
	for cursor := 0; cursor+L <= len(x); cursor += passo {
		for i := range X {
			X[i] = 0
			if cursor+i < len(x) {
				X[i] = complex(float64(x[cursor+i]), 0)
			}
		}
		dsp.FFT(X, false)
		for k, m := range ms {
			for i := range Y {
				Y[i] = X[i] * m.H[i]
			}
			dsp.FFT(Y, true)
			for i := 0; i < passo && cursor+i+L <= len(x); i++ {
				e := soma[cursor+i+L] - soma[cursor+i]
				if e < 1e-14*float64(L) {
					continue
				}
				c := real(Y[i+L-1]) / (m.norma * math.Sqrt(e))
				if c > melhorC {
					melhorPos, melhorC, melhorID = cursor+i, c, modos[k]
				}
			}
		}
	}
	if melhorC < limiarSincronia {
		return 0, melhorC, ""
	}
	return melhorPos, melhorC, melhorID
}

type demod struct {
	x      []float32
	taxa   float64
	modo   Modo
	inicio int
	desvio float64
	n, d   int
	coef   []float64
	ema    []float64
	acum   [3]float64
	nib    []int
	conf   []float64
	fracos int
}

func novoDemod(x []float32, taxa float64, modo Modo, inicio int) *demod {
	d := &demod{
		x: x, taxa: taxa, modo: modo, inicio: inicio,
		n: int(math.Round(Janela * taxa)),
		d: max(1, int(math.Round(0.00025*taxa))),
	}
	d.coef = make([]float64, modo.Grupos*Tons)
	for g := 0; g < modo.Grupos; g++ {
		for v := 0; v < Tons; v++ {
			d.coef[g*Tons+v] = 2 * math.Cos(2*math.Pi*modo.Frequencia(g, v)/taxa)
		}
	}
	return d
}

func (d *demod) janela(k int) float64 {
	return float64(d.inicio) + (Chirp+Vao+float64(k)*Slot+InicioJanela)*d.taxa + d.desvio
}

// potencias roda Goertzel em todos os tons do modo.
func (d *demod) potencias(a int) []float64 {
	x := d.x[a : a+d.n]
	P := make([]float64, len(d.coef))
	for t, c := range d.coef {
		var s1, s2 float64
		for _, v := range x {
			s := float64(v) + c*s1 - s2
			s2 = s1
			s1 = s
		}
		P[t] = s1*s1 + s2*s2 - c*s1*s2
	}
	return P
}

func (d *demod) concentracao(P []float64) float64 {
	total := 0.0
	for g := 0; g < d.modo.Grupos; g++ {
		mx, soma := 0.0, 1e-30
		for v := 0; v < Tons; v++ {
			p := P[g*Tons+v]
			soma += p
			mx = math.Max(mx, p)
		}
		total += mx / soma
	}
	return total / float64(d.modo.Grupos)
}

// passo lê o símbolo k. Devolve false quando a gravação acabou.
func (d *demod) passo(k int) bool {
	a := int(math.Round(d.janela(k)))
	if a-d.d < 0 || a+d.d+d.n > len(d.x) {
		return false
	}
	P := d.potencias(a)
	conc := d.concentracao(P)

	// Acompanha a diferença de relógio entre os aparelhos.
	d.acum[0] += d.concentracao(d.potencias(a - d.d))
	d.acum[1] += conc
	d.acum[2] += d.concentracao(d.potencias(a + d.d))
	if (k+1)%ajusteRelogio == 0 {
		antes, agora, depois := d.acum[0], d.acum[1], d.acum[2]
		if antes > agora*1.01 && antes >= depois {
			d.desvio -= float64(d.d)
		} else if depois > agora*1.01 && depois > antes {
			d.desvio += float64(d.d)
		}
		// O eco puxa a janela para trás; relógio de verdade não deriva mais que ~400 ppm.
		limite := float64(d.d) + 0.0004*float64(a-d.inicio)
		d.desvio = math.Max(-limite, math.Min(limite, d.desvio))
		d.acum = [3]float64{}
	}

	// Normaliza cada tom pela média dele: compensa tom que a sala abafa e ruído fixo.
	G := d.modo.Grupos
	if d.ema == nil {
		d.ema = make([]float64, len(P))
		for g := 0; g < G; g++ {
			m := 0.0
			for v := 0; v < Tons; v++ {
				m += P[g*Tons+v]
			}
			for v := 0; v < Tons; v++ {
				d.ema[g*Tons+v] = m / Tons
			}
		}
	}
	for g := 0; g < G; g++ {
		media := 0.0
		for v := 0; v < Tons; v++ {
			media += d.ema[g*Tons+v]
		}
		piso := 0.05*media/Tons + 1e-30
		melhor, r1, r2 := 0, 0.0, 0.0
		for v := 0; v < Tons; v++ {
			t := g*Tons + v
			r := P[t] / math.Max(d.ema[t], piso)
			if r > r1 {
				r2, r1, melhor = r1, r, v
			} else if r > r2 {
				r2 = r
			}
		}
		d.nib = append(d.nib, melhor)
		d.conf = append(d.conf, r1/(r2+1e-30))
	}
	for t := range P {
		d.ema[t] = 0.9*d.ema[t] + 0.1*P[t]
	}
	if conc < 0.35 {
		d.fracos++
	} else {
		d.fracos = 0
	}
	return true
}

// bytes junta pares de símbolos em bytes, a partir do símbolo deNib, com a menor confiança do par.
func (d *demod) bytes(deNib, qtd int) ([]byte, []float64) {
	b := make([]byte, qtd)
	c := make([]float64, qtd)
	for i := 0; i < qtd; i++ {
		j := deNib + 2*i
		if j+1 >= len(d.nib) {
			break
		}
		b[i] = byte(d.nib[j]<<4 | d.nib[j+1])
		c[i] = math.Min(d.conf[j], d.conf[j+1])
	}
	return b, c
}
