// Package sala simula o caminho físico do som entre o computador e quem escuta, em grandezas
// que dá para medir numa sala de verdade: dB SPL, metros, segundos de reverberação.
//
// Modelo (cada parte é uma suposição a validar com gravações reais):
//   - alto-falante: plano até o corte e caindo tantos dB por oitava acima dele;
//   - propagação: espalhamento esférico (1/d) e absorção do ar crescente com a frequência;
//   - sala: som direto, reflexos iniciais e cauda de reverberação; a cauda pesa mais com a distância;
//   - relógio do receptor diferente do transmissor (ppm);
//   - ruído ambiente, mascaramento e interferência somados no ponto do receptor;
//   - microfone: plano até o corte, caindo acima dele, filtro antirrecobrimento e ruído próprio.
package sala

import (
	"math"
	"math/rand/v2"

	"fresta/internal/dsp"
)

// AltoFalante do transmissor.
type AltoFalante struct {
	Nome  string
	Corte float64 // Hz
	Queda float64 // dB por oitava acima do corte
}

func (a AltoFalante) Ganho(f float64) float64 {
	if a.Corte <= 0 || f <= a.Corte {
		return 1
	}
	return math.Pow(10, -a.Queda*math.Log2(f/a.Corte)/20)
}

// Microfone do receptor.
type Microfone struct {
	Nome           string
	Corte          float64 // Hz
	Queda          float64 // dB por oitava acima do corte
	RuidoProprioDB float64 // ruído do próprio microfone, em dB SPL equivalentes
}

func (m Microfone) Ganho(f, taxa float64) float64 {
	if f > 0.47*taxa {
		return 0
	}
	if m.Corte <= 0 || f <= m.Corte {
		return 1
	}
	return math.Pow(10, -m.Queda*math.Log2(f/m.Corte)/20)
}

// Ambiente acústico.
type Ambiente struct {
	Nome       string
	NivelDB    float64 // ruído de fundo total, dB SPL
	Inclinacao float64 // dB por oitava do espectro do ruído (rosa = -3)
	CorteAgudo float64 // acima disso o ruído cai mais rápido
	QuedaAguda float64 // dB por oitava extra acima do corte
	RT60       float64 // segundos
	Cauda1m    float64 // energia da reverberação em relação ao som direto, a 1 m
}

// Forma do espectro do ruído (ganho de amplitude por frequência).
func (a Ambiente) Forma(f float64) float64 {
	if f < 20 {
		return 0
	}
	db := a.Inclinacao * math.Log2(f/1000)
	if a.CorteAgudo > 0 && f > a.CorteAgudo {
		db -= a.QuedaAguda * math.Log2(f/a.CorteAgudo)
	}
	return math.Pow(10, db/20)
}

// Perfis padrão. Os números são estimativas de ordem de grandeza, citadas como tal na tese.
var (
	AltoNotebook = AltoFalante{Nome: "notebook", Corte: 12000, Queda: 18}
	AltoMonitor  = AltoFalante{Nome: "monitor com caixa", Corte: 16000, Queda: 12}

	MicCelular = Microfone{Nome: "celular", Corte: 16000, Queda: 12, RuidoProprioDB: 32}
	MicMedicao = Microfone{Nome: "medição", Corte: 20000, Queda: 6, RuidoProprioDB: 20}

	Silencioso = Ambiente{Nome: "silencioso", NivelDB: 35, Inclinacao: -3, CorteAgudo: 4000, QuedaAguda: 6, RT60: 0.3, Cauda1m: 0.3}
	Escritorio = Ambiente{Nome: "escritório", NivelDB: 50, Inclinacao: -3, CorteAgudo: 3000, QuedaAguda: 6, RT60: 0.45, Cauda1m: 0.5}
	Datacenter = Ambiente{Nome: "datacenter", NivelDB: 72, Inclinacao: -1, CorteAgudo: 12000, QuedaAguda: 6, RT60: 0.6, Cauda1m: 0.8}

	Ambientes = []Ambiente{Silencioso, Escritorio, Datacenter}
)

// Cenario descreve uma rodada: quem transmite, onde, em que sala e com quais controles.
type Cenario struct {
	TaxaTx, TaxaRx float64
	PPM            float64 // diferença de relógio do receptor
	NivelDB        float64 // nível RMS do sinal a 1 m, se o alto-falante fosse plano
	Distancia      float64 // metros
	Alto           AltoFalante
	Mic            Microfone
	Ambiente       Ambiente
	Semente        uint64
	Silencio       float64 // segundos de gravação antes do sinal

	// Controles de defesa (zero desliga).
	FiltroTxHz     float64    // passa-baixa no caminho de saída de áudio do computador
	AtenuacaoTxDB  float64    // limite de volume imposto pela política
	JammingDB      float64    // interferência de banda estreita no receptor, dB SPL
	JammingBanda   [2]float64 // faixa da interferência, Hz
	MascaramentoDB float64    // ruído de mascaramento (sistema de som ambiente), dB SPL
}

// Padrao devolve o cenário de referência: notebook, celular a 1 m, escritório.
func Padrao() Cenario {
	return Cenario{
		TaxaTx: 48000, TaxaRx: 48000, PPM: 60, NivelDB: 65, Distancia: 1,
		Alto: AltoNotebook, Mic: MicCelular, Ambiente: Escritorio, Semente: 1, Silencio: 0.37,
		JammingBanda: [2]float64{17500, 20500},
	}
}

// AbsorcaoAr em dB por metro (aproximação para 20 °C e 50% de umidade).
func AbsorcaoAr(f float64) float64 {
	return 0.005 * math.Pow(f/1000, 1.5)
}

func passaBaixa(f, corte float64) float64 {
	const vazamento = 1e-3 // -60 dB na banda rejeitada
	fim := corte * 1.08
	switch {
	case f <= corte:
		return 1
	case f >= fim:
		return vazamento
	default:
		u := (f - corte) / (fim - corte)
		return vazamento + (1-vazamento)*(0.5+0.5*math.Cos(math.Pi*u))
	}
}

// resposta da sala: som direto, alguns reflexos e uma cauda que decai.
func resposta(taxa float64, r *rand.Rand, rt60, cauda float64) []float32 {
	n := int(math.Round(rt60 * taxa))
	if n < 2 || cauda <= 0 {
		return []float32{1}
	}
	h := make([]float32, n)
	h[0] = 1
	for i := 0; i < 4; i++ {
		h[int(math.Round((0.002+r.Float64()*0.01)*taxa))] += float32(0.3 + 0.3*r.Float64())
	}
	k := 6.9 / (rt60 * taxa)
	a := math.Sqrt(cauda * 2 * k)
	for i := int(math.Round(0.003 * taxa)); i < n; i++ {
		h[i] += float32(a * r.NormFloat64() * math.Exp(-k*float64(i)))
	}
	return h
}

// Propagar leva a onda do transmissor até a gravação do receptor.
func Propagar(onda []float32, c Cenario) []float32 {
	// Um gerador por fonte de aleatoriedade: ligar um controle não muda o sorteio das outras,
	// e o ensaio com controle fica pareado de verdade com o ensaio sem controle.
	fonte := func(id uint64) *rand.Rand { return rand.New(rand.NewPCG(c.Semente, 0x5a1a+id)) }
	r := fonte(0)
	d := math.Max(0.1, c.Distancia)

	// 1. Nível na fonte.
	x := make([]float32, len(onda))
	if rms := dsp.RMS(onda); rms > 0 {
		k := dsp.Amplitude(c.NivelDB-c.AtenuacaoTxDB) / rms
		for i, v := range onda {
			x[i] = float32(float64(v) * k)
		}
	}

	// 2. Sala, alto-falante, filtro de saída e propagação, numa passada só.
	cauda := math.Min(10, c.Ambiente.Cauda1m*d*d)
	h := resposta(c.TaxaTx, r, c.Ambiente.RT60, cauda)
	ganho := func(f float64) float64 {
		g := c.Alto.Ganho(f) / d * math.Pow(10, -AbsorcaoAr(f)*d/20)
		if c.FiltroTxHz > 0 {
			g *= passaBaixa(f, c.FiltroTxHz)
		}
		return g
	}
	y := dsp.FiltrarConvoluir(x, h, c.TaxaTx, ganho)

	// 3. Relógio do receptor.
	fator := c.TaxaTx / c.TaxaRx * (1 + c.PPM/1e6)
	inicio := int(math.Round(c.Silencio * c.TaxaRx))
	n := int(float64(len(y))/fator) + inicio + int(0.3*c.TaxaRx)
	z := dsp.Reamostrar(y, fator, inicio, n, math.Min(1, c.TaxaRx/c.TaxaTx))

	// 4. Ruídos no ponto do receptor, somados direto no espectro.
	N := dsp.ProximaPotencia(n + 8192)
	Z := dsp.ParaEspectro(z, N)
	dsp.SomarRuidoEspectral(Z, c.TaxaRx, c.Ambiente.Forma, dsp.Amplitude(c.Ambiente.NivelDB), fonte(1))
	if c.JammingDB > 0 {
		f1, f2 := c.JammingBanda[0], c.JammingBanda[1]
		banda := func(f float64) float64 {
			if f >= f1 && f <= f2 {
				return 1
			}
			return 0
		}
		dsp.SomarRuidoEspectral(Z, c.TaxaRx, banda, dsp.Amplitude(c.JammingDB), fonte(2))
	}
	if c.MascaramentoDB > 0 {
		// Sistemas de mascaramento tocam ruído rosa moldado, quase sem nada acima de 8 kHz.
		forma := func(f float64) float64 {
			if f < 100 {
				return 0
			}
			g := math.Pow(f/1000, -0.5)
			if f > 8000 {
				g *= math.Pow(f/8000, -2)
			}
			return g
		}
		dsp.SomarRuidoEspectral(Z, c.TaxaRx, forma, dsp.Amplitude(c.MascaramentoDB), fonte(3))
	}

	// 5. Microfone.
	for k, g := range dsp.Ganhos(N, c.TaxaRx, func(f float64) float64 { return c.Mic.Ganho(f, c.TaxaRx) }) {
		Z[k] *= complex(g, 0)
	}
	z = dsp.DeEspectro(Z, n)
	rMic := fonte(4)
	sigma := dsp.Amplitude(c.Mic.RuidoProprioDB)
	for i := range z {
		z[i] += float32(sigma * rMic.NormFloat64())
	}
	return z
}
