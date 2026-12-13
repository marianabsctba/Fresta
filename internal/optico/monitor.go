package optico

import (
	"math"

	"fresta/internal/enlace"
)

// O monitor só mostra 256 níveis por canal. Um contraste de 0,25% é menor que um nível na
// maior parte da escala, então o transmissor usa pontilhado ordenado (Bayer 8 x 8): cada
// pixel arredonda para cima ou para baixo conforme a posição, e a média de um bloco reproduz
// o valor fracionário. A página de transmissão real faz exatamente a mesma conta.

// Bayer8 é a matriz de limiares do pontilhado, em sesenta e quatro avos.
var Bayer8 = [64]int{
	0, 32, 8, 40, 2, 34, 10, 42,
	48, 16, 56, 24, 50, 18, 58, 26,
	12, 44, 4, 36, 14, 46, 6, 38,
	60, 28, 52, 20, 62, 30, 54, 22,
	3, 35, 11, 43, 1, 33, 9, 41,
	51, 19, 59, 27, 49, 17, 57, 25,
	15, 47, 7, 39, 13, 45, 5, 37,
	63, 31, 55, 23, 61, 29, 53, 21,
}

// Tabelas da curva gama: linear (65536 passos) para 8 bits fracionário, e 8 bits para linear.
var (
	paraGama [65536]float32
	deGama   [256]float32
)

func init() {
	for i := range paraGama {
		paraGama[i] = float32(255 * math.Pow(float64(i)/65535, 1/2.2))
	}
	for i := range deGama {
		deGama[i] = float32(math.Pow(float64(i)/255, 2.2))
	}
}

// QuantizarMonitor leva a luminância linear para 8 bits com gama 2,2 e pontilhado, e de volta.
func QuantizarMonitor(img []float32) {
	for y := 0; y < AlturaTela; y++ {
		linha := Bayer8[(y%8)*8 : (y%8)*8+8]
		for x := 0; x < LarguraTela; x++ {
			i := y*LarguraTela + x
			l := min(1, max(0, img[i]))
			v := paraGama[int(l*65535+0.5)]
			q := min(255, int(v+(float32(linha[x%8])+0.5)/64))
			img[i] = deGama[q]
		}
	}
}

// DadosPagina é o que a página de transmissão precisa para reproduzir o transmissor.
type DadosPagina struct {
	Modo     string     `json:"modo"`
	Nome     string     `json:"nome"`
	Periodo  int        `json:"periodo"`
	Delta    float64    `json:"delta"`
	Largura  int        `json:"largura"`
	Altura   int        `json:"altura"`
	Colunas  int        `json:"colunas"`
	Linhas   int        `json:"linhas"`
	Celula   int        `json:"celula"`
	Topo     int        `json:"topo"`
	Niveis   [4]float32 `json:"niveis"`
	Bayer    [64]int    `json:"bayer"`
	Base     []float32  `json:"base"`    // luminância linear do conteúdo de fundo
	Quadros  [][]int    `json:"quadros"` // grade: treino e depois os quadros de dados, em ordem
	Voltas   int        `json:"voltas"`
	Bits     []int8     `json:"bits"`     // sutil
	Simbolos []int8     `json:"simbolos"` // brilho
	Duracao  float64    `json:"duracao"`
}

// Pagina monta os dados da página para a carga, com a área de trabalho parada de fundo.
func Pagina(m Modo, carga []byte, sementeConteudo uint64) (DadosPagina, error) {
	tx, err := NovaTransmissao(m, carga)
	if err != nil {
		return DadosPagina{}, err
	}
	ar, _ := enlace.BytesNoAr(carga, 0)
	d := DadosPagina{
		Modo: m.ID, Nome: m.Nome, Periodo: m.Periodo, Delta: m.Delta,
		Largura: LarguraTela, Altura: AlturaTela, Colunas: Colunas, Linhas: Linhas, Celula: Celula, Topo: TopoGrade,
		Niveis: Niveis, Bayer: Bayer8, Duracao: tx.Duracao(),
	}
	d.Base = make([]float32, PixelsTela)
	NovoConteudo("estatico", sementeConteudo).Quadro(0, d.Base)
	switch t := tx.(type) {
	case *grade:
		for L := 0; L < QuadrosTreino; L++ {
			d.Quadros = append(d.Quadros, SimbolosTreino(L))
		}
		for i := 0; i < t.nq; i++ {
			d.Quadros = append(d.Quadros, SimbolosGrade(ar, i))
		}
		d.Voltas = t.voltas
	case *sutil:
		d.Bits = t.bits
	case *brilho:
		d.Simbolos = t.simb
	}
	return d, nil
}
