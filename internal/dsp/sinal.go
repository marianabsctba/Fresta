package dsp

import (
	"math"
	"math/rand/v2"
)

// Calibração acústica da simulação: amplitude RMS 1,0 corresponde a 94 dB SPL (1 pascal).
const ReferenciaSPL = 94.0

// Amplitude devolve a amplitude RMS que corresponde a um nível em dB SPL.
func Amplitude(db float64) float64 {
	return math.Pow(10, (db-ReferenciaSPL)/20)
}

// NivelDB devolve o nível em dB SPL de uma amplitude RMS.
func NivelDB(rms float64) float64 {
	return ReferenciaSPL + 20*math.Log10(rms+1e-30)
}

// RMS do sinal inteiro.
func RMS(x []float32) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
}

// Somar acumula b multiplicado por k em a (até o menor dos dois tamanhos).
func Somar(a, b []float32, k float64) {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		a[i] += float32(k * float64(b[i]))
	}
}

// Ganhos calcula o ganho de cada bin de uma FFT de tamanho n, avaliando só metade do
// espectro (o sinal é real, então a outra metade é o espelho).
func Ganhos(n int, taxa float64, ganho func(f float64) float64) []float64 {
	g := make([]float64, n)
	for k := 0; k <= n/2; k++ {
		v := ganho(float64(k) * taxa / float64(n))
		g[k] = v
		if k > 0 && k < n-k {
			g[n-k] = v
		}
	}
	return g
}

// ParaEspectro devolve a FFT de x completado com zeros até n.
func ParaEspectro(x []float32, n int) []complex128 {
	X := make([]complex128, n)
	for i, v := range x {
		X[i] = complex(float64(v), 0)
	}
	FFT(X, false)
	return X
}

// DeEspectro volta ao tempo e devolve as tam primeiras amostras.
func DeEspectro(X []complex128, tam int) []float32 {
	FFT(X, true)
	y := make([]float32, tam)
	for i := range y {
		y[i] = float32(real(X[i]))
	}
	return y
}

// SomarRuidoEspectral soma ao espectro X um ruído gaussiano com o formato pedido e o RMS
// pedido no tempo, gerado direto na frequência (economiza duas FFTs por ruído).
func SomarRuidoEspectral(X []complex128, taxa float64, forma func(f float64) float64, rms float64, r *rand.Rand) {
	n := len(X)
	g := Ganhos(n, taxa, forma)
	ruido := make([]complex128, n)
	potencia := 0.0
	for k := 0; k <= n/2; k++ {
		var v complex128
		if k == 0 || k == n/2 {
			v = complex(r.NormFloat64()*g[k], 0)
		} else {
			v = complex(r.NormFloat64()*g[k], r.NormFloat64()*g[k])
			ruido[n-k] = complex(real(v), -imag(v))
			potencia += real(v)*real(v) + imag(v)*imag(v)
		}
		ruido[k] = v
		potencia += real(v)*real(v) + imag(v)*imag(v)
	}
	if potencia == 0 {
		return
	}
	// Parseval: média quadrática no tempo = soma de |X|^2 / n^2.
	k := complex(rms/math.Sqrt(potencia/float64(n)/float64(n)), 0)
	for i := range X {
		X[i] += ruido[i] * k
	}
}

// Filtrar aplica um ganho real (fase zero) que depende da frequência, pela FFT.
func Filtrar(x []float32, taxa float64, ganho func(f float64) float64) []float32 {
	n := ProximaPotencia(len(x) + 8192)
	X := ParaEspectro(x, n)
	for k, g := range Ganhos(n, taxa, ganho) {
		X[k] *= complex(g, 0)
	}
	return DeEspectro(X, len(x))
}

// FiltrarConvoluir convolui x com a resposta h e aplica o ganho em frequência, numa FFT só.
func FiltrarConvoluir(x, h []float32, taxa float64, ganho func(f float64) float64) []float32 {
	total := len(x) + len(h) - 1
	n := ProximaPotencia(total + 8192)
	a := make([]complex128, n)
	b := make([]complex128, n)
	for i, v := range x {
		a[i] = complex(float64(v), 0)
	}
	for i, v := range h {
		b[i] = complex(float64(v), 0)
	}
	FFT(a, false)
	FFT(b, false)
	for k, g := range Ganhos(n, taxa, ganho) {
		a[k] *= b[k] * complex(g, 0)
	}
	FFT(a, true)
	y := make([]float32, total)
	for i := range y {
		y[i] = float32(real(a[i]))
	}
	return y
}

// Goertzel devolve a potência de uma frequência exata num trecho.
func Goertzel(x []float32, f, taxa float64) float64 {
	c := 2 * math.Cos(2*math.Pi*f/taxa)
	var s1, s2 float64
	for _, v := range x {
		s := float64(v) + c*s1 - s2
		s2 = s1
		s1 = s
	}
	return s1*s1 + s2*s2 - c*s1*s2
}
