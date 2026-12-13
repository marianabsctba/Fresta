// Package acustico é a sonda do canal sonoro: MFSK com grupos de tons paralelos, nas faixas
// audível e de ultrassom próximo (18 a 19,6 kHz). Portado do modem do Panthera Sussurro.
package acustico

import (
	"math"

	"fresta/internal/enlace"
)

// Tudo em segundos e hertz, para funcionar com qualquer taxa de amostragem.
const (
	Janela       = 0.020      // janela de análise de cada símbolo
	Espaco       = 1 / Janela // 50 Hz entre tons: ortogonais dentro da janela
	Slot         = 0.028      // duração de cada símbolo, com guarda contra eco
	Rampa        = 0.002      // subida e descida suave do tom
	InicioJanela = 0.005      // onde a janela começa dentro do slot
	Chirp        = 0.08       // varredura de sincronismo
	Vao          = 0.03       // silêncio depois da varredura, para o eco morrer
	Tons         = 16         // 16 tons por grupo: 4 bits por grupo
)

// Modo de transmissão. Cada grupo soa um tom por símbolo e carrega 4 bits.
type Modo struct {
	ID        string
	Nome      string
	F0        float64
	Grupos    int
	Varredura [2]float64
	Ultrassom bool
}

var Modos = map[string]Modo{
	"rapido":    {ID: "rapido", Nome: "audível rápido", F0: 1500, Grupos: 8, Varredura: [2]float64{1500, 7900}},
	"robusto":   {ID: "robusto", Nome: "audível robusto", F0: 1500, Grupos: 2, Varredura: [2]float64{3100, 1500}},
	"ultrassom": {ID: "ultrassom", Nome: "ultrassom próximo", F0: 18000, Grupos: 2, Varredura: [2]float64{18000, 19600}, Ultrassom: true},
}

// OrdemModos fixa a ordem de apresentação nos relatórios.
var OrdemModos = []string{"rapido", "robusto", "ultrassom"}

func (m Modo) Frequencia(grupo, valor int) float64 {
	return m.F0 + float64(grupo*Tons+valor)*Espaco
}

// Topo é a frequência mais alta que o modo usa.
func (m Modo) Topo() float64 {
	return math.Max(math.Max(m.Varredura[0], m.Varredura[1]), m.Frequencia(m.Grupos-1, Tons-1))
}

func (m Modo) SimbolosCabecalho() int {
	return (enlace.CabNoAr*2 + m.Grupos - 1) / m.Grupos
}

func (m Modo) SimbolosCorpo(tamanho int) int {
	return (enlace.Geo(tamanho).Total*2 + m.Grupos - 1) / m.Grupos
}

// Duracao da transmissão inteira, em segundos.
func (m Modo) Duracao(tamanho int) float64 {
	return Chirp + Vao + float64(m.SimbolosCabecalho()+m.SimbolosCorpo(tamanho))*Slot + Slot
}

// TaxaBruta em bytes de carga por segundo, sem contar sincronismo e paridade.
func (m Modo) TaxaBruta() float64 { return float64(m.Grupos) / 2 / Slot }

// VarreduraOnda gera a varredura de sincronismo com as pontas suavizadas.
func (m Modo) VarreduraOnda(taxa float64) []float32 {
	n := int(math.Round(Chirp * taxa))
	f1, f2 := m.Varredura[0], m.Varredura[1]
	borda := int(math.Round(0.005 * taxa))
	s := make([]float32, n)
	for i := range s {
		t := float64(i) / taxa
		a := 1.0
		if i < borda {
			a = 0.5 - 0.5*math.Cos(math.Pi*float64(i)/float64(borda))
		} else if i > n-borda {
			a = 0.5 - 0.5*math.Cos(math.Pi*float64(n-i)/float64(borda))
		}
		s[i] = float32(a * math.Sin(2*math.Pi*(f1*t+(f2-f1)*t*t/(2*Chirp))))
	}
	return s
}

// ModosPossiveis lista os modos que cabem abaixo de Nyquist nessa taxa.
func ModosPossiveis(taxa float64) []string {
	var r []string
	for _, id := range OrdemModos {
		if Modos[id].Topo() < taxa/2-500 {
			r = append(r, id)
		}
	}
	return r
}
