package defesa

import (
	"math"

	"fresta/internal/optico"
)

// PontuacaoTela do detector que observa a saída de vídeo do próprio computador (um agente no
// host lendo o que vai para o monitor, sem câmera).
type PontuacaoTela struct {
	// Cintilacao: eventos por segundo (maior janela de 2 s) de mudanças pequenas, de contraste
	// uniforme em boa parte da tela, que desfazem a mudança anterior (+δ seguido de -δ).
	// Pega os modos sutil e brilho. Transições de vídeo escurecem ou clareiam sem voltar.
	Cintilacao float64
	// Padrao: eventos por segundo de trocas grandes e isoladas da tela inteira (a tela fica
	// parada, troca de uma vez e fica parada de novo). Pega a grade visível. Rolagem e vídeo
	// mudam em quadros seguidos, não isolados.
	Padrao float64
}

type transicao struct {
	uniforme bool
	sinais   []int8 // sinal da mudança relativa de cada pixel (0 se não mudou)
	grande   float64
	reversao bool
}

// AnalisarTela recebe os quadros da saída de vídeo, a 60 Hz.
func AnalisarTela(quadros [][]float32) PontuacaoTela {
	if len(quadros) < 3 {
		return PontuacaoTela{}
	}
	ts := make([]transicao, len(quadros)-1)
	var ultimoUniforme []int8
	for n := 1; n < len(quadros); n++ {
		a, b := quadros[n-1], quadros[n]
		var t transicao
		t.sinais = make([]int8, len(a))
		mudou, grandes := 0, 0
		s1, s2 := 0.0, 0.0
		for i := range a {
			d := float64(b[i] - a[i])
			if math.Abs(d) > 0.2 {
				grandes++
			}
			rel := d / math.Max(float64(a[i]), 0.02)
			// Mudanças grandes são conteúdo (texto, cursor), não modulação: ficam fora da conta.
			if math.Abs(rel) < 0.002 || math.Abs(rel) > 0.15 {
				continue
			}
			mudou++
			s1 += math.Abs(rel)
			s2 += rel * rel
			if rel > 0 {
				t.sinais[i] = 1
			} else {
				t.sinais[i] = -1
			}
		}
		N := float64(len(a))
		t.grande = float64(grandes) / N
		if mudou > 0 {
			media := s1 / float64(mudou)
			dp := math.Sqrt(math.Max(0, s2/float64(mudou)-media*media))
			t.uniforme = float64(mudou)/N > 0.2 && dp/media < 0.3 && media < 0.1
		}
		if t.uniforme {
			if ultimoUniforme != nil {
				ambos, opostos := 0, 0
				for i, s := range t.sinais {
					if s != 0 && ultimoUniforme[i] != 0 {
						ambos++
						if s != ultimoUniforme[i] {
							opostos++
						}
					}
				}
				t.reversao = ambos > 0 && float64(opostos)/float64(ambos) > 0.7
			}
			ultimoUniforme = t.sinais
		}
		ts[n-1] = t
	}
	cint := make([]bool, len(ts))
	padr := make([]bool, len(ts))
	for i, t := range ts {
		cint[i] = t.uniforme && t.reversao
		antes := i == 0 || ts[i-1].grande < 0.05
		depois := i == len(ts)-1 || ts[i+1].grande < 0.05
		padr[i] = t.grande > 0.3 && antes && depois
	}
	janela := int(2 * optico.Atualizacao)
	seg := float64(min(janela, len(ts))) / optico.Atualizacao
	var p PontuacaoTela
	c1, c2 := 0, 0
	for i := range ts {
		if cint[i] {
			c1++
		}
		if padr[i] {
			c2++
		}
		if i >= janela {
			if cint[i-janela] {
				c1--
			}
			if padr[i-janela] {
				c2--
			}
		}
		if i+1 >= min(janela, len(ts)) {
			p.Cintilacao = math.Max(p.Cintilacao, float64(c1)/seg)
			p.Padrao = math.Max(p.Padrao, float64(c2)/seg)
		}
	}
	return p
}
