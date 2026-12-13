// Package enlace é a camada de enlace comum a todos os meios físicos: quadro, Reed-Solomon,
// CRC e branqueamento. O meio físico só transforma símbolos em bytes com uma confiança por byte.
package enlace

import (
	"errors"
	"sort"
	"sync"
)

// Reed-Solomon em GF(256), polinômio 0x11d, primeira raiz alfa^0.
// Corrige erros e apagamentos: com p bytes de paridade, 2 * erros + apagamentos <= p.

var (
	gfExp [512]byte
	gfLog [256]int
)

var errNaoCorrigiu = errors.New("palavra perdida")

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func mul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

func div(a, b byte) (byte, error) {
	if b == 0 {
		return 0, errNaoCorrigiu
	}
	if a == 0 {
		return 0, nil
	}
	return gfExp[(gfLog[a]+255-gfLog[b])%255], nil
}

func pot(a byte, n int) byte { return gfExp[((gfLog[a]*n)%255+255)%255] }
func inv(a byte) byte        { return gfExp[255-gfLog[a]] }

func escalar(p []byte, x byte) []byte {
	r := make([]byte, len(p))
	for i, c := range p {
		r[i] = mul(c, x)
	}
	return r
}

func somar(p, q []byte) []byte {
	r := make([]byte, max(len(p), len(q)))
	for i, c := range p {
		r[i+len(r)-len(p)] = c
	}
	for i, c := range q {
		r[i+len(r)-len(q)] ^= c
	}
	return r
}

func multiplicar(p, q []byte) []byte {
	r := make([]byte, len(p)+len(q)-1)
	for j, b := range q {
		for i, a := range p {
			r[i+j] ^= mul(a, b)
		}
	}
	return r
}

func avaliar(p []byte, x byte) byte {
	y := p[0]
	for i := 1; i < len(p); i++ {
		y = mul(y, x) ^ p[i]
	}
	return y
}

func reverso(p []byte) []byte {
	r := make([]byte, len(p))
	for i, c := range p {
		r[len(p)-1-i] = c
	}
	return r
}

var (
	geradores   = map[int][]byte{}
	geradoresMu sync.Mutex
)

func gerador(p int) []byte {
	geradoresMu.Lock()
	defer geradoresMu.Unlock()
	if g, ok := geradores[p]; ok {
		return g
	}
	g := []byte{1}
	for i := 0; i < p; i++ {
		g = multiplicar(g, []byte{1, pot(2, i)})
	}
	geradores[p] = g
	return g
}

// Codificar devolve os dados seguidos de p bytes de paridade.
func Codificar(dados []byte, p int) []byte {
	g := gerador(p)
	saida := make([]byte, len(dados)+p)
	copy(saida, dados)
	for i := range dados {
		if c := saida[i]; c != 0 {
			for j := 1; j < len(g); j++ {
				saida[i+j] ^= mul(g[j], c)
			}
		}
	}
	copy(saida, dados)
	return saida
}

func sindromes(msg []byte, p int) []byte {
	s := make([]byte, p+1)
	for i := 0; i < p; i++ {
		s[i+1] = avaliar(msg, pot(2, i))
	}
	return s
}

func zerado(s []byte) bool {
	for _, c := range s {
		if c != 0 {
			return false
		}
	}
	return true
}

func localizadorErrata(posicoes []int) []byte {
	loc := []byte{1}
	for _, i := range posicoes {
		loc = multiplicar(loc, somar([]byte{1}, []byte{pot(2, i), 0}))
	}
	return loc
}

func avaliadorErro(sind, loc []byte, p int) []byte {
	prod := multiplicar(sind, loc)
	return prod[len(prod)-(p+1):]
}

func corrigirErrata(msg, sind []byte, posErros []int) ([]byte, error) {
	posCoef := make([]int, len(posErros))
	for i, p := range posErros {
		posCoef[i] = len(msg) - 1 - p
	}
	loc := localizadorErrata(posCoef)
	aval := reverso(avaliadorErro(reverso(sind), loc, len(loc)-1))
	avalR := reverso(aval)
	X := make([]byte, len(posCoef))
	for i, c := range posCoef {
		X[i] = pot(2, -(255 - c))
	}
	E := make([]byte, len(msg))
	for i := range X {
		xiInv := inv(X[i])
		der := byte(1)
		for j := range X {
			if j != i {
				der = mul(der, 1^mul(xiInv, X[j]))
			}
		}
		y := mul(X[i], avaliar(avalR, xiInv))
		v, err := div(y, der)
		if err != nil {
			return nil, err
		}
		E[posErros[i]] = v
	}
	return somar(msg, E), nil
}

func localizadorErros(sind []byte, p, apagados int) ([]byte, error) {
	loc := []byte{1}
	velho := []byte{1}
	desloc := 0
	if len(sind) > p {
		desloc = len(sind) - p
	}
	for i := 0; i < p-apagados; i++ {
		K := i + desloc
		delta := sind[K]
		for j := 1; j < len(loc); j++ {
			if K-j >= 0 {
				delta ^= mul(loc[len(loc)-1-j], sind[K-j])
			}
		}
		velho = append(velho, 0)
		if delta != 0 {
			if len(velho) > len(loc) {
				novo := escalar(velho, delta)
				velho = escalar(loc, inv(delta))
				loc = novo
			}
			loc = somar(loc, escalar(velho, delta))
		}
	}
	for len(loc) > 0 && loc[0] == 0 {
		loc = loc[1:]
	}
	if len(loc) == 0 {
		return nil, errNaoCorrigiu
	}
	erros := len(loc) - 1
	if (erros-apagados)*2+apagados > p {
		return nil, errNaoCorrigiu
	}
	return loc, nil
}

func acharErros(loc []byte, n int) ([]int, error) {
	erros := len(loc) - 1
	var pos []int
	for i := 0; i < n; i++ {
		if avaliar(loc, pot(2, i)) == 0 {
			pos = append(pos, n-1-i)
		}
	}
	if len(pos) != erros {
		return nil, errNaoCorrigiu
	}
	return pos, nil
}

func sindromesForney(sind []byte, pos []int, n int) []byte {
	f := append([]byte(nil), sind[1:]...)
	for _, p := range pos {
		x := pot(2, n-1-p)
		for j := 0; j < len(f)-1; j++ {
			f[j] = mul(f[j], x) ^ f[j+1]
		}
	}
	return f
}

func contar(a, b []byte) int {
	n := 0
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

// Decodificar corrige a palavra e devolve os dados e quantos bytes foram corrigidos.
func Decodificar(recebido []byte, p int, apagados []int) ([]byte, int, error) {
	if len(apagados) > p {
		return nil, 0, errNaoCorrigiu
	}
	msg := append([]byte(nil), recebido...)
	for _, e := range apagados {
		msg[e] = 0
	}
	sind := sindromes(msg, p)
	if !zerado(sind) {
		f := sindromesForney(sind, apagados, len(msg))
		loc, err := localizadorErros(f, p, len(apagados))
		if err != nil {
			return nil, 0, err
		}
		erros, err := acharErros(reverso(loc), len(msg))
		if err != nil {
			return nil, 0, err
		}
		todos := append(append([]int(nil), apagados...), erros...)
		msg, err = corrigirErrata(msg, sind, todos)
		if err != nil {
			return nil, 0, err
		}
		if !zerado(sindromes(msg, p)) {
			return nil, 0, errNaoCorrigiu
		}
	}
	return msg[:len(msg)-p], contar(recebido, msg), nil
}

// DecodificarComConfianca tenta só com erros; se não der, marca como apagados os bytes de
// menor confiança, em frações crescentes.
func DecodificarComConfianca(recebido []byte, p int, confianca []float64) ([]byte, int, error) {
	if d, c, err := Decodificar(recebido, p, nil); err == nil {
		return d, c, nil
	}
	ordem := make([]int, len(recebido))
	for i := range ordem {
		ordem[i] = i
	}
	sort.SliceStable(ordem, func(a, b int) bool { return confianca[ordem[a]] < confianca[ordem[b]] })
	for _, fracao := range []float64{0.125, 0.25, 0.375, 0.5, 0.625, 0.75, 0.875, 1} {
		qtd := min(p, int(float64(p)*fracao+0.5))
		if d, c, err := Decodificar(recebido, p, ordem[:qtd]); err == nil {
			return d, c, nil
		}
	}
	return nil, 0, errNaoCorrigiu
}
