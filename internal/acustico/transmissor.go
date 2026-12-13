package acustico

import (
	"fmt"
	"math"

	"fresta/internal/enlace"
)

// Nibbles quebra os bytes em valores de 4 bits, completando até um múltiplo de grupos.
func Nibbles(b []byte, grupos int) []int {
	n := make([]int, 0, 2*len(b)+grupos)
	for _, c := range b {
		n = append(n, int(c>>4), int(c&15))
	}
	for len(n)%grupos != 0 {
		n = append(n, 0)
	}
	return n
}

// GerarOnda transforma a carga em som: varredura, cabeçalho e corpo em tons, com pico 0,9.
func GerarOnda(modoID string, carga []byte, taxa float64) ([]float32, error) {
	modo, ok := Modos[modoID]
	if !ok {
		return nil, fmt.Errorf("modo desconhecido: %s", modoID)
	}
	if modo.Topo() >= taxa/2-500 {
		return nil, fmt.Errorf("o modo %s não cabe em %.0f Hz de amostragem", modoID, taxa)
	}
	ar, err := enlace.BytesNoAr(carga, 0)
	if err != nil {
		return nil, err
	}
	nib := Nibbles(ar, modo.Grupos)
	simbolos := len(nib) / modo.Grupos
	nSlot := Slot * taxa
	nRampa := int(math.Round(Rampa * taxa))
	inicio := int(math.Round((Chirp + Vao) * taxa))
	total := int(math.Ceil(float64(inicio) + float64(simbolos+1)*nSlot))
	onda := make([]float64, total)
	for i, v := range modo.VarreduraOnda(taxa) {
		onda[i] = float64(v)
	}
	totalTons := modo.Grupos * Tons
	amp := 1 / math.Sqrt(float64(modo.Grupos))
	for s := 0; s < simbolos; s++ {
		a := int(math.Round(float64(inicio) + float64(s)*nSlot))
		b := int(math.Round(float64(inicio) + float64(s+1)*nSlot))
		tam := b - a
		for g := 0; g < modo.Grupos; g++ {
			v := nib[s*modo.Grupos+g]
			w := 2 * math.Pi * modo.Frequencia(g, v) / taxa
			idx := g*Tons + v
			// Fases fixas por tom, para não somar todos os picos ao mesmo tempo.
			fase := float64(idx*idx) * math.Pi / float64(totalTons)
			for i := 0; i < tam; i++ {
				env := 1.0
				if i < nRampa {
					env = 0.5 - 0.5*math.Cos(math.Pi*float64(i)/float64(nRampa))
				} else if i >= tam-nRampa {
					env = 0.5 - 0.5*math.Cos(math.Pi*float64(tam-i)/float64(nRampa))
				}
				onda[a+i] += amp * env * math.Sin(w*float64(i)+fase)
			}
		}
	}
	pico := 0.0
	for _, v := range onda[inicio:] {
		pico = math.Max(pico, math.Abs(v))
	}
	if pico == 0 {
		pico = 1
	}
	saida := make([]float32, total)
	for i, v := range onda {
		if i < inicio {
			saida[i] = float32(0.9 * v)
		} else {
			saida[i] = float32(0.9 * v / pico)
		}
	}
	return saida, nil
}
