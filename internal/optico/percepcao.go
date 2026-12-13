package optico

import (
	"math"
	"sort"
)

// Limiar de contraste da cintilação para o olho humano, em função da frequência (Hz), para uma
// tela clara (~250 cd/m²). Valores aproximados das curvas de de Lange (1958) e Kelly (1961):
// o olho é mais sensível entre 5 e 10 Hz e quase cego acima de 50 a 60 Hz.
var limiarCintilacao = [][2]float64{
	{1, 0.01}, {2, 0.006}, {5, 0.004}, {8, 0.004}, {10, 0.005}, {15, 0.009},
	{20, 0.018}, {30, 0.06}, {40, 0.25}, {50, 0.8}, {60, 2},
}

// LimiarCintilacao interpola a tabela em escala log-log.
func LimiarCintilacao(f float64) float64 {
	t := limiarCintilacao
	if f <= t[0][0] {
		return t[0][1]
	}
	i := sort.Search(len(t), func(i int) bool { return t[i][0] >= f })
	if i >= len(t) {
		return t[len(t)-1][1]
	}
	a, b := t[i-1], t[i]
	u := math.Log(f/a[0]) / math.Log(b[0]/a[0])
	return math.Exp(math.Log(a[1]) + u*(math.Log(b[1])-math.Log(a[1])))
}

// Perceptibilidade devolve a frequência fundamental da modulação e o índice: amplitude da
// fundamental dividida pelo limiar do olho. Acima de 1, uma pessoa olhando a tela tende a notar
// a cintilação. A grade visível é sempre visível (índice infinito).
func Perceptibilidade(m Modo) (freq, indice float64) {
	freq = Atualizacao / float64(m.Periodo)
	if m.ID == "grade" {
		return freq, math.Inf(1)
	}
	amp := 4 / math.Pi * m.Delta // fundamental de uma onda quadrada
	return freq, amp / LimiarCintilacao(freq)
}
