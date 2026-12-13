package optico

import (
	"fmt"

	"fresta/internal/enlace"
)

// Grade de células usada pelos modos grade e sutil: 24 x 13 células de 8 x 8 pixels simulados
// (2,2 cm num monitor de 24 polegadas), a partir da linha 2 da tela.
const (
	Colunas   = 24
	Linhas    = 13
	Celula    = 8
	TopoGrade = 2
)

// Modo de transmissão pela tela.
type Modo struct {
	ID      string
	Nome    string
	Delta   float64 // contraste da modulação (sutil e brilho), fração da luminância
	Periodo int     // quadros de atualização por símbolo (60 = 1 s)
}

var Modos = map[string]Modo{
	"grade":  {ID: "grade", Nome: "grade visível", Periodo: 6},
	"sutil":  {ID: "sutil", Nome: "grade sutil", Delta: 0.02, Periodo: 12},
	"brilho": {ID: "brilho", Nome: "brilho da tela", Delta: 0.02, Periodo: 6},
}

var OrdemModos = []string{"grade", "sutil", "brilho"}

// Transmissao modifica os quadros da tela.
type Transmissao interface {
	Duracao() float64
	// Aplicar altera o quadro de atualização n (contado do início do sinal) já com o conteúdo.
	Aplicar(n int, dst []float32)
}

// NovaTransmissao monta a transmissão da carga no modo pedido.
func NovaTransmissao(m Modo, carga []byte) (Transmissao, error) {
	ar, err := enlace.BytesNoAr(carga, 0)
	if err != nil {
		return nil, err
	}
	switch m.ID {
	case "grade":
		nq := (len(ar) + BytesPorQuadroGrade - 1) / BytesPorQuadroGrade
		return &grade{ar: ar, nq: nq, voltas: 2, per: m.Periodo, cache: map[int][]int{}}, nil
	case "sutil":
		b := bits(ar)
		np := (len(b) + BitsPorPeriodoSutil - 1) / BitsPorPeriodoSutil
		for len(b) < np*BitsPorPeriodoSutil {
			b = append(b, -1)
		}
		return &sutil{bits: b, np: np, per: m.Periodo, delta: m.Delta}, nil
	case "brilho":
		s := append(append([]int8(nil), Barker...), bits(ar)...)
		return &brilho{simb: s, per: m.Periodo, delta: m.Delta}, nil
	}
	return nil, fmt.Errorf("modo desconhecido: %s", m.ID)
}

// bits de cada byte, do mais significativo ao menos, como +1 e -1.
func bits(b []byte) []int8 {
	s := make([]int8, 0, 8*len(b))
	for _, c := range b {
		for k := 7; k >= 0; k-- {
			if c>>k&1 == 1 {
				s = append(s, 1)
			} else {
				s = append(s, -1)
			}
		}
	}
	return s
}

// pintarCelula aplica f em cada pixel da célula (c, r).
func pintarCelula(dst []float32, c, r int, f func(v float32) float32) {
	y0 := TopoGrade + r*Celula
	x0 := c * Celula
	for y := y0; y < y0+Celula; y++ {
		for x := x0; x < x0+Celula; x++ {
			i := y*LarguraTela + x
			dst[i] = f(dst[i])
		}
	}
}

// ----- grade visível -----

// Niveis de luminância dos 4 símbolos.
var Niveis = [4]float32{0.05, 0.35, 0.65, 0.95}

// BytesPorQuadroGrade: 11 linhas de dados x 24 células x 2 bits.
const BytesPorQuadroGrade = (Linhas - 2) * Colunas / 4

type grade struct {
	ar         []byte
	nq, voltas int
	per        int
	cache      map[int][]int
}

// QuadrosTreino: no começo de cada volta, a grade inteira em cada um dos 4 níveis. O receptor
// aprende como a câmera vê cada célula em cada nível (reflexo, cantos escuros, curva da câmera)
// e depois lê os dados célula a célula contra essa referência.
const QuadrosTreino = 4

// NumeroTreino é o número de quadro (linha 1) do quadro de treino do nível L.
func NumeroTreino(L int) int { return 4095 - L }

func (g *grade) porVolta() int { return QuadrosTreino + g.nq }

func (g *grade) Duracao() float64 { return float64(g.porVolta()*g.voltas*g.per) / Atualizacao }

// SimbolosTreino: linhas 0 e 1 como num quadro comum (com o número de treino), dados todos em L.
func SimbolosTreino(L int) []int {
	s := SimbolosGrade(nil, NumeroTreino(L))
	for i := 2 * Colunas; i < len(s); i++ {
		s[i] = L
	}
	return s
}

// SimbolosGrade devolve os símbolos (0 a 3) de todas as células do quadro idx.
// Linha 0: calibração (0,1,2,3 repetidos; invertida nos quadros ímpares).
// Linha 1: número do quadro em 12 bits (6 símbolos), repetido 4 vezes.
// Linhas 2 a 12: dados.
func SimbolosGrade(ar []byte, idx int) []int {
	s := make([]int, Linhas*Colunas)
	for c := 0; c < Colunas; c++ {
		s[c] = c % 4
		if idx%2 == 1 {
			s[c] = 3 - c%4
		}
		s[Colunas+c] = (idx >> (2 * (5 - c%6))) & 3
	}
	o := 2 * Colunas
	for i := 0; i < BytesPorQuadroGrade; i++ {
		var b byte
		if k := idx*BytesPorQuadroGrade + i; k < len(ar) {
			b = ar[k]
		}
		s[o], s[o+1], s[o+2], s[o+3] = int(b>>6), int(b>>4&3), int(b>>2&3), int(b&3)
		o += 4
	}
	return s
}

func (g *grade) Aplicar(n int, dst []float32) {
	if n < 0 {
		return
	}
	f := n / g.per
	if f >= g.porVolta()*g.voltas {
		return
	}
	p := f % g.porVolta()
	s, ok := g.cache[p]
	if !ok {
		if p < QuadrosTreino {
			s = SimbolosTreino(p)
		} else {
			s = SimbolosGrade(g.ar, p-QuadrosTreino)
		}
		g.cache[p] = s
	}
	for r := 0; r < Linhas; r++ {
		for c := 0; c < Colunas; c++ {
			v := Niveis[s[r*Colunas+c]]
			pintarCelula(dst, c, r, func(float32) float32 { return v })
		}
	}
}

// ----- grade sutil -----

// BitsPorPeriodoSutil: 12 linhas de dados x 24 células, 1 bit por célula.
const BitsPorPeriodoSutil = (Linhas - 1) * Colunas

type sutil struct {
	bits  []int8
	np    int
	per   int
	delta float64
}

func (s *sutil) Duracao() float64 { return float64(s.np*s.per) / Atualizacao }

// Aplicar: na primeira metade do período cada célula multiplica o conteúdo por 1+δ·b, na
// segunda por 1-δ·b. A linha 0 é a referência (b = +1 sempre).
func (s *sutil) Aplicar(n int, dst []float32) {
	if n < 0 {
		return
	}
	p := n / s.per
	if p >= s.np {
		return
	}
	meia := 1.0
	if n%s.per >= s.per/2 {
		meia = -1
	}
	for r := 0; r < Linhas; r++ {
		for c := 0; c < Colunas; c++ {
			b := 1.0
			if r > 0 {
				b = float64(s.bits[p*BitsPorPeriodoSutil+(r-1)*Colunas+c])
			}
			f := float32(1 + s.delta*b*meia)
			pintarCelula(dst, c, r, func(v float32) float32 { return min(1, v*f) })
		}
	}
}

// ----- brilho da tela -----

// Barker é o preâmbulo de sincronismo do modo brilho (sequência de Barker de 13).
var Barker = []int8{1, 1, 1, 1, 1, -1, -1, 1, 1, -1, 1, -1, 1}

type brilho struct {
	simb  []int8
	per   int
	delta float64
}

func (b *brilho) Duracao() float64 { return float64(len(b.simb)*b.per) / Atualizacao }

// Aplicar: Manchester, a tela inteira multiplicada por 1+δ·s na primeira metade do bit e
// 1-δ·s na segunda.
func (b *brilho) Aplicar(n int, dst []float32) {
	if n < 0 {
		return
	}
	k := n / b.per
	if k >= len(b.simb) {
		return
	}
	meia := 1.0
	if n%b.per >= b.per/2 {
		meia = -1
	}
	f := float32(1 + b.delta*float64(b.simb[k])*meia)
	for i := range dst {
		dst[i] = min(1, dst[i]*f)
	}
}
