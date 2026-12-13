// Package dsp reúne o processamento de sinal comum a todos os módulos:
// FFT, filtros no domínio da frequência, ruído colorido, reamostragem e WAV.
package dsp

import (
	"math"
	"sync"
)

type tabela struct {
	w   []complex128
	rev []int
}

var tabelas sync.Map

func pegarTabela(n int) *tabela {
	if t, ok := tabelas.Load(n); ok {
		return t.(*tabela)
	}
	t := &tabela{w: make([]complex128, n/2), rev: make([]int, n)}
	for i := range t.w {
		a := -2 * math.Pi * float64(i) / float64(n)
		t.w[i] = complex(math.Cos(a), math.Sin(a))
	}
	bits := 0
	for 1<<bits < n {
		bits++
	}
	for i := 0; i < n; i++ {
		r := 0
		for b := 0; b < bits; b++ {
			r |= ((i >> b) & 1) << (bits - 1 - b)
		}
		t.rev[i] = r
	}
	guardada, _ := tabelas.LoadOrStore(n, t)
	return guardada.(*tabela)
}

// FFT complexa radix-2 no lugar. O tamanho precisa ser potência de 2.
// A inversa já divide por n.
func FFT(x []complex128, inversa bool) {
	n := len(x)
	if n < 2 {
		return
	}
	t := pegarTabela(n)
	for i := 0; i < n; i++ {
		if j := t.rev[i]; j > i {
			x[i], x[j] = x[j], x[i]
		}
	}
	for tam := 2; tam <= n; tam <<= 1 {
		meio := tam >> 1
		passo := n / tam
		for i := 0; i < n; i += tam {
			for j, k := 0, 0; j < meio; j, k = j+1, k+passo {
				w := t.w[k]
				if inversa {
					w = complex(real(w), -imag(w))
				}
				a := i + j
				b := a + meio
				tb := x[b] * w
				x[b] = x[a] - tb
				x[a] += tb
			}
		}
	}
	if inversa {
		s := complex(1/float64(n), 0)
		for i := range x {
			x[i] *= s
		}
	}
}

// ProximaPotencia devolve a menor potência de 2 maior ou igual a n.
func ProximaPotencia(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}
